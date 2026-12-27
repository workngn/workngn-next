package main

import (
	"encoding/json"
	"testing"
)

func TestGoalAssignment(t *testing.T) {
	a := checklistFixture(t)
	workspaceRequest(t, a, "/items/WNG-1", `{"assigneeID":""}`, 200)
	encode := func(value any) string {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	workspaceRequest(t, a, planPath, encode(map[string]any{
		"approved": true, "expectedItem": a.workspace.data.Items[0], "checklistID": "", "expectedAgents": map[string]string{},
		"tasks": []any{
			map[string]any{"title": "Draft", "assigneeID": "", "dependsOn": []int{}},
			map[string]any{"title": "Proof", "assigneeID": "", "dependsOn": []int{}},
			map[string]any{"title": "Publish", "assigneeID": "", "dependsOn": []int{0}},
		},
	}), 200)
	body := func(second string) string {
		state := workspaceRequest(t, a, "", "", 200)
		return encode(map[string]any{
			"approved": true, "expectedAgents": state["agentRevisions"],
			"assignments": map[string]any{
				"revisions": state["planRevisions"],
				"tasks": []map[string]string{
					{"itemID": "WNG-2", "assigneeID": "A-1"},
					{"itemID": second, "assigneeID": "A-1"},
				},
			},
		})
	}
	for _, id := range []string{"WNG-2", "WNG-4", "WNG-1"} {
		workspaceRequest(t, a, planPath, body(id), 409)
	}
	stale := body("WNG-3")
	workspaceRequest(t, a, "/agents/A-1", `{"role":"New role"}`, 200)
	workspaceRequest(t, a, planPath, stale, 409)
	if a.workspace.data.Items[1].AssigneeID != "" {
		t.Fatal("partial save")
	}
	valid := body("WNG-3")
	workspaceRequest(t, a, planPath, valid, 200)
	workspaceRequest(t, a, planPath, valid, 409)
	w := a.workspace.data
	for _, item := range w.Items[1:3] {
		if item.AssigneeID != "A-1" || len(w.TicketActivity[item.ID]) != 2 {
			t.Fatal("missing assignment or history")
		}
	}
	if len(w.TaskResults) != 0 || w.Items[3].AssigneeID != "" {
		t.Fatal("unexpected work")
	}
}
