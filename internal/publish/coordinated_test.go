package publish

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/workngn/workngn-next/internal/runner"
)

func coordinatedFixture(t *testing.T) (fixture, Owner, []map[string]any) {
	t.Helper()
	f, o := ownerFixture(t)
	paths := []string{"widget_test.js", "layout.css", "app.js"}
	for _, p := range paths {
		if err := os.WriteFile(filepath.Join(o.Checkout, p), []byte("// base "+p+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git(t, o.Checkout, append([]string{"add"}, paths...)...)
	git(t, o.Checkout, append([]string{"commit", "-qm", "ui", "--only"}, paths...)...)
	git(t, f.remote, "fetch", "--quiet", o.Checkout, "main:main")
	sources, err := runner.SelectSources(t.Context(), o.Checkout, paths)
	if err != nil {
		t.Fatal(err)
	}
	var records []map[string]any
	var previous []runner.Source
	for i, width := range []int{500, 480} {
		o.TicketID = fmt.Sprintf("WNG-%d", i+1)
		texts := []string{fmt.Sprintf("expect(width).toBe(%d);\n", width), sources[1].Content, fmt.Sprintf("const width = %d;", width)}
		r, err := runner.RecordEdits(t.Context(), o.Checkout, o.TicketID, sources, texts)
		if err != nil {
			t.Fatal(err)
		}
		files := make([]runner.EditFile, len(paths))
		for j, s := range sources {
			files[j] = runner.EditFile{Path: s.Path, Blob: s.Blob}
			if i > 0 {
				files[j].PreviousBlob = previous[j].Blob
			}
		}
		record := map[string]any{"id": o.TicketID, "status": "accepted", "provider": "codex", "edit": true, "base": r.Base, "commit": r.Commit, "files": files, "title": "Private task"}
		if i > 0 {
			records[0]["revisedBy"], records[0]["status"] = o.TicketID, "review"
			record["revisionOf"], record["previousCommit"], record["feedback"] = "WNG-1", o.Commit, "Private feedback"
		}
		_, previous, err = runner.CoordinatedPatch(t.Context(), o.Checkout, o.TicketID, r.Base, r.Commit, files, true)
		if err != nil {
			t.Fatal(err)
		}
		records = append(records, record)
		o.Commit = r.Commit
	}
	saveCoordinated(t, o, records)
	return f, o, records
}

func saveCoordinated(t *testing.T, o Owner, records []map[string]any) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"version": 1, "repo": o.Checkout, "tickets": records})
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(o.Data, "state.json"), string(raw))
}

func TestCoordinatedPreview(t *testing.T) {
	f, o, records := coordinatedFixture(t)
	p, err := o.Preview(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if p.Scope != "" || p.Commit != o.Commit || p.Visibility != "private" || strings.Contains(fmt.Sprint(p), "Private") || !strings.Contains(p.Metadata, "Source: Codex\n") || p.Metadata != git(t, o.Checkout, "cat-file", "commit", o.Commit)+"\n" || strings.Count(p.Patch, "diff --git") != 2 || len(p.Files) != 3 {
		t.Fatal("incorrect coordinated preview")
	}
	want := []PublishedFile{
		{Path: "widget_test.js", Content: "expect(width).toBe(480);\n"},
		{Path: "layout.css", Content: "// base layout.css\n", Unchanged: true},
		{Path: "app.js", Content: "const width = 480;"},
	}
	if !p.Coordinated || !reflect.DeepEqual(p.Files, want) {
		t.Fatal("wrong files or order")
	}
	a := Accepted{TicketID: o.TicketID, Commit: o.Commit, Base: p.BaseSHA, Patch: p.Patch, codexFiles: records[1]["files"].([]runner.EditFile)}
	if _, err := o.Publisher.Publish(t.Context(), a, Approval{Approved: true, Scope: strings.Repeat("a", 64)}); err != errCoordinated {
		t.Fatal("approval was not refused", err)
	}
	if _, err = o.Draft(t.Context(), func(context.Context, Preview) bool { t.Fatal("asked for approval"); return false }); err == nil {
		t.Fatal("draft allowed")
	}
	holdWorkspace(t, o)
	open, err := o.PreviewWhileOpen(t.Context())
	if err != nil || !reflect.DeepEqual(open, p) {
		t.Fatal("incorrect live preview", err)
	}
	if refs := git(t, f.remote, "for-each-ref", "refs/heads/workngn"); refs != "" {
		t.Fatal("unexpected publication")
	}
}

func TestCoordinatedProvenance(t *testing.T) {
	f, o, records := coordinatedFixture(t)
	for name, change := range map[string]func(parent, child map[string]any, files []runner.EditFile){
		"wrong provider":      func(_, c map[string]any, _ []runner.EditFile) { c["provider"] = "demo" },
		"manual":              func(_, c map[string]any, _ []runner.EditFile) { c["handoff"] = map[string]any{} },
		"unaccepted":          func(_, c map[string]any, _ []runner.EditFile) { c["status"] = "review" },
		"single":              func(_, c map[string]any, _ []runner.EditFile) { c["path"] = "app.js" },
		"foreign revision":    func(p, _ map[string]any, _ []runner.EditFile) { p["title"] = "Different task" },
		"wrong parent":        func(p, _ map[string]any, _ []runner.EditFile) { p["revisedBy"] = "WNG-3" },
		"wrong previous":      func(_, c map[string]any, _ []runner.EditFile) { c["previousCommit"] = o.Commit },
		"wrong previous blob": func(_, c map[string]any, files []runner.EditFile) { files[0].PreviousBlob = files[0].Blob },
		"context blob":        func(_, c map[string]any, files []runner.EditFile) { files[1].Blob = files[0].Blob },
		"omitted context":     func(_, c map[string]any, files []runner.EditFile) { c["files"] = []runner.EditFile{files[0], files[2]} },
		"reordered":           func(_, c map[string]any, files []runner.EditFile) { files[0], files[1] = files[1], files[0] },
	} {
		t.Run(name, func(t *testing.T) {
			parent, child := maps.Clone(records[0]), maps.Clone(records[1])
			files := slices.Clone(child["files"].([]runner.EditFile))
			child["files"] = files
			change(parent, child, files)
			saveCoordinated(t, o, []map[string]any{parent, child})
			if got, err := o.PreviewWhileOpen(t.Context()); err == nil || !reflect.DeepEqual(got, Preview{}) {
				t.Fatal("disclosed unverified edit")
			}
		})
	}
	// The locked terminal preview must also fail closed on a visibility change.
	saveCoordinated(t, o, records)
	script, err := os.ReadFile(f.GH)
	if err != nil {
		t.Fatal(err)
	}
	write(t, f.GH, strings.Replace(string(script), "cat pulls;;", `printf '%s' '{"full_name":"org/project","visibility":"public","private":false,"permissions":{"push":true}}' > metadata; cat pulls;;`, 1))
	if got, err := o.Preview(t.Context()); err != errDestination || !reflect.DeepEqual(got, Preview{}) {
		t.Fatal("stale visibility", err)
	}
}

func TestCoordinatedDesktopDraftRefused(t *testing.T) {
	f, o, _ := coordinatedFixture(t)
	dir, state := hold(t, o)
	_, err := o.session(t.Context(), dir, state, func(context.Context, Preview) bool {
		t.Fatal("unexpected coordinated approval request")
		return false
	}, childCommand(t))
	if err == nil {
		t.Fatal("unexpected session success")
	}
	if refs := git(t, f.remote, "for-each-ref", "refs/heads/workngn"); refs != "" {
		t.Fatal("unexpected publication")
	}
	if _, err := os.Stat(filepath.Join(o.Data, receiptFile(o.Commit))); !os.IsNotExist(err) {
		t.Fatal("unexpected receipt")
	}
}
