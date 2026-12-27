package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func existingFixture(t *testing.T) *app {
	a := checklistFixture(t)
	workspaceRequest(t, a, "/projects", `{"name":"Private"}`, 200)
	workspaceRequest(t, a, "/items", `{"projectID":"P-2","title":"Separate"}`, 200)
	workspaceRequest(t, a, "/items", `{"projectID":"P-1","title":"Review","status":"done","priority":"high","messageID":"M-4"}`, 200)
	workspaceRequest(t, a, "/items", `{"projectID":"P-1","title":"Goal","messageID":"M-1"}`, 200)
	return a
}

func existingBody(t *testing.T, a *app, parent string, ids ...string) string {
	t.Helper()
	state := workspaceRequest(t, a, "", "", 200)
	revisions, _ := state["standaloneRevisions"].(map[string]any)
	rows := []any{}
	for _, id := range ids {
		rows = append(rows, map[string]any{"id": id, "revision": revisions[id]})
	}
	raw, err := json.Marshal(map[string]any{"approved": true, "existing": map[string]any{"revision": revisions[parent], "tickets": rows}})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

const existingPath = "/items/WNG-4/plan"

func TestPlanExistingRestore(t *testing.T) {
	a := existingFixture(t)
	before := a.workspace.data
	body := existingBody(t, a, "WNG-4", "WNG-1", "WNG-3")
	workspaceRequest(t, a, existingPath, body, 200)
	workspaceRequest(t, a, existingPath, body, 409)
	root := a.root.Name()
	a.close()
	raw, err := os.ReadFile(filepath.Join(root, "personal.json"))
	if err != nil || backupStatus(bytes.NewReader(raw), io.Discard) != 0 {
		t.Fatal("invalid backup", err)
	}
	for _, pair := range [][2]string{
		{`"itemID":"WNG-3"`, `"itemID":"WNG-2"`},
		{`"itemID":"WNG-3"`, `"itemID":"WNG-1"`},
		{`"existing":true`, `"existing":false`},
		{`"messageID":"M-4"`, `"messageID":"M-2"`},
	} {
		if backupStatus(bytes.NewReader(bytes.Replace(raw, []byte(pair[0]), []byte(pair[1]), 1)), io.Discard) == 0 {
			t.Fatal("invalid links restored", pair)
		}
	}
	b, err := openApp("", root)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	saved := b.workspace.data
	if len(saved.Plans) != 1 || len(saved.Plans[0].Tasks) != 2 || saved.Plans[0].Tasks[0].ItemID != "WNG-1" || saved.Plans[0].Tasks[1].ItemID != "WNG-3" {
		t.Fatal("wrong plan")
	}
	saved.Plans = before.Plans
	if !reflect.DeepEqual(saved, before) {
		t.Fatal("changed unrelated workspace data")
	}
	workspaceRequest(t, b, "/items", `{"projectID":"P-1","messageID":"M-2","title":"Duplicate"}`, 400)
	result := checklistForPlan(t, b, "WNG-1")
	workspaceRequest(t, b, "/items/WNG-1/checklist", `{"action":"share","approved":true,"resultID":"`+result+`"}`, 200)
	if msg := b.workspace.data.Messages[4]; msg.ParentID != "M-1" || !strings.Contains(msg.Body, "WNG-1") {
		t.Fatal("lost child source")
	}
}

func TestPlanExistingStale(t *testing.T) {
	a := existingFixture(t)
	body := existingBody(t, a, "WNG-4", "WNG-1", "WNG-3")
	workspaceRequest(t, a, existingPath, strings.Replace(body, `"approved":true`, `"approved":false`, 1), 400)
	workspaceRequest(t, a, existingPath, existingBody(t, a, "WNG-4"), 400)
	workspaceRequest(t, a, existingPath, existingBody(t, a, "WNG-4", "WNG-1", "WNG-1"), 400)
	workspaceRequest(t, a, existingPath, existingBody(t, a, "WNG-4", "WNG-4"), 400)
	workspaceRequest(t, a, existingPath, existingBody(t, a, "WNG-4", "WNG-2"), 400)
	workspaceRequest(t, a, "/items/WNG-3/plan", existingBody(t, a, "WNG-3", "WNG-1"), 409)
	for _, update := range [][2]string{{"/agents/A-1", `{"name":"New"}`}, {"/items/WNG-1", `{"assigneeID":"me"}`}, {"/items/WNG-3", `{"status":"review"}`}, {"/items/WNG-4", `{"title":"Updated"}`}} {
		workspaceRequest(t, a, update[0], update[1], 200)
		workspaceRequest(t, a, existingPath, body, 409)
		body = existingBody(t, a, "WNG-4", "WNG-1", "WNG-3")
	}
	other := existingBody(t, a, "WNG-1", "WNG-3")
	codes := make(chan int, 2)
	go func() { codes <- post(a, "/api/workspace"+existingPath, body).Code }()
	go func() { codes <- post(a, "/api/workspace"+planPath, other).Code }()
	got := []int{<-codes, <-codes}
	slices.Sort(got)
	if !slices.Equal(got, []int{200, 409}) || len(a.workspace.data.Plans) != 1 || len(a.workspace.data.Items) != 4 {
		t.Fatal("overlapping claims", got)
	}
}

func TestPlanExistingCompletedMembership(t *testing.T) {
	a := existingFixture(t)
	agent := workspaceRequest(t, a, "", "", 200)["agentRevisions"]
	create, err := json.Marshal(map[string]any{"approved": true, "checklistID": "", "expectedItem": a.workspace.data.Items[0], "expectedAgents": agent, "tasks": []any{map[string]any{"title": "Review", "assigneeID": "A-1", "dependsOn": []int{}}}})
	if err != nil {
		t.Fatal(err)
	}
	stale := existingBody(t, a, "WNG-4", "WNG-1")
	workspaceRequest(t, a, planPath, string(create), 200)
	workspaceRequest(t, a, "/items/WNG-5", `{"status":"done"}`, 200)
	workspaceRequest(t, a, "/items/WNG-1", `{"status":"done"}`, 200)
	state := workspaceRequest(t, a, "", "", 200)
	refs := state["standaloneRevisions"].(map[string]any)
	if refs["WNG-1"] != nil || refs["WNG-5"] != nil || refs["WNG-3"] == nil {
		t.Fatal("completed plan membership lost")
	}
	workspaceRequest(t, a, existingPath, stale, 409)
	workspaceRequest(t, a, existingPath, existingBody(t, a, "WNG-4", "WNG-5"), 409)
	workspaceRequest(t, a, existingPath, existingBody(t, a, "WNG-4", "WNG-3"), 200)
	if len(a.workspace.data.Plans) != 2 {
		t.Fatal("existing plan changed")
	}
}
