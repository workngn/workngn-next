package main

import "testing"

func TestWorkspaceChangesAcrossWindows(t *testing.T) {
	a, err := openApp("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	revision := func() float64 {
		t.Helper()
		state := workspaceRequest(t, a, "?changes", "", 200)
		n, ok := state["revision"].(float64)
		if !ok || len(state) != 2 || state["workspaceID"] != a.workspaceID {
			t.Fatal("the probe must return only workspace and revision")
		}
		return n
	}
	write := func(path, body string) {
		t.Helper()
		before := revision()
		workspaceRequest(t, a, path, body, 200)
		if revision() <= before {
			t.Fatal("change missing from probe")
		}
	}
	write("/projects", `{"name":"Community"}`)
	write("/messages", `{"channelID":"C-1","body":"Prepare a schedule"}`)
	write("/items", `{"projectID":"P-1","messageID":"M-1"}`)
	write("/agents", `{"name":"Alex","role":"Planning","provider":"demo"}`)
	write("/items/WNG-1", `{"title":"Revised","description":"New","priority":"high","assigneeID":"A-1"}`)
	write("/agents/A-1", `{"name":"Rae","role":"Editing","provider":"codex","instructions":"Be clear."}`)
	current := revision()
	for _, field := range []string{"expectedTitle", "expectedDescription", "expectedPriority", "expectedAssigneeID", "expectedStatus"} {
		workspaceRequest(t, a, "/items/WNG-1", `{"title":"Overwrite","`+field+`":"stale"}`, 409)
	}
	for _, field := range []string{"expectedName", "expectedRole", "expectedProvider", "expectedInstructions"} {
		workspaceRequest(t, a, "/agents/A-1", `{"role":"Overwrite","`+field+`":"stale"}`, 409)
	}
	if revision() != current {
		t.Fatal("rejected changes should not trigger a refresh")
	}
	write("/items/WNG-1", `{"title":"Final","expectedTitle":"Revised","expectedPriority":"high"}`)
	write("/agents/A-1", `{"role":"Writing","expectedRole":"Editing","expectedName":"Rae"}`)
}
