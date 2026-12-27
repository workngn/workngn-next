package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const coordinatedBody = `{"title":"Fix ticket layout","description":"Read this once.","provider":"codex","paths":["web/layout.css","web/list.css"]}`
const listStyle = ".list { display: block; }\n"

func coordinatedFixture(t *testing.T) *codexTest {
	t.Helper()
	f := withFixture(t)
	web := filepath.Join(f.app.repo, "web")
	if err := os.MkdirAll(web, 0700); err != nil {
		t.Fatal(err)
	}
	change := func(file, content string) {
		if err := os.WriteFile(filepath.Join(web, file), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	change("layout.css", layout)
	change("list.css", listStyle)
	if _, err := git(t.Context(), f.app.repo, "add", "web"); err != nil {
		t.Fatal(err)
	}
	advance(t, f)
	change("layout.css", "unsaved local change")
	change("list.css", "staged local change")
	if _, err := git(t.Context(), f.app.repo, "add", "web/list.css"); err != nil {
		t.Fatal(err)
	}
	f.mode(t, "coordinated")
	f.call(t, f.owner, "codex/unlock", `{"code":"`+f.code+`"}`, 200)
	f.call(t, "", "tickets", coordinatedBody, 403)
	for _, bad := range []string{strings.Replace(coordinatedBody, "list.css", "layout.css", 1), strings.Replace(coordinatedBody, "list.css", "hidden.env", 1), strings.Replace(coordinatedBody, `"paths":`, `"path":"web/list.css","paths":`, 1)} {
		f.call(t, f.owner, "tickets", bad, 400)
	}
	f.call(t, f.owner, "tickets", coordinatedBody, 200)
	return f
}

func TestCoordinatedReview(t *testing.T) {
	f := coordinatedFixture(t)
	checkPrivateEdit(t, f, "backlog")
	p := f.call(t, f.owner, first+"preview", "{}", 200)
	if !strings.Contains(p.Prompt, "web/list.css") || !strings.Contains(p.Prompt, "480px") || !strings.Contains(p.Prompt, "display: block") || strings.Contains(p.Prompt, "local change") {
		t.Fatal("missing committed content or leaked workspace")
	}
	approve := `{"approval":"` + p.Approval + `","approved":true}`
	original := f.call(t, f.owner, first+"run", approve, 200).Tickets[0]
	if original.Status != "review" || strings.Count(original.Patch, "diff --git") != 2 || strings.Contains(original.Patch, "local change") {
		t.Fatal("missing full patch", original.Log)
	}
	checkPrivateEdit(t, f, "review")
	files := slices.Clone(*original.Files)
	altered := original
	altered.Files = &files
	files[0], files[1] = files[1], files[0]
	if _, err := altered.editPatch(t.Context(), f.app.repo, false); err == nil {
		t.Fatal("reordered selection verified")
	}
	files[0], files[1] = files[1], files[0]
	files[1].Blob = files[0].Blob
	if _, err := altered.editPatch(t.Context(), f.app.repo, false); err == nil {
		t.Fatal("changed input blob verified")
	}
	f.call(t, f.owner, first+"accept", `{"commit":"`+original.Commit+`","patchDigest":"wrong"}`, 409)
	f.call(t, f.owner, first+"revise", reviewInput(original, feedback), 200)
	const second = "tickets/WNG-2/"
	f.mode(t, "coordinated-revision")
	next := f.call(t, f.owner, second+"preview", "{}", 200)
	if !strings.Contains(next.Prompt, original.Commit) || !strings.Contains(next.Prompt, "overflow-wrap") || !strings.Contains(next.Prompt, "display: grid") {
		t.Fatal("missing previous revision")
	}
	result := f.call(t, f.owner, second+"run", `{"approval":"`+next.Approval+`","approved":true}`, 200).Tickets[1]
	if result.Status != "review" || !strings.Contains(result.Patch, "focus-visible") || strings.Count(result.Patch, "diff --git") != 2 {
		t.Fatal("missing revision", result.Log)
	}
	f.call(t, f.owner, second+"accept", reviewInput(original, ""), 409)
	f.call(t, f.owner, second+"accept", reviewInput(result, ""), 200)
	if staged, err := git(t.Context(), f.app.repo, "show", ":web/list.css"); err != nil || staged != "staged local change" {
		t.Fatal("index changed")
	}
	if dirty, err := os.ReadFile(filepath.Join(f.app.repo, "web/layout.css")); err != nil || string(dirty) != "unsaved local change" {
		t.Fatal("worktree changed")
	}
	f.server.Close()
	f.app.close()
	a, err := openApp(f.app.repo, f.app.root.Name())
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	for _, owner := range []bool{true, false} {
		raw, _ := json.Marshal(a.snapshot(t.Context(), project{}, owner))
		var out response
		if err := json.Unmarshal(raw, &out); err != nil || out.Tickets[1].Status != "accepted" || (owner && out.Tickets[1].Patch != result.Patch) || (!owner && strings.Contains(string(raw), "web/list.css")) {
			t.Fatal("restart lost private acceptance")
		}
	}
}

func TestCoordinatedCancel(t *testing.T) { exerciseCancel(t, coordinatedFixture(t), "coordinated") }

func TestCoordinatedPartialAndStale(t *testing.T) {
	f := coordinatedFixture(t)
	consent := f.preview(t)
	f.mode(t, "partial")
	bad := f.call(t, f.owner, first+"run", consent, 200).Tickets[0]
	if bad.Status != "failed" || bad.Commit != "" || bad.Patch != "" {
		t.Fatal("partial response exposed")
	}
	if heads, err := git(t.Context(), f.app.repo, "branch", "--list", "workngn/*"); err != nil || heads != "" {
		t.Fatal("partial branch recorded")
	}
	f.call(t, f.owner, first+"run", consent, 409)
	f.mode(t, "coordinated")
	consent = f.preview(t)
	advance(t, f)
	f.call(t, f.owner, first+"run", consent, 409)
	f.call(t, f.owner, first+"preview", "{}", 409)
}

func TestCoordinatedLinkedReview(t *testing.T) {
	f := linkedCodexFixture(t)
	// The second file is useful context but needs no changes.
	const original = ".list { display: grid; }\n"
	if err := os.WriteFile(filepath.Join(f.app.repo, "web/list.css"), []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := git(t.Context(), f.app.repo, "add", "web/list.css"); err != nil {
		t.Fatal(err)
	}
	advance(t, f)
	f.mode(t, "coordinated")
	selection := linkedSwitch(t, f, `"paths":["web/layout.css","web/list.css"]`)
	f.call(t, fileKey, second+"edit", selection, 403)
	f.call(t, f.owner, second+"edit", selection, 200)
	preview := f.call(t, f.owner, second+"preview", "{}", 200)
	if !strings.Contains(preview.Prompt, "display: grid") {
		t.Fatal("context file not disclosed")
	}
	result := f.call(t, f.owner, second+"run", `{"approved":true,"approval":"`+preview.Approval+`"}`, 200).Tickets[1]
	if result.Status != "review" || strings.Count(result.Patch, "diff --git") != 1 || strings.Contains(result.Patch, "list.css") || result.Files == nil || len(*result.Files) != 2 {
		t.Fatal("context selection changed")
	}
	f.call(t, f.owner, second+"accept", reviewInput(result, ""), 200)
	if len(f.app.workspace.data.Messages) != 2 {
		t.Fatal("shared without consent")
	}
	const summary = "Project ticket WNG-1 · Git review WNG-2 accepted locally. No merge or push."
	share, _ := json.Marshal(map[string]any{"approved": true, "commit": result.Commit, "patchDigest": patchHash(result.Patch), "summary": summary})
	f.call(t, "", second+"share", string(share), 403)
	f.call(t, f.owner, second+"share", string(share), 200)
	state := receiptRequest(t, f.app, "workspace", "", "", 200)
	if !strings.Contains(state, summary) || strings.Contains(state, "list.css") || strings.Contains(state, "layout.css") || strings.Contains(state, result.Commit) {
		t.Fatal("private linked proposal exposed")
	}
}
