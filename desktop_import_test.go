package main

import (
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestDesktopImport(t *testing.T) {
	const route = "/api/desktop/import"
	repo, data := repository(t), t.TempDir()
	a := fileApp(t, repo, data)
	for _, name := range []string{"Client", "Design"} {
		workspaceRequest(t, a, "/projects", `{"name":"`+name+`"}`, 200)
	}
	request := map[string]any{"projectID": "P-2", "projectName": "Design", "approved": true, "title": "Write a test", "description": "\nPlease test. 👋\n"}
	fileResponse(t, a, route, "", request, 403)
	fileResponse(t, a, route, strings.Repeat("0", 64), request, 403)
	for k, bad := range map[string]any{"projectID": "P-1", "projectName": "Client", "approved": false, "title": "   ", "sourceID": "WNG-1", "assigneeID": "me", "status": "review"} {
		v, ok := request[k]
		request[k] = bad
		status := 400
		if k == "projectID" || k == "projectName" {
			status = 409
		}
		fileResponse(t, a, route, fileKey, request, status)
		if ok {
			request[k] = v
		} else {
			delete(request, k)
		}
	}
	const body = `{"projectID":"P-2","projectName":"Design","approved":true,"title":"Write a test","description":"\nPlease test. 👋\n"}`
	send := func(id string) int {
		req := httptest.NewRequest("POST", "http://"+host+route, strings.NewReader(body))
		req.Header.Set("X-Workspace-ID", id)
		req.Header.Set("X-Workngn-Handoff", fileKey)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		a.handler(host).ServeHTTP(w, req)
		return w.Code
	}
	if send("stale") != 409 {
		t.Fatal("stale workspace")
	}
	results := make(chan int, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { results <- send(a.workspaceID) })
	}
	wg.Wait()
	if x, y := <-results, <-results; !(x == 200 && y == 409 || y == 200 && x == 409) {
		t.Fatalf("duplicate results %d, %d", x, y)
	}
	expect := workItem{ID: "WNG-1", ProjectID: "P-2", Title: "Write a test", Description: "\nPlease test. 👋\n", Priority: "normal", Status: "backlog"}
	if len(a.workspace.data.Items) != 1 || a.workspace.data.Items[0] != expect || len(a.tickets) != 0 {
		t.Fatal("unexpected ticket or Git work")
	}
	a.close()
	a = fileApp(t, repo, data)
	if send(a.workspaceID) != 409 || len(a.workspace.data.Items) != 1 || a.workspace.data.Items[0] != expect {
		t.Fatal("duplicate after restart")
	}
}
