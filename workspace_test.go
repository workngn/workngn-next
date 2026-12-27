package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func workspaceRequest(t *testing.T, a *app, path, body string, want int) map[string]any {
	t.Helper()
	method := "POST"
	if body == "" {
		method = "GET"
	}
	req := httptest.NewRequest(method, "http://"+host+"/api/workspace"+path, strings.NewReader(body))
	req.Header.Set("Origin", "http://"+host)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Workspace-ID", a.workspaceID)
	w := httptest.NewRecorder()
	a.handler(host).ServeHTTP(w, req)
	if w.Code != want {
		t.Fatalf("%s got %d, want %d", path, w.Code, want)
	}
	var state map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if method == "POST" && want == 200 && strings.Count(path, "/") == 1 && w.Header().Get("X-Created-ID") == "" {
		t.Fatal("missing new ID")
	}
	return state
}

func TestPersonalWorkspace(t *testing.T) {
	data := t.TempDir()
	t.Setenv("PATH", t.TempDir())
	a, err := openApp("", data)
	if err != nil {
		t.Fatal(err)
	}
	call := func(path, body string) map[string]any { return workspaceRequest(t, a, path, body, 200) }
	initial := call("", "")
	if initial["reviewAvailable"] != false || initial["user"].(map[string]any)["id"] != "me" || len(initial["projects"].([]any)) != 0 {
		t.Fatal("wrong starting workspace")
	}
	call("/projects", `{"name":"Reading circle"}`)
	call("/channels", `{"projectID":"P-1","name":"planning"}`)
	call("/messages", `{"channelID":"C-2","body":"Choose a venue"}`)
	call("/messages", `{"channelID":"C-2","body":"Check capacity","parentID":"M-1"}`)
	call("/agents", `{"name":"Planner","role":"Research","provider":"claude","instructions":"Draft a list"}`)
	call("/items", `{"projectID":"P-1","messageID":"M-1","priority":"high","assigneeID":"me"}`)
	call("/items/WNG-1", `{"assigneeID":"A-1","status":"in_progress","expectedAssigneeID":"me","expectedStatus":"backlog"}`)
	workspaceRequest(t, a, "/items/WNG-1", `{"assigneeID":"me","expectedAssigneeID":""}`, 409)
	workspaceRequest(t, a, "/items/WNG-1", `{"assigneeID":"me","expectedStatus":"backlog"}`, 409)
	call("/agents/A-1", `{"role":"Event research"}`)
	for _, bad := range [][2]string{
		{"/messages", `{"channelID":"C-1","body":"wrong channel","parentID":"M-1"}`},
		{"/messages", `{"channelID":"C-2","body":"nested","parentID":"M-2"}`},
		{"/messages", `{"channelID":"C-2","body":"wrong author","authorID":"other"}`},
		{"/agents", `{"name":"You","role":"Role","provider":"demo"}`},
		{"/items/WNG-1", `{"assigneeID":"unknown"}`},
		{"/items/WNG-1", `{"status":"running"}`},
		{"/items/WNG-1", `{"priority":"unknown"}`},
		{"/items", `{"projectID":"P-1","messageID":"M-1"}`},
	} {
		workspaceRequest(t, a, bad[0], bad[1], 400)
	}
	old := a.workspaceID
	a.close()
	a, err = openApp("", data)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	state := call("", "")
	item := state["items"].([]any)[0].(map[string]any)
	msg := state["messages"].([]any)[1].(map[string]any)
	if a.workspaceID == old || msg["authorID"] != "me" || msg["parentID"] != "M-1" || item["messageID"] != "M-1" || item["title"] != "Choose a venue" || item["priority"] != "high" || item["assigneeID"] != "A-1" || item["status"] != "in_progress" {
		t.Fatal("lost linked work after restart")
	}
	if _, err := os.Stat(filepath.Join(data, "state.json")); !os.IsNotExist(err) {
		t.Fatal("personal workspace created checkout history")
	}
}

func TestWorkspaceIsolation(t *testing.T) {
	data := t.TempDir()
	a, err := openApp("", data)
	if err != nil {
		t.Fatal(err)
	}
	workspaceRequest(t, a, "/projects", `{"name":"Personal plans"}`, 200)
	oldID := a.workspaceID
	a.close()
	personal := filepath.Join(data, "personal.json")
	info, err := os.Stat(personal)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("workspace not private")
	}
	repo := repository(t)
	project, err := openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	state := workspaceRequest(t, project, "", "", 200)
	if state["reviewAvailable"] != true || len(state["projects"].([]any)) != 0 {
		t.Fatal("checkout displayed personal data")
	}
	workspaceRequest(t, project, "/projects", `{"name":"Release plan"}`, 200)
	if post(project, "/api/tickets", createBody).Code != 200 {
		t.Fatal("could not create a checkout ticket")
	}
	raw, err := os.ReadFile(filepath.Join(data, "workspace.json"))
	if err != nil || strings.Contains(string(raw), "Personal plans") || strings.Contains(string(raw), "Draft a task") {
		t.Fatal("mixed checkout and workspace data")
	}
	project.close()
	b, err := openApp("", data)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	if state := workspaceRequest(t, b, "", "", 200); state["projects"].([]any)[0].(map[string]any)["name"] != "Personal plans" {
		t.Fatal("project overwrote personal data")
	}
	stateReq := httptest.NewRequest("GET", "http://"+host+"/api/state", nil)
	w := httptest.NewRecorder()
	b.handler(host).ServeHTTP(w, stateReq)
	if w.Code != 404 || strings.Contains(w.Body.String(), "Draft a task") {
		t.Fatal("personal mode exposed checkout API")
	}
	for _, tc := range []struct {
		authority, origin, session string
		want                       int
	}{
		{host, "http://" + host, oldID, 409},
		{host, "https://external.invalid", b.workspaceID, 403},
		{"external.invalid", "http://" + host, b.workspaceID, 403},
	} {
		req := httptest.NewRequest("POST", "http://"+tc.authority+"/api/workspace/projects", strings.NewReader(`{"name":"unexpected"}`))
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("X-Workspace-ID", tc.session)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		b.handler(host).ServeHTTP(res, req)
		if res.Code != tc.want {
			t.Fatal("accepted stale or cross-origin workspace request", res.Code)
		}
	}
}

func TestWorkspaceRecovery(t *testing.T) {
	data := t.TempDir()
	a, err := openApp("", data)
	if err != nil {
		t.Fatal(err)
	}
	workspaceRequest(t, a, "/projects", `{"name":"A"}`, 200)
	workspaceRequest(t, a, "/projects", `{"name":"B"}`, 200)
	workspaceRequest(t, a, "/messages", `{"body":"Choose a date","channelID":"C-1"}`, 200)
	workspaceRequest(t, a, "/items", `{"projectID":"P-2","messageID":"M-1"}`, 400)
	file := filepath.Join(data, "personal.json")
	if err := os.Rename(file, file+".prior"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("broken backup"), 0600); err != nil {
		t.Fatal(err)
	}
	workspaceRequest(t, a, "/projects", `{"name":"Unexpected"}`, 409)
	a.close()
	if b, err := openApp("", data); err == nil {
		b.close()
		t.Fatal("accepted invalid data")
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "broken backup" {
		t.Fatal("overwrote external restore")
	}
}

func TestWorkspaceConcurrentWrites(t *testing.T) {
	a, err := openApp("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	workspaceRequest(t, a, "/projects", `{"name":"A"}`, 200)
	results := make(chan int, 12)
	for range 12 {
		go func() { results <- post(a, "/api/workspace/messages", `{"channelID":"C-1","body":"Note"}`).Code }()
	}
	for range 12 {
		if <-results != 200 {
			t.Fatal("lost concurrent message")
		}
	}
	state := workspaceRequest(t, a, "", "", 200)
	if len(state["messages"].([]any)) != 12 {
		t.Fatal("lost messages")
	}
}
