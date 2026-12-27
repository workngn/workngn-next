package publish

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/workngn/workngn-next/internal/runner"
)

const sourcePath = "ui.css"
const replacement = "/* unchanged */\n.card { min-width: 0; overflow-wrap: anywhere; }\n"

// Reuse the isolated file transport and simulated GitHub API. Keep different
// staged and working copies of the selected file throughout publication.
func sourceFixture(t *testing.T) (fixture, Owner) {
	t.Helper()
	f, o := ownerFixture(t)
	path := filepath.Join(f.Checkout, sourcePath)
	if err := os.WriteFile(path, []byte("/* unchanged */\n.card { min-width: 480px; }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git(t, f.Checkout, "add", sourcePath)
	git(t, f.Checkout, "commit", "-qm", "add source", "--only", sourcePath)
	git(t, f.remote, "fetch", "--quiet", f.Checkout, "main:main")
	source, err := runner.SelectSource(t.Context(), f.Checkout, sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	result, err := runner.RecordEdit(t.Context(), f.Checkout, "WNG-1", source, replacement)
	if err != nil {
		t.Fatal(err)
	}
	f.a = Accepted{TicketID: "WNG-1", Base: source.Base, Commit: result.Commit, Patch: result.Patch, Path: source.Path, Blob: source.Blob}
	o.TicketID, o.Commit = f.a.TicketID, result.Commit
	saveEdit(t, o, f.a)
	write(t, path, "private staged bytes")
	git(t, f.Checkout, "add", sourcePath)
	write(t, path, "private working bytes")
	return f, o
}

func saveEdit(t *testing.T, o Owner, a Accepted) {
	t.Helper()
	record := map[string]any{"id": a.TicketID, "status": "accepted", "provider": "codex", "edit": true, "base": a.Base, "commit": a.Commit, "path": a.Path, "blob": a.Blob}
	data, err := json.Marshal(map[string]any{"version": 1, "repo": o.Checkout, "tickets": []any{record}})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(o.Data, "state.json"), string(data))
}

func TestSourcePublication(t *testing.T) {
	f, o := sourceFixture(t)
	before := git(t, f.Checkout, "status", "--porcelain")
	index := git(t, f.Checkout, "write-tree")
	p, err := o.Preview(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if p.Path != sourcePath || p.Content != replacement || p.Patch != f.a.Patch || p.Commit != o.Commit || p.BaseSHA != f.a.Base ||
		!strings.Contains(p.Metadata, "Source: Codex") || !strings.Contains(p.Body, sourcePath) || p.Visibility != "private" || p.Repository != o.Repository {
		t.Fatal("incomplete edit preview")
	}
	f.draft(t, p)
	approve := func(_ context.Context, v Preview) bool { return reflect.DeepEqual(p, v) }
	write(t, filepath.Join(f.config, "reject"), "1")
	if _, err := o.Draft(t.Context(), approve); err == nil {
		t.Fatal("expected simulated delivery failure")
	}
	if err := os.Remove(filepath.Join(f.config, "reject")); err != nil {
		t.Fatal(err)
	}
	receipt, err := o.Draft(t.Context(), approve)
	if err != nil || receipt.Commit != o.Commit {
		t.Fatal("draft recovery failed", err)
	}
	if got := git(t, f.remote, "rev-parse", p.Head); got != o.Commit {
		t.Fatal("wrong head")
	}
	if got := git(t, f.remote, "diff", "--name-only", f.a.Base, o.Commit); got != sourcePath {
		t.Fatal("wrong paths")
	}
	if got := git(t, f.remote, "show", o.Commit+":"+sourcePath); got != strings.TrimSpace(replacement) {
		t.Fatal("wrong bytes")
	}
	if git(t, f.Checkout, "status", "--porcelain") != before || git(t, f.Checkout, "write-tree") != index {
		t.Fatal("checkout changed")
	}
	if _, err := os.Stat(f.marker); !os.IsNotExist(err) {
		t.Fatal("hook ran")
	}
	addStatusAPI(t, f)
	draft, err := os.ReadFile(filepath.Join(f.config, "draft"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(f.config, "current"), strings.Replace(string(draft), "{", `{"merged":false,`, 1))
	if _, err := o.Draft(t.Context(), func(context.Context, Preview) bool { t.Fatal("re-prompted"); return false }); err != nil {
		t.Fatal(err)
	}
	attempts, _ := os.ReadFile(filepath.Join(f.config, "count"))
	if string(attempts) != "post\npost\n" {
		t.Fatal("duplicate submission")
	}
	write(t, filepath.Join(f.config, "current"), strings.ReplaceAll(strings.Replace(string(draft), "{", `{"merged":false,`, 1), o.Commit, f.a.Base))
	if _, err := o.Refresh(t.Context()); err == nil {
		t.Fatal("followed changed head")
	}
}

func TestSourceRefusesStaleReview(t *testing.T) {
	f, o := sourceFixture(t)
	invalid := f.a
	invalid.Blob = strings.Repeat("a", 40)
	saveEdit(t, o, invalid)
	if _, err := o.Preview(t.Context()); err == nil {
		t.Fatal("different source blob")
	}
	invalid = f.a
	invalid.Path = "wrong.css"
	saveEdit(t, o, invalid)
	if _, err := o.Preview(t.Context()); err == nil {
		t.Fatal("different source path")
	}
	saveEdit(t, o, f.a)
	state := filepath.Join(o.Data, "state.json")
	raw, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		strings.Replace(string(raw), `"edit":true`, `"edit":false`, 1),
		strings.Replace(string(raw), `"provider":"codex"`, `"provider":"demo"`, 1),
		strings.Replace(string(raw), `"edit":true`, `"edit":true,"patch":"unverified"`, 1),
		strings.Replace(string(raw), `"status":"accepted"`, `"status":"review"`, 1),
	} {
		write(t, state, s)
		if _, err := o.Preview(t.Context()); err == nil {
			t.Fatal("unexpected persisted state")
		}
	}
	write(t, state, string(raw))
	p := f.preview(t)
	corrupt := f.a
	corrupt.Patch += "\n"
	if _, err := f.Publish(t.Context(), corrupt, Approval{Approved: true, Scope: p.Scope}); err == nil {
		t.Fatal("changed patch")
	}
	if _, err := o.Draft(t.Context(), func(_ context.Context, p Preview) bool {
		git(t, f.Checkout, "commit", "-qm", "move base")
		return true
	}); err == nil {
		t.Fatal("accepted stale base after approval")
	}
	if git(t, f.remote, "branch", "--list", "workngn/*") != "" {
		t.Fatal("pushed after rejected verification")
	}
}

func TestSourceRefusesUnexpectedMetadataAndHistory(t *testing.T) {
	f, o := sourceFixture(t)
	commit := git(t, f.Checkout, "cat-file", "commit", o.Commit) + "\n"
	branch := git(t, f.Checkout, "branch", "--list", "--format=%(refname)", "workngn/WNG-1-*")
	other := git(t, f.Checkout, "rev-parse", "HEAD^")
	unrelated := git(t, f.Checkout, "write-tree")
	for _, mutated := range []string{
		strings.Replace(commit, "author Workngn", "author Someone", 1),
		strings.Replace(commit, "committer Workngn", "committer Someone", 1),
		strings.Replace(commit, "\n\n", "\nprivate unreviewed\n\n", 1),
		strings.Replace(commit, "parent "+f.a.Base, "parent "+f.a.Base+"\nparent "+other, 1),
		strings.Replace(commit, strings.Split(commit, "\n")[0], "tree "+unrelated, 1),
	} {
		if mutated == commit {
			t.Fatal("stale fixture")
		}
		file := filepath.Join(filepath.Dir(f.config), "candidate")
		write(t, file, mutated)
		a := f.a
		a.Commit = git(t, f.Checkout, "hash-object", "-w", "-t", "commit", file)
		git(t, f.Checkout, "update-ref", branch, a.Commit)
		o.Commit = a.Commit
		saveEdit(t, o, a)
		if _, err := o.Preview(t.Context()); err == nil {
			t.Fatal("unexpected metadata, files or parent")
		}
	}
}

func TestSourceRefusesChangedDestination(t *testing.T) {
	f, o := sourceFixture(t)
	p := f.preview(t)
	// A different commit has appeared on the intended draft branch.
	git(t, f.remote, "update-ref", "refs/heads/"+p.Head, f.a.Base)
	if _, err := o.Preview(t.Context()); err == nil {
		t.Fatal("accepted conflicting head")
	}
	git(t, f.remote, "update-ref", "-d", "refs/heads/"+p.Head)
	git(t, f.remote, "update-ref", "refs/heads/main", git(t, f.remote, "rev-parse", "main^"))
	if _, err := o.Preview(t.Context()); err == nil {
		t.Fatal("accepted stale remote base")
	}
}
