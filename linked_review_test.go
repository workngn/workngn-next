package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const reviewPath = "/items/WNG-1/review"

func createLinked(t *testing.T, a *app) string {
	t.Helper()
	workspaceRequest(t, a, "/projects", `{"name":"First project"}`, 200)
	workspaceRequest(t, a, "/messages", `{"channelID":"C-1","body":"Thread root"}`, 200)
	workspaceRequest(t, a, "/messages", `{"channelID":"C-1","body":"Original reply","parentID":"M-1"}`, 200)
	state := workspaceRequest(t, a, "/items", `{"messageID":"M-2","projectID":"P-1","title":"Fix wrapping","assigneeID":"me","description":"Handle narrow windows."}`, 200)
	body, err := json.Marshal(map[string]any{"action": "create", "expectedItem": state["items"].([]any)[0]})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestLinkedReview(t *testing.T) {
	a := fileFixture(t)
	create := createLinked(t, a)
	revision := workspaceRequest(t, a, "?changes", "", 200)["revision"]
	done := make(chan bool, 2)
	for range 2 {
		go func() {
			resp := post(a, "/api/workspace"+reviewPath, create)
			done <- resp.Code == 200 && resp.Header().Get("X-Created-ID") == "WNG-2"
		}()
	}
	for range 2 {
		if !<-done {
			t.Fatal("concurrent creation failed")
		}
	}
	{
		state := workspaceRequest(t, a, reviewPath, create, 200)
		reviews := state["reviews"].([]any)
		if len(reviews) != 1 || reviews[0].(map[string]any)["ticketID"] != "WNG-2" {
			t.Fatal("duplicate or wrong ticket")
		}
	}
	if revision == workspaceRequest(t, a, "?changes", "", 200)["revision"] || len(a.tickets) != 2 || a.tickets[1].Status != "backlog" || a.tickets[1].Title != "Fix wrapping" || a.tickets[1].Description != "Handle narrow windows." {
		t.Fatal("wrong review snapshot")
	}
}

const linkedSummary = "Project ticket WNG-1 · Git review WNG-2 accepted locally. No merge or push."
const shareReviewBody = `{"action":"share","ticketID":"WNG-2","approved":true,"summary":"` + linkedSummary + `"}`

func checkShared(t *testing.T, a *app) {
	t.Helper()
	data := a.workspace.data
	if len(data.Messages) != 3 || len(data.ReviewShares) != 1 || data.Messages[2].ParentID != "M-1" || data.Messages[2].Body != linkedSummary || data.Items[0].Status != "in_progress" || data.Items[0].AssigneeID != "" {
		t.Fatal("duplicate reply, wrong thread or changed project assignment")
	}
	state := workspaceRequest(t, a, "", "", 200)
	link := state["reviews"].([]any)[0].(map[string]any)
	if link["replyID"] != "M-3" || link["summary"] != nil || state["reviewShares"] != nil {
		t.Fatal("wrong shared review")
	}
}

func TestLinkedOfflineShare(t *testing.T) {
	a := fileFixture(t)
	create := createLinked(t, a)
	workspaceRequest(t, a, reviewPath, strings.Replace(create, "Fix wrapping", "Stale", 1), 409)
	workspaceRequest(t, a, reviewPath, create, 200)
	workspaceRequest(t, a, reviewPath, shareReviewBody, 409)
	a = reopenFile(t, a)
	before := workspaceRequest(t, a, "?changes", "", 200)["revision"]
	const path = "/api/tickets/WNG-2/"
	if post(a, path+"run", "{}").Code != 200 {
		t.Fatal("run")
	}
	if before == workspaceRequest(t, a, "?changes", "", 200)["revision"] {
		t.Fatal("no Git change notification")
	}
	workspaceRequest(t, a, reviewPath, shareReviewBody, 409)
	if post(a, path+"accept", fmt.Sprintf(`{"commit":%q}`, a.tickets[1].Commit)).Code != 200 {
		t.Fatal("accept")
	}
	if len(a.workspace.data.Messages) != 2 || a.workspace.data.Items[0].AssigneeID != "me" || a.workspace.data.Items[0].Status != "backlog" {
		t.Fatal("automatically changed item")
	}
	a = reopenFile(t, a)
	workspaceRequest(t, a, "/items/WNG-1", `{"status":"in_progress","assigneeID":"","priority":"high"}`, 200)
	for _, bad := range []string{strings.Replace(shareReviewBody, "true", "false", 1), strings.Replace(shareReviewBody, "accepted", "merged", 1), strings.Replace(shareReviewBody, "WNG-2", "WNG-1", 1)} {
		workspaceRequest(t, a, reviewPath, bad, 409)
	}
	stale := workspaceRequest(t, a, "/items/WNG-1", `{"description":"Changed"}`, 200)["reviews"].([]any)[0].(map[string]any)
	if stale["stale"] != true || stale["summary"] != nil {
		t.Fatal("stale confirmation")
	}
	workspaceRequest(t, a, reviewPath, shareReviewBody, 409)
	workspaceRequest(t, a, "/items/WNG-1", `{"description":"Handle narrow windows."}`, 200)
	done := make(chan int, 2)
	for range 2 {
		go func() { done <- post(a, "/api/workspace"+reviewPath, shareReviewBody).Code }()
	}
	for range 2 {
		if code := <-done; code != 200 {
			t.Fatal("concurrent share", code)
		}
	}
	checkShared(t, a)
	a = reopenFile(t, a)
	workspaceRequest(t, a, reviewPath, shareReviewBody, 200)
	checkShared(t, a)
}

func TestLinkedFileShare(t *testing.T) {
	a := fileFixture(t)
	workspaceRequest(t, a, reviewPath, createLinked(t, a), 200)
	workspaceRequest(t, a, "/items/WNG-1", `{"status":"in_progress","assigneeID":""}`, 200)
	const path = "/api/tickets/WNG-2/handoff"
	send := func(in any, want int) map[string]any {
		t.Helper()
		var v map[string]any
		if err := json.Unmarshal(fileResponse(t, a, path, fileKey, in, want), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	p := send(map[string]any{"action": "preview", "path": "layout.css"}, 200)
	prepared := send(map[string]any{"action": "prepare", "approval": p["approval"], "approved": true}, 200)
	file := filepath.Join(prepared["dir"].(string), "files", "layout.css")
	writeEdit(t, file, "body { color: cyan; }\n")
	reviewed := send(map[string]any{"action": "review"}, 200)
	approval := map[string]any{"action": "accept", "approved": true, "commit": reviewed["commit"], "patchDigest": reviewed["patchDigest"]}
	v := send(approval, 200)
	review := v["review"].(map[string]any)
	if review["summary"] != linkedSummary || review["threadID"] != "M-1" || review["messageID"] != "M-2" || review["channelID"] != "C-1" {
		t.Fatal("wrong target")
	}
	a = reopenFile(t, a)
	state, _ := json.Marshal(a.snapshot(t.Context(), project{}, false))
	ws, _ := json.Marshal(workspaceRequest(t, a, "", "", 200))
	for _, hidden := range []string{reviewed["commit"].(string), "layout.css", "cyan", "reviewOrigin", file} {
		if strings.Contains(string(state), hidden) || strings.Contains(string(ws), hidden) {
			t.Fatal("private detail disclosed")
		}
	}
	if !strings.Contains(string(state), linkedSummary) {
		t.Fatal("missing redacted link")
	}
	workspaceRequest(t, a, reviewPath, shareReviewBody, 403)
	approval["action"] = "share"
	approval["summary"] = linkedSummary
	fileResponse(t, a, path, "", approval, 403)
	approval["patchDigest"] = "wrong"
	send(approval, 409)
	approval["patchDigest"] = reviewed["patchDigest"]
	writeEdit(t, file, "changed")
	send(approval, 409)
	writeEdit(t, file, "body { color: cyan; }\n")
	if send(approval, 200)["review"].(map[string]any)["replyID"] != "M-3" {
		t.Fatal("missing private receipt")
	}
	send(approval, 200)
	checkShared(t, reopenFile(t, a))
}

func TestLinkedRestore(t *testing.T) {
	a := fileFixture(t)
	body := createLinked(t, a)
	workspaceRequest(t, a, reviewPath, body, 200)
	dir := a.root.Name()
	a.close()
	path := filepath.Join(dir, "workspace.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeEdit(t, path, strings.Replace(string(data), "Original reply", "Other conversation", 1))
	if restored, err := openApp(a.repo, dir); err == nil {
		restored.close()
		t.Fatal("linked unrelated checkout workspace")
	}
}

func TestLinkedReviewBoundaries(t *testing.T) {
	p, err := openApp("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	if post(p, "/api/workspace"+reviewPath, createLinked(t, p)).Code == 200 {
		t.Fatal("personal review route active")
	}
	a := fileFixture(t)
	create := createLinked(t, a)
	workspaceRequest(t, a, "/items/WNG-1", `{"status":"done"}`, 200)
	workspaceRequest(t, a, reviewPath, strings.Replace(create, "backlog", "done", 1), 409)
	workspaceRequest(t, a, "/items/WNG-1", `{"status":"backlog"}`, 200)
	// Simulate a restored project snapshot while the Git history is open.
	original := filepath.Join(a.root.Name(), "workspace.json")
	data, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	replacement := original + ".restored"
	writeEdit(t, replacement, string(data))
	if err = os.Rename(replacement, original); err != nil {
		t.Fatal(err)
	}
	workspaceRequest(t, a, reviewPath, create, 409)
	if len(a.tickets) != 1 {
		t.Fatal("wrote link after workspace replacement")
	}
}

func TestCheckoutGuide(t *testing.T) {
	a := fileFixture(t)
	check := func(want string) {
		t.Helper()
		snapshot := workspaceRequest(t, a, "?checkout", "", 200)
		if snapshot["checkout"] != want {
			t.Fatalf("expected %s checkout", want)
		}
		info := snapshot["codex"].(map[string]any)
		if len(info) != 2 || info["enabled"] != false || info["desktop"] != true {
			t.Fatal("disclosed Git owner state")
		}
	}
	check("offline")
	a.codex.status = readiness{Enabled: true, Ready: true, Unlocked: true}
	check("enabled")
	a.tickets[0].Status = "running"
	check("busy")
	a.tickets[0].Status = "backlog"
	// Temporarily make HEAD unreadable in the disposable test checkout.
	head := filepath.Join(a.repo, ".git", "HEAD")
	if err := os.Rename(head, head+".old"); err != nil {
		t.Fatal(err)
	}
	workspaceRequest(t, a, "?checkout", "", 503)
	workspaceRequest(t, a, "", "", 200)
	if err := os.Rename(head+".old", head); err != nil {
		t.Fatal(err)
	}
	check("enabled")
}
