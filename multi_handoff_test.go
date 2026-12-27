package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMultiHandoff(t *testing.T) {
	a := fileFixture(t)
	run := func(args ...string) string {
		t.Helper()
		v, err := git(t.Context(), a.repo, args...)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	paths := []string{"calc/add_test.go", "calc/add.go", "layout.css", "ui.js", "app.ts", "style.css", "helper.js", "lib.go"}
	if err := os.Mkdir(filepath.Join(a.repo, "calc"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range paths {
		writeEdit(t, filepath.Join(a.repo, name), "// committed "+name+"\n")
	}
	run("add", ".")
	commit := func() {
		run("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "Test files")
	}
	commit()
	writeEdit(t, filepath.Join(a.repo, paths[1]), "// only staged")
	run("add", paths[1])
	writeEdit(t, filepath.Join(a.repo, paths[1]), "// only unstaged")
	dirty := run("status", "--porcelain")
	index := run("write-tree")
	call := func(id string, in map[string]any, status int) map[string]any {
		t.Helper()
		var out map[string]any
		if err := json.Unmarshal(fileResponse(t, a, "/api/tickets/WNG-"+id+"/handoff", fileKey, in, status), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, bad := range [][]string{{paths[0]}, {paths[0], paths[0]}, {paths[0], "../ui.js"}, {paths[1], "settings.js"}, append(paths, "more.ts")} {
		call("1", map[string]any{"action": "preview", "paths": bad}, 400)
	}
	prepare := func(id string, selected []string) string {
		p := call(id, map[string]any{"action": "preview", "paths": selected}, 200)
		files := p["files"].([]any)
		if len(files) != len(selected) || p["path"] != nil || p["blob"] != nil {
			t.Fatal("invalid selection")
		}
		for i, v := range files {
			f := v.(map[string]any)
			if f["path"] != selected[i] || f["content"] != "// committed "+selected[i]+"\n" || f["blob"] != run("rev-parse", "HEAD:"+selected[i]) {
				t.Fatal("wrong preview")
			}
		}
		req := map[string]any{"action": "prepare", "approved": true, "approval": p["approval"]}
		out := call(id, req, 200)
		call(id, req, 409)
		if out["status"] != "prepared" || out["dir"] != p["dir"] || out["files"].([]any)[0].(map[string]any)["content"] != nil {
			t.Fatal("invalid preparation")
		}
		dir := filepath.Join(out["dir"].(string), "files")
		for i, name := range selected {
			path := filepath.Join(dir, name)
			info, err := os.Lstat(path)
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
				t.Fatal("copy permissions")
			}
			raw, err := os.ReadFile(path)
			if err != nil || string(raw) != files[i].(map[string]any)["content"] {
				t.Fatal("copy differs from preview")
			}
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != len(selected) {
			t.Fatal("unexpected export")
		}
		return dir
	}
	call("1", map[string]any{"action": "preview", "paths": paths}, 200)
	first := prepare("1", paths[:3])
	hiddenFile(t, a)
	if post(a, "/api/tickets", createBody).Code != 200 {
		t.Fatal("second ticket")
	}
	second := prepare("2", paths[:2])
	if first == second {
		t.Fatal("reused directory")
	}
	review := map[string]any{"action": "review"}
	call("1", review, 409)
	writeEdit(t, filepath.Join(first, paths[1]), "package calc\nfunc add(a,b int) int { return a+b }\n")
	writeEdit(t, filepath.Join(first, paths[0]), "package calc\nimport \"testing\"\nfunc TestAdd(t *testing.T) { if add(1,2)!=3 { t.Fail() } }\n")
	writeEdit(t, filepath.Join(second, paths[1]), "// separate proposal")
	extra := filepath.Join(first, "calc", ".extra")
	writeEdit(t, extra, "extra")
	call("1", review, 409)
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	a = reopenFile(t, a)
	r := call("1", review, 200)
	other := call("2", review, 200)
	patch := r["patch"].(string)
	if strings.Count(patch, "diff --git") != 2 || !strings.Contains(patch, "+func TestAdd") || !strings.Contains(patch, "+func add") || strings.Contains(patch, "staged") || strings.Count(other["patch"].(string), "diff --git") != 1 || r["commit"] == other["commit"] {
		t.Fatal("wrong patch")
	}
	accept := map[string]any{"action": "accept", "approved": true, "commit": r["commit"], "patchDigest": patchHash(patch)}
	call("2", accept, 409)
	writeEdit(t, extra, "extra")
	call("1", accept, 409)
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	writeEdit(t, filepath.Join(first, "layout.css"), "unexpected")
	call("1", accept, 409)
	writeEdit(t, filepath.Join(first, "layout.css"), "// committed layout.css\n")
	a = reopenFile(t, a)
	if call("1", accept, 200)["status"] != "accepted" {
		t.Fatal("failed acceptance")
	}
	a = reopenFile(t, a)
	if call("1", map[string]any{"action": "read"}, 200)["patch"] != patch || run("status", "--porcelain") != dirty || run("write-tree") != index || run("rev-parse", "HEAD") != r["base"] {
		t.Fatal("lost review or changed checkout")
	}
	raw, err := a.root.ReadFile("state.json")
	if err != nil || strings.Contains(string(raw), "// committed") || strings.Contains(string(raw), "func TestAdd") {
		t.Fatal("stored source")
	}
	commit()
	saved := a.tickets[0]
	if got, err := a.transfer(saved).AcceptedPatch(t.Context(), saved.Base, saved.Blob, saved.Commit, false); err != nil || got != patch {
		t.Fatal("cannot verify shared summary after HEAD moved", err)
	}
	call("2", review, 409)
	call("2", map[string]any{"action": "accept", "approved": true, "commit": other["commit"], "patchDigest": other["patchDigest"]}, 409)
	call("2", map[string]any{"action": "cancel", "approved": true}, 200)
	a = reopenFile(t, a)
	if a.tickets[1].Status != "cancelled" {
		t.Fatal("lost cancellation")
	}
}
