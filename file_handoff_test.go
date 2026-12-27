package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/workngn/workngn-next/internal/publish"
)

const fileKey = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
const fileEndpoint = "/api/tickets/WNG-1/handoff"

func fileApp(t *testing.T, repo, data string) *app {
	t.Helper()
	a, err := openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.close)
	a.desktop = true
	a.handoffKey = sha256.Sum256([]byte(fileKey))
	return a
}

func fileFixture(t *testing.T) *app {
	t.Helper()
	repo := repository(t)
	if err := os.WriteFile(filepath.Join(repo, "layout.css"), []byte("body { color: red; }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "layout.css"}, {"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "Fixture"}} {
		if _, err := git(t.Context(), repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	a := fileApp(t, repo, t.TempDir())
	if post(a, "/api/tickets", createBody).Code != 200 {
		t.Fatal("create ticket")
	}
	return a
}

func fileResponse(t *testing.T, a *app, path, key string, body any, want int) []byte {
	t.Helper()
	wire, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "http://"+host+path, bytes.NewReader(wire))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Workspace-ID", a.workspaceID)
	r.Header.Set("X-Workngn-Handoff", key)
	w := httptest.NewRecorder()
	a.handler(host).ServeHTTP(w, r)
	if w.Code != want || strings.Contains(w.Body.String(), fileKey) {
		t.Fatalf("%s: wanted %d got %d", path, want, w.Code)
	}
	return w.Body.Bytes()
}

func fileRequest(t *testing.T, a *app, path, key string, body any, want int) map[string]string {
	t.Helper()
	var out map[string]string
	if err := json.Unmarshal(fileResponse(t, a, path, key, body, want), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestFileHandoff(t *testing.T) {
	a := fileFixture(t)
	call := func(body map[string]any, status int) map[string]string {
		return fileRequest(t, a, fileEndpoint, fileKey, body, status)
	}
	preview := map[string]any{"action": "preview", "path": "layout.css"}
	fileRequest(t, a, fileEndpoint, "", preview, 403)
	p := call(preview, 200)
	if p["content"] != "body { color: red; }\n" || p["task"] != "Draft a task\n" || p["approval"] == "" || !filepath.IsAbs(p["dir"]) {
		t.Fatal("bad preview")
	}
}

func previewFile(t *testing.T, a *app) map[string]string {
	t.Helper()
	return fileRequest(t, a, fileEndpoint, fileKey, map[string]any{"action": "preview", "path": "layout.css"}, 200)
}

func fileCall(t *testing.T, a *app, action string, status int) map[string]string {
	t.Helper()
	return fileRequest(t, a, fileEndpoint, fileKey, map[string]any{"action": action}, status)
}

func prepareCopy(t *testing.T, a *app) string {
	t.Helper()
	p := previewFile(t, a)
	prepare := map[string]any{"action": "prepare", "approval": p["approval"], "approved": true}
	out := fileRequest(t, a, fileEndpoint, fileKey, prepare, 200)
	if out["status"] != "prepared" || out["dir"] != p["dir"] || out["base"] != p["base"] || out["content"] != "" || out["approval"] != "" {
		t.Fatal("changed preview")
	}
	fileRequest(t, a, fileEndpoint, fileKey, prepare, 409)
	return filepath.Join(out["dir"], "files", "layout.css")
}

func reopenFile(t *testing.T, a *app) *app {
	t.Helper()
	dir := a.root.Name()
	a.close()
	return fileApp(t, a.repo, dir)
}

func writeEdit(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func fileDecision(view map[string]string) map[string]any {
	digest := sha256.Sum256([]byte(view["patch"]))
	return map[string]any{"action": "accept", "approved": true, "commit": view["commit"], "patchDigest": fmt.Sprintf("%x", digest)}
}

func hiddenFile(t *testing.T, a *app) {
	t.Helper()
	w := httptest.NewRecorder()
	a.handler(host).ServeHTTP(w, httptest.NewRequest("GET", "http://"+host+"/api/state", nil))
	var state struct {
		DesktopHandoff bool
		Tickets        []map[string]any
	}
	if json.Unmarshal(w.Body.Bytes(), &state) != nil || !state.DesktopHandoff || len(state.Tickets) != 1 || len(state.Tickets[0]) != 3 ||
		state.Tickets[0]["id"] != "WNG-1" || state.Tickets[0]["handoff"] != true || state.Tickets[0]["status"] != a.tickets[0].Status {
		t.Fatal("handoff observer disclosure")
	}
	for _, action := range []string{"run", "accept", "revise", "preview", "cancel"} {
		body := "{}"
		if action == "accept" {
			body = `{"commit":"` + a.tickets[0].Commit + `"}`
		}
		if w := post(a, "/api/tickets/WNG-1/"+action, body); w.Code != 409 {
			t.Fatal("old action available", action, w.Code)
		}
	}
}

func TestFileHandoffRevisionAndRestart(t *testing.T) {
	a := fileFixture(t)
	checkout := filepath.Join(a.repo, "layout.css")
	writeEdit(t, checkout, "staged")
	if _, err := git(t.Context(), a.repo, "add", "layout.css"); err != nil {
		t.Fatal(err)
	}
	writeEdit(t, checkout, "unsaved")
	file := prepareCopy(t, a)
	hiddenFile(t, a)
	a = reopenFile(t, a)
	if fileCall(t, a, "read", 200)["status"] != "prepared" {
		t.Fatal("lost prepared state")
	}
	fileCall(t, a, "review", 409)
	writeEdit(t, file, "body { color: blue; }\n")
	first := fileCall(t, a, "review", 200)
	if first["commit"] == "" || !strings.Contains(first["patch"], "+body { color: blue; }") || first["patchDigest"] != fileDecision(first)["patchDigest"] {
		t.Fatal("missing reviewed identity")
	}
	hiddenFile(t, a)
	a = reopenFile(t, a)
	if got := fileCall(t, a, "read", 200); got["patch"] != first["patch"] || got["commit"] != first["commit"] {
		t.Fatal("lost review")
	}
	writeEdit(t, file, "body { color: green; }\n")
	fileRequest(t, a, fileEndpoint, fileKey, fileDecision(first), 409)
	second := fileCall(t, a, "review", 200)
	if first["commit"] == second["commit"] || second["base"] != first["base"] || !strings.Contains(second["patch"], "+body { color: green; }") {
		t.Fatal("stale revision")
	}
	fileRequest(t, a, fileEndpoint, fileKey, fileDecision(first), 409)
	wrong := fileDecision(second)
	wrong["patchDigest"] = first["patchDigest"]
	fileRequest(t, a, fileEndpoint, fileKey, wrong, 409)
	accepted := fileRequest(t, a, fileEndpoint, fileKey, fileDecision(second), 200)
	if accepted["status"] != "accepted" || accepted["commit"] != second["commit"] {
		t.Fatal("wrong acceptance")
	}
	a = reopenFile(t, a)
	hiddenFile(t, a)
	if fileCall(t, a, "read", 200)["status"] != "accepted" {
		t.Fatal("lost acceptance")
	}
	fileCall(t, a, "review", 409)
	fileRequest(t, a, fileEndpoint, fileKey, fileDecision(second), 409)
	index, err := git(t.Context(), a.repo, "show", ":layout.css")
	if err != nil || index != "staged" {
		t.Fatal("staged version changed")
	}
	raw, err := os.ReadFile(checkout)
	if err != nil || string(raw) != "unsaved" {
		t.Fatal("local edits changed")
	}
	raw, err = a.root.ReadFile("state.json")
	if err != nil || strings.Contains(string(raw), "body {") || strings.Contains(string(raw), fileKey) {
		t.Fatal("stored source, patch or capability")
	}
}

func TestFileHandoffInterruption(t *testing.T) {
	for _, stage := range []string{"prepare", "review", "accept"} {
		t.Run(stage, func(t *testing.T) {
			a := fileFixture(t)
			file := prepareCopy(t, a)
			if stage != "prepare" {
				writeEdit(t, file, "body { color: green; }\n")
			}
			if stage == "accept" {
				fileCall(t, a, "review", 200)
			}
			before := a.tickets[0]
			if !a.reserveFile(httptest.NewRecorder(), 0, before) {
				t.Fatal("could not save interruption marker")
			}
			// Simulate losing the process between the filesystem effect and the
			// durable ticket update. Even a written acceptance marker is insufficient.
			h := a.transfer(before)
			switch stage {
			case "review":
				if _, err := h.Review(t.Context()); err != nil {
					t.Fatal(err)
				}
			case "accept":
				if err := h.Accept(t.Context(), before.Commit); err != nil {
					t.Fatal(err)
				}
			}
			a = reopenFile(t, a)
			view := fileCall(t, a, "read", 200)
			if view["status"] != "interrupted" || view["dir"] != h.Dir {
				t.Fatal("interruption silently advanced or lost the folder")
			}
			if _, err := os.Stat(file); err != nil {
				t.Fatal("lost editable file")
			}
			fileCall(t, a, "review", 409)
			hiddenFile(t, a)
			if fileCall(t, reopenFile(t, a), "read", 200)["status"] != "interrupted" {
				t.Fatal("interruption was replayed")
			}
		})
	}
}

func TestFileHandoffBoundaries(t *testing.T) {
	a := fileFixture(t)
	prepare := func(p map[string]string) {
		fileRequest(t, a, fileEndpoint, fileKey, map[string]any{"action": "prepare", "approved": true, "approval": p["approval"]}, 409)
	}
	p := previewFile(t, a)
	a.filePreview.expires = time.Now().Add(-time.Minute)
	prepare(p)
	if _, err := os.Stat(p["dir"]); !os.IsNotExist(err) {
		t.Fatal("expired preview wrote a file")
	}
	p = previewFile(t, a)
	if _, err := git(t.Context(), a.repo, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-qm", "New base"); err != nil {
		t.Fatal(err)
	}
	prepare(p)
	if _, err := os.Stat(p["dir"]); !os.IsNotExist(err) {
		t.Fatal("stale source copied")
	}
	if fileCall(t, a, "read", 200)["status"] != "interrupted" {
		t.Fatal("did not preserve failed preparation")
	}
}

func TestFileHandoffCancellation(t *testing.T) {
	a := fileFixture(t)
	file := prepareCopy(t, a)
	writeEdit(t, file, "body { color: green; }\n")
	writeEdit(t, filepath.Join(filepath.Dir(file), "TASK.txt"), "unrelated task")
	fileCall(t, a, "review", 409)
	fileCall(t, a, "cancel", 409)
	fileRequest(t, a, fileEndpoint, fileKey, map[string]any{"action": "cancel", "approved": true}, 200)
	a = reopenFile(t, a)
	if view := fileCall(t, a, "read", 200); view["status"] != "cancelled" {
		t.Fatal("lost cancellation")
	}
	fileCall(t, a, "review", 409)
	if data, err := os.ReadFile(file); err != nil || !strings.Contains(string(data), "green") {
		t.Fatal("deleted edits")
	}
}

func TestFileHandoffConcurrentActions(t *testing.T) {
	a := fileFixture(t)
	file := prepareCopy(t, a)
	writeEdit(t, file, "body { color: green; }\n")
	wait, release := pauseIndexes(t)
	done := make(chan int, 1)
	defer func() {
		release()
		if code := <-done; code != 200 {
			t.Errorf("review returned %d", code)
		}
	}()
	req := httptest.NewRequest("POST", "http://"+host+fileEndpoint, strings.NewReader(`{"action":"review"}`))
	req.Header.Set("X-Workspace-ID", a.workspaceID)
	req.Header.Set("X-Workngn-Handoff", fileKey)
	req.Header.Set("Content-Type", "application/json")
	go func() {
		w := httptest.NewRecorder()
		a.handler(host).ServeHTTP(w, req)
		done <- w.Code
	}()
	wait(1)
	fileRequest(t, a, fileEndpoint, fileKey, map[string]any{"action": "cancel", "approved": true}, 409)
	for _, action := range []string{"run", "accept", "cancel"} {
		if post(a, "/api/tickets/WNG-1/"+action, "{}").Code != 409 {
			t.Fatal("concurrent action accepted")
		}
	}
}

func TestFileHandoffPipe(t *testing.T) {
	a := fileFixture(t)
	repo, err := filepath.EvalSymlinks(a.repo)
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "workngn-next")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v %s", err, out)
	}
	args := []string{"-desktop", "-desktop-handoff", "-repo", repo, "-listen", "127.0.0.1:0"}
	h := startPrivateHelper(t, binary, fileKey, args...)
	line, err := h.output.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "http://127.0.0.1:") || strings.ContainsAny(line, "?#@") {
		t.Fatal("missing private helper origin")
	}
	h.url = strings.TrimSuffix(line, "/\n")
	state := h.request(t, "state", "", fileKey, 200)
	if state.Codex.Ready || state.Codex.Unlocked {
		t.Fatal("handoff unlocked a provider")
	}
	h.workspace = state.WorkspaceID
	h.request(t, "tickets", createBody, "", 200)
	const preview = `{"action":"preview","path":"layout.css"}`
	const path = "tickets/WNG-1/handoff"
	h.request(t, path, preview, fileKey, 403)
	h.request(t, "codex/check", "{}", fileKey, 404)
	req := h.prepare(t, path, preview, "")
	req.Header.Set("X-Workngn-Handoff", fileKey)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.StatusCode != 200 || bytes.Contains(raw, []byte(fileKey)) || !bytes.Contains(raw, []byte("color: red")) {
		t.Fatal("wrong capability scope")
	}
	h.finish(t)
}

func TestPrivateFileReceipt(t *testing.T) {
	a := fileFixture(t)
	writeEdit(t, prepareCopy(t, a), "body { color: green; }\n")
	view := fileCall(t, a, "review", 200)
	id, commit := view["ticketID"], view["commit"]
	receipt := publish.Receipt{
		Version: 1, TicketID: id, Commit: commit, Repository: "example/project",
		Base: "main", Head: "workngn/" + id + "-" + commit, URL: "https://github.com/example/project/pull/7",
		State: "merged", MergeCommit: strings.Repeat("a", 40),
		Checks: publish.Checks{Known: true, Passed: 2}, UpdatedAt: time.Now().UTC(),
	}
	save := func() {
		t.Helper()
		data, err := json.Marshal(receipt)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.root.WriteFile("publication-"+commit+".json", data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := map[string]string{"action": "read"}
	response := func(key string, code int) string {
		t.Helper()
		return string(fileResponse(t, a, fileEndpoint, key, read, code))
	}
	save()
	if strings.Contains(response(fileKey, 200), "receipt") {
		t.Fatal("unaccepted review showed a saved result")
	}
	fileRequest(t, a, fileEndpoint, fileKey, fileDecision(view), 200)
	a = reopenFile(t, a)
	hiddenFile(t, a)
	if strings.Contains(response("", 403), receipt.URL) {
		t.Fatal("observer received receipt")
	}
	got := response(fileKey, 200)
	if !strings.Contains(got, receipt.URL) || !strings.Contains(got, receipt.MergeCommit) || !strings.Contains(got, `"passed":2`) {
		t.Fatal("saved publication missing from verified private read")
	}
	receipt.Commit = strings.Repeat("9", 40)
	save()
	if got = response(fileKey, 200); strings.Contains(got, receipt.URL) || !strings.Contains(got, `"receiptInvalid":true`) {
		t.Fatal("mismatched receipt did not fail closed")
	}
}
