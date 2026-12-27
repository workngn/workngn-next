package publish

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/workngn/workngn-next/internal/runner"
)

func multiFixture(t *testing.T) (fixture, Owner, runner.Handoff) {
	t.Helper()
	f, o := ownerFixture(t)
	o.TicketID = "WNG-1"
	paths := []string{"widget_test.js", "layout.css", "app.js"}
	for _, path := range paths {
		if err := os.WriteFile(filepath.Join(o.Checkout, path), []byte("// base "+path+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git(t, o.Checkout, append([]string{"add"}, paths...)...)
	git(t, o.Checkout, append([]string{"commit", "-qm", "ui", "--only"}, paths...)...)
	git(t, f.remote, "fetch", "--quiet", o.Checkout, "main:main")
	id := strings.Repeat("A", 26)
	h := runner.Handoff{Repo: o.Checkout, TicketID: o.TicketID, Dir: filepath.Join(o.Data, "handoff-"+o.TicketID+"-"+id)}
	sources, err := runner.SelectSources(t.Context(), o.Checkout, paths)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sources {
		h.Files = append(h.Files, runner.HandoffFile{Path: s.Path, Blob: s.Blob})
	}
	h.ExpectedScope = h.TicketScope(sources[0].Base, "", "Private task\n")
	if err := h.Prepare(t.Context(), "Private task\n"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(h.Dir, "files", paths[0]), "expect(width).toBe(480);\n")
	write(t, filepath.Join(h.Dir, "files", paths[2]), "const width = 480;")
	r, err := h.Review(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = h.Accept(t.Context(), r.Commit); err != nil {
		t.Fatal(err)
	}
	o.Commit = r.Commit
	record := map[string]any{"id": o.TicketID, "provider": "demo", "status": "accepted", "title": "Private task", "base": r.Base, "commit": r.Commit, "handoff": map[string]any{"id": id, "scope": h.ExpectedScope, "files": h.Files}}
	raw, err := json.Marshal(map[string]any{"version": 1, "repo": o.Checkout, "tickets": []any{record}})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(o.Data, "state.json"), string(raw))
	return f, o, h
}

func TestMultiManualDraft(t *testing.T) {
	f, o, h := multiFixture(t)
	p, err := o.Preview(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if p.Metadata != git(t, o.Checkout, "cat-file", "commit", o.Commit)+"\n" || !strings.Contains(p.Metadata, h.ExpectedScope) || strings.Count(p.Patch, "diff --git") != 2 || strings.Contains(fmt.Sprint(p), "Private task") {
		t.Fatal("incorrect public metadata")
	}
	if p.Path != "" || p.Content != "" || len(p.Files) != 2 ||
		p.Files[0] != (PublishedFile{Path: "widget_test.js", Content: "expect(width).toBe(480);\n"}) ||
		p.Files[1] != (PublishedFile{Path: "app.js", Content: "const width = 480;"}) ||
		strings.Contains(fmt.Sprint(p), "// base layout.css") || !strings.Contains(p.Metadata, "widget_test.js, layout.css, app.js") {
		t.Fatal("preview must show every changed file in full and disclose unchanged paths in metadata")
	}
	f.draft(t, p)
	r, err := o.Draft(t.Context(), func(_ context.Context, v Preview) bool { return v.Scope == p.Scope })
	if err != nil || r.Commit != o.Commit {
		t.Fatal("draft", err)
	}
	if got := git(t, f.remote, "diff", "--name-only", p.BaseSHA, o.Commit); got != "app.js\nwidget_test.js" {
		t.Fatal("wrong changed files", got)
	}
	if saved, err := o.Status(t.Context()); err != nil || saved.URL != r.URL || saved.Commit != o.Commit {
		t.Fatal("missing receipt")
	}
}

func TestMultiManualSelection(t *testing.T) {
	f, o, h := multiFixture(t)
	state := filepath.Join(o.Data, "state.json")
	data, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	original := string(data)
	fields, _ := json.Marshal(h.Files)
	reordered, _ := json.Marshal([]runner.HandoffFile{h.Files[1], h.Files[0], h.Files[2]})
	for _, invalid := range []string{
		strings.Replace(original, "accepted", "review", 1),
		strings.Replace(original, h.Files[1].Blob, strings.Repeat("a", 40), 1),
		strings.Replace(original, string(fields), string(reordered), 1),
		strings.Replace(original, string(fields), "[]", 1),
		strings.Replace(original, "Private task", "Another task", 1),
	} {
		if invalid == original {
			t.Fatal("invalid fixture")
		}
		write(t, state, invalid)
		if _, err := o.Preview(t.Context()); err == nil {
			t.Fatal("stale or missing approval")
		}
	}
	write(t, state, original)
	marker := filepath.Join(h.Dir, "accepted")
	write(t, marker, strings.Repeat("a", 40))
	if _, err := o.Preview(t.Context()); err == nil {
		t.Fatal("wrong private acceptance")
	}
	write(t, marker, o.Commit)
	stale := filepath.Join(h.Dir, "files", "layout.css")
	asked := false
	_, err = o.Draft(t.Context(), func(_ context.Context, v Preview) bool {
		asked = true
		write(t, stale, "// context changed during approval")
		return true
	})
	if !asked || err == nil || git(t, f.remote, "branch", "--list", "workngn/*") != "" {
		t.Fatal("published a stale edit")
	}
}

func TestMultiManualRecheckAtUpload(t *testing.T) {
	f, o, _ := multiFixture(t)
	script, err := os.ReadFile(f.GH)
	if err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(o.Data, "state.json")
	write(t, f.GH, strings.Replace(string(script), "cat pulls;;", `if [ -f change ]; then printf '{}' > "$(cat change)"; fi; cat pulls;;`, 1))
	_, err = o.Draft(t.Context(), func(_ context.Context, v Preview) bool {
		write(t, filepath.Join(f.config, "change"), state)
		return true
	})
	raw, _ := os.ReadFile(state)
	if string(raw) != "{}" || err == nil || git(t, f.remote, "branch", "--list", "workngn/*") != "" {
		t.Fatal("private approval was not rechecked after the destination lookup")
	}
}

// A standalone CLI acceptance stays outside desktop publication even if a
// handoff directory and ticket are given the same names as desktop records.
func TestStandaloneSetCannotPublish(t *testing.T) {
	f, o, h := multiFixture(t)
	id := strings.Repeat("B", 26)
	standalone := runner.Handoff{TicketID: o.TicketID, Repo: o.Checkout, Dir: filepath.Join(o.Data, "handoff-"+o.TicketID+"-"+id)}
	for _, file := range h.Files {
		standalone.Files = append(standalone.Files, runner.HandoffFile{Path: file.Path})
	}
	if err := standalone.Prepare(t.Context(), "Private task\n"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(standalone.Dir, "files", "app.js"), "const width = 100;")
	result, err := standalone.Review(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = standalone.Accept(t.Context(), result.Commit); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(standalone.Dir, "scope"))
	if err != nil {
		t.Fatal(err)
	}
	o.Commit = result.Commit
	record := map[string]any{"id": o.TicketID, "provider": "demo", "status": "accepted", "title": "Private task", "base": result.Base, "commit": result.Commit, "handoff": map[string]any{"id": id, "scope": string(raw), "files": h.Files}}
	data, err := json.Marshal(map[string]any{"version": 1, "repo": o.Checkout, "tickets": []any{record}})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(o.Data, "state.json"), string(data))
	if _, err = o.Preview(t.Context()); err == nil || git(t, f.remote, "branch", "--list", "workngn/*") != "" {
		t.Fatal("standalone handoff became publishable")
	}
}

func TestMultiManualVisibilityAtUpload(t *testing.T) {
	f, o, _ := multiFixture(t)
	script, err := os.ReadFile(f.GH)
	if err != nil {
		t.Fatal(err)
	}
	write(t, f.GH, strings.Replace(string(script), "cat pulls;;", `if [ -f change ]; then cp change metadata; fi; cat pulls;;`, 1))
	confirmed := false
	_, err = o.Draft(t.Context(), func(_ context.Context, v Preview) bool {
		if v.Visibility != "private" {
			t.Fatal("wrong initial visibility")
		}
		confirmed = true
		write(t, filepath.Join(f.config, "change"), `{"full_name":"org/project","visibility":"public","private":false,"permissions":{"push":true}}`)
		return true
	})
	if !confirmed || err == nil || git(t, f.remote, "branch", "--list", "workngn/*") != "" {
		t.Fatal("published after repository became public")
	}
}
