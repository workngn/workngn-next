package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestGoalTaskApproval(t *testing.T) {
	f := taskFixture(t)
	state := workspaceRequest(t, f.app, "", "", 200)
	body, _ := json.Marshal(map[string]any{"approved": true, "expectedItem": state["items"].([]any)[0], "expectedAgents": state["agentRevisions"], "checklistID": "", "tasks": []any{
		map[string]any{"title": "Outline", "assigneeID": "A-1", "dependsOn": []int{}},
		map[string]any{"title": "Write", "assigneeID": "A-1", "dependsOn": []int{0}},
	}})
	state = workspaceRequest(t, f.app, planPath, string(body), 200)
	const path = "workspace/items/WNG-3/codex"
	preview := func(want int) response {
		payload, _ := json.Marshal(map[string]any{"action": "preview", "goalRevision": state["planRevisions"].(map[string]any)["WNG-1"]})
		return f.call(t, f.owner, path, string(payload), want)
	}
	preview(400)
	state = workspaceRequest(t, f.app, "/items/WNG-2", `{"status":"done"}`, 200)
	held := preview(200)
	workspaceRequest(t, f.app, "/items/WNG-2", `{"status":"backlog"}`, 200)
	f.call(t, f.owner, path, approveTask(held), 409)
	preview(400)
	if _, err := os.Stat(filepath.Join(f.app.codex.cli.Home, "called")); !os.IsNotExist(err) || len(f.app.workspace.data.TaskResults) != 0 {
		t.Fatal("dispatched blocked task")
	}
	state = workspaceRequest(t, f.app, "/items/WNG-2", `{"status":"done"}`, 200)
	state = workspaceRequest(t, f.app, "/items/WNG-1", `{"status":"done"}`, 200)
	preview(400)
	state = workspaceRequest(t, f.app, "/items/WNG-1", `{"status":"backlog"}`, 200)
	fresh := preview(200)
	f.call(t, f.owner, path, approveTask(fresh), 200)
	f.call(t, f.owner, path, approveTask(fresh), 409)
}
