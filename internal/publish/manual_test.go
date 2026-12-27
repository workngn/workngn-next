package publish

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/workngn/workngn-next/internal/runner"
)

func manualFixture(t *testing.T) (fixture, Owner, runner.Handoff) {
	t.Helper()
	f, o := sourceFixture(t)
	id := strings.Repeat("A", 26)
	h := runner.Handoff{Repo: o.Checkout, TicketID: o.TicketID, Path: sourcePath, Dir: filepath.Join(o.Data, "handoff-"+o.TicketID+"-"+id)}
	task := "Private request\n\nKeep this local\n"
	h.ExpectedScope = h.TicketScope(f.a.Base, f.a.Blob, task)
	if err := h.Prepare(t.Context(), task); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(h.Dir, "files", sourcePath), replacement)
	result, err := h.Review(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = h.Accept(t.Context(), result.Commit); err != nil {
		t.Fatal(err)
	}
	o.Commit = result.Commit
	f.a.Commit, f.a.Patch = result.Commit, result.Patch
	record := map[string]any{"id": o.TicketID, "provider": "demo", "status": "accepted", "title": "Private request", "description": "Keep this local", "base": f.a.Base, "blob": f.a.Blob, "path": sourcePath, "commit": o.Commit, "handoff": map[string]string{"id": id, "scope": h.ExpectedScope}}
	raw, err := json.Marshal(map[string]any{"version": 1, "repo": o.Checkout, "tickets": []any{record}})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(o.Data, "state.json"), string(raw))
	return f, o, h
}

func TestManualDraft(t *testing.T) {
	f, o, h := manualFixture(t)
	p, err := o.Preview(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if p.Content != replacement || p.Path != sourcePath || p.Commit != o.Commit || p.Patch != f.a.Patch || p.BaseSHA != f.a.Base ||
		p.Metadata != git(t, o.Checkout, "cat-file", "commit", o.Commit)+"\n" || !strings.Contains(p.Metadata, "Source: Manual\nHandoff: "+h.ExpectedScope+"\n") || p.Visibility != "private" || p.Repository != o.Repository {
		t.Fatal("incomplete preview")
	}
	shown := fmt.Sprint(p)
	for _, private := range []string{o.Data, o.Checkout, "Private request", "Keep this local", "private staged bytes", "private working bytes", "Codex"} {
		if strings.Contains(shown, private) {
			t.Fatal("private data or wrong attribution")
		}
	}
	f.draft(t, p)
	approve := func(_ context.Context, v Preview) bool { return reflect.DeepEqual(v, p) }
	r, err := o.Draft(t.Context(), approve)
	if err != nil || r.Commit != o.Commit || r.Head != p.Head {
		t.Fatal("draft", err)
	}
	if git(t, f.remote, "rev-parse", p.Head) != o.Commit || git(t, f.remote, "diff", "--name-only", p.BaseSHA, o.Commit) != sourcePath {
		t.Fatal("wrong publication")
	}
	// Losing the local receipt must not result in a second pull request.
	if err = os.Remove(filepath.Join(o.Data, receiptFile(o.Commit))); err != nil {
		t.Fatal(err)
	}
	if _, err = o.Draft(t.Context(), func(_ context.Context, v Preview) bool { return v.Scope == p.Scope && v.ExistingURL == r.URL }); err != nil {
		t.Fatal(err)
	}
	attempts, _ := os.ReadFile(filepath.Join(f.config, "count"))
	if string(attempts) != "post\n" {
		t.Fatal("duplicate draft")
	}
	branch := git(t, o.Checkout, "for-each-ref", "--format=%(refname)", "--points-at", o.Commit, "refs/heads/workngn")
	git(t, o.Checkout, "update-ref", branch, p.BaseSHA)
	if _, err = o.Preview(t.Context()); err == nil {
		t.Fatal("moved local branch")
	}
	if saved, err := o.Status(t.Context()); err != nil || saved.URL != r.URL {
		t.Fatal("lost historical status", err)
	}
	git(t, o.Checkout, "update-ref", branch, o.Commit)
	git(t, f.remote, "update-ref", "refs/heads/"+p.Head, p.BaseSHA)
	if _, err = o.Preview(t.Context()); err == nil {
		t.Fatal("moved draft branch")
	}
}

func TestManualMarker(t *testing.T) {
	_, o, h := manualFixture(t)
	for _, name := range []string{"accepted", "scope", fmt.Sprintf("review-%x", sha256.Sum256([]byte(replacement))), "files/TASK.txt", "files/" + sourcePath} {
		file := filepath.Join(h.Dir, name)
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.Remove(file); err != nil {
			t.Fatal(err)
		}
		if _, err = o.Preview(t.Context()); err == nil {
			t.Fatalf("missing %s", name)
		}
		if _, err = os.Stat(file); !os.IsNotExist(err) {
			t.Fatal("recreated marker")
		}
		if err := os.WriteFile(file, []byte("changed"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = o.Preview(t.Context()); err == nil {
			t.Fatalf("changed %s", name)
		}
		write(t, file, string(raw))
	}
	if _, err := o.Preview(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestManualTicketBinding(t *testing.T) {
	f, o, h := manualFixture(t)
	state := filepath.Join(o.Data, "state.json")
	raw, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{
		{"Private request", "Changed title"}, {"Keep this local", "Changed description"},
		{sourcePath, "other.css"}, {f.a.Blob, strings.Repeat("f", 40)},
		{h.ExpectedScope, strings.Repeat("0", 64)},
		{strings.Repeat("A", 26), "../outside"},
		{"accepted", "review"}, {"demo", "codex"}, {`"handoff":`, `"edit":true,"handoff":`},
	} {
		modified := strings.Replace(string(raw), change[0], change[1], 1)
		if modified == string(raw) {
			t.Fatal("invalid fixture")
		}
		write(t, state, modified)
		if _, err := o.Preview(t.Context()); err == nil {
			t.Fatal("changed private record accepted")
		}
	}
	write(t, state, string(raw))
	approved := false
	_, err = o.Draft(t.Context(), func(_ context.Context, v Preview) bool {
		approved = true
		write(t, filepath.Join(h.Dir, "files", sourcePath), "changed after preview")
		return true
	})
	if !approved || err == nil || git(t, f.remote, "branch", "--list", "workngn/*") != "" {
		t.Fatal("did not recheck the proposed bytes before push")
	}
}

func TestManualCommitBinding(t *testing.T) {
	f, o, h := manualFixture(t)
	state := filepath.Join(o.Data, "state.json")
	raw, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	original := o.Commit
	commit := git(t, o.Checkout, "cat-file", "commit", original) + "\n"
	branch := git(t, o.Checkout, "for-each-ref", "--format=%(refname)", "--points-at", original, "refs/heads/workngn")
	// Even matching private references cannot authorize arbitrary metadata or
	// additional files. Keep the approved file unchanged in the extra tree.
	git(t, o.Checkout, "read-tree", original)
	git(t, o.Checkout, "update-index", "--add", "--cacheinfo", "100644", f.a.Blob, "extra.css")
	extra := git(t, o.Checkout, "write-tree")
	for _, mutated := range []string{
		strings.Replace(commit, "author Workngn", "author Someone", 1),
		strings.Replace(commit, "committer Workngn", "committer Someone", 1),
		strings.Replace(commit, "Source: Manual", "Source: Codex", 1),
		strings.Replace(commit, h.ExpectedScope, strings.Repeat("a", 64), 1),
		strings.Replace(commit, strings.Split(commit, "\n")[0], "tree "+extra, 1),
	} {
		if mutated == commit {
			t.Fatal("invalid fixture")
		}
		candidate := filepath.Join(filepath.Dir(f.config), "candidate")
		write(t, candidate, mutated)
		o.Commit = git(t, o.Checkout, "hash-object", "-w", "-t", "commit", candidate)
		git(t, o.Checkout, "update-ref", branch, o.Commit)
		write(t, state, strings.Replace(string(raw), original, o.Commit, 1))
		write(t, filepath.Join(h.Dir, "accepted"), o.Commit)
		write(t, filepath.Join(h.Dir, fmt.Sprintf("review-%x", sha256.Sum256([]byte(replacement)))), o.Commit)
		if _, err := o.Preview(t.Context()); err == nil {
			t.Fatal("unexpected manual metadata or tree")
		}
	}
}

// A separate editor can still write to the proposal while the publisher is
// checking the destination. Simulate that change on the final lookup.
func TestManualChangedDuringLookup(t *testing.T) {
	f, o, h := manualFixture(t)
	script, err := os.ReadFile(f.GH)
	if err != nil {
		t.Fatal(err)
	}
	write(t, f.GH, strings.Replace(string(script), "cat pulls;;", `if [ -f change ]; then printf changed > "$(cat change)"; fi; cat pulls;;`, 1))
	proposal := filepath.Join(h.Dir, "files", sourcePath)
	_, err = o.Draft(t.Context(), func(_ context.Context, p Preview) bool {
		write(t, filepath.Join(f.config, "change"), proposal)
		return true
	})
	data, _ := os.ReadFile(proposal)
	if string(data) != "changed" {
		t.Fatal("fixture did not update the proposal")
	}
	if err == nil || git(t, f.remote, "branch", "--list", "workngn/*") != "" {
		t.Fatal("pushed after proposal changed")
	}
}
