package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const planPath = "/items/WNG-1/plan"

func planBody(t *testing.T, a *app, checklistID string) string {
	t.Helper()
	state := workspaceRequest(t, a, "", "", 200)
	body, err := json.Marshal(map[string]any{
		"approved": true, "expectedItem": state["items"].([]any)[0], "checklistID": checklistID, "expectedAgents": state["agentRevisions"],
		"tasks": []any{
			map[string]any{"title": "Confirm room", "assigneeID": "me", "dependsOn": []int{1}},
			map[string]any{"title": "Find venue", "assigneeID": "A-1", "dependsOn": []int{}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestPlanExplicitSave(t *testing.T) {
	a := checklistFixture(t)
	body := planBody(t, a, "")
	workspaceRequest(t, a, planPath, body, 200)
	workspaceRequest(t, a, planPath, body, 409)
	if len(a.workspace.data.Items) != 3 {
		t.Fatal("not all tasks created exactly once")
	}
}

func checklistForPlan(t *testing.T, a *app, id string) string {
	t.Helper()
	route := "/items/" + id + "/checklist"
	preview := workspaceRequest(t, a, route, `{"action":"preview","messageIDs":["M-1","M-2"],"previousID":"`+a.workspace.data.latestChecklist(id).ID+`"}`, 200)
	workspaceRequest(t, a, route, `{"action":"approve","approved":true,"approval":"`+preview["approval"].(string)+`"}`, 200)
	result := a.workspace.data.latestChecklist(id).ID
	workspaceRequest(t, a, route, `{"action":"accept","approved":true,"resultID":"`+result+`"}`, 200)
	return result
}

func TestPlanFromChecklist(t *testing.T) {
	a := checklistFixture(t)
	workspaceRequest(t, a, "/items/WNG-1", `{"priority":"high"}`, 200)
	source := checklistForPlan(t, a, "WNG-1")
	before := a.workspace.data
	revision := a.workspace.revision
	state := workspaceRequest(t, a, planPath, planBody(t, a, source), 200)
	saved := a.workspace.data
	if len(state["plans"].([]any)) != 1 || len(saved.Items) != 3 || len(saved.Messages) != 4 || len(saved.TaskResults) != 0 || len(saved.Checklists) != 1 || len(saved.Handoffs) != 0 || revision+1 != a.workspace.revision || saved.Items[0] != before.Items[0] || len(before.TicketActivity) != 1 {
		t.Fatal("non-atomic or unexpected side effect")
	}
	plan := saved.Plans[0]
	if plan.ParentID != "WNG-1" || plan.ChecklistID != source || !slices.Equal(plan.Tasks[0].DependsOn, []string{"WNG-3"}) || plan.Tasks[1].DependsOn == nil {
		t.Fatal("wrong dependencies")
	}
	for i, row := range plan.Tasks {
		child := saved.Items[i+1]
		events := saved.TicketActivity[child.ID]
		if row.ItemID != child.ID || child.MessageID != "M-2" || child.ProjectID != "P-1" || child.Status != "backlog" || child.Priority != "high" || child.Description != "" || len(events) != 1 || !events[0].Created {
			t.Fatal("invalid child or history")
		}
	}
	workspaceRequest(t, a, "/items", `{"projectID":"P-1","messageID":"M-2","title":"Duplicate"}`, 400)
	childResult := checklistForPlan(t, a, "WNG-2")
	workspaceRequest(t, a, "/items/WNG-2/checklist", `{"action":"share","approved":true,"resultID":"`+childResult+`"}`, 200)
	if msg := a.workspace.data.Messages[4]; msg.ParentID != "M-1" || !strings.Contains(msg.Body, "WNG-2") {
		t.Fatal("wrong child thread")
	}
	workspaceRequest(t, a, "/items/WNG-3", `{"status":"done"}`, 200)
	workspaceRequest(t, a, "/items/WNG-1", `{"title":"New goal"}`, 200)
	workspaceRequest(t, a, "/agents/A-1", `{"instructions":"Updated instructions"}`, 200)
	raw, err := a.root.ReadFile("personal.json")
	if err != nil || backupStatus(bytes.NewReader(raw), io.Discard) != 0 || bytes.Contains(raw, []byte("agentRevisions")) {
		t.Fatal("invalid backup", err)
	}
	for _, pair := range [][2]string{
		{`"dependsOn":[]`, `"dependsOn":["WNG-2"]`},
		{`"dependsOn":["WNG-3"]`, `"dependsOn":["WNG-1"]`},
		{`"itemID":"WNG-3"`, `"itemID":"WNG-2"`},
		{`"parentID":"WNG-1"`, `"parentID":"WNG-2"`},
		{`"checklistID":"` + source + `"`, `"checklistID":"` + childResult + `"`},
	} {
		altered := bytes.Replace(raw, []byte(pair[0]), []byte(pair[1]), 1)
		if backupStatus(bytes.NewReader(altered), io.Discard) == 0 {
			t.Fatal("invalid saved plan was accepted", pair[0])
		}
	}
	folder := a.root.Name()
	a.close()
	copyDir := t.TempDir()
	if err = os.WriteFile(filepath.Join(copyDir, "personal.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{folder, copyDir} {
		b, err := openApp("", path)
		if err != nil {
			t.Fatal(err)
		}
		data := b.workspace.data
		b.close()
		if len(data.Plans) != 1 || len(data.TicketActivity["WNG-3"]) != 2 || data.Items[2].Status != "done" || data.Items[0].Status != "backlog" || data.Plans[0].Tasks[0].DependsOn[0] != "WNG-3" {
			t.Fatal("restored plan lost history")
		}
	}
}

func TestPlanInvalidOrStale(t *testing.T) {
	a := checklistFixture(t)
	initial := planBody(t, a, "")
	before := a.workspace.revision
	for _, pair := range [][2]string{
		{`"approved":true`, `"approved":false`},
		{`"dependsOn":[]`, `"dependsOn":[0]`},
		{`"dependsOn":[1]`, `"dependsOn":[0]`},
		{`"dependsOn":[1]`, `"dependsOn":[2]`},
		{`"dependsOn":[1]`, `"dependsOn":[1,1]`},
		{`"dependsOn":[1]`, `"dependsOn":[null]`},
		{"Find venue", "CONFIRM ROOM"},
		{"Find venue", "Is there a ramp?"},
		{"Find venue", strings.Repeat("x", 201)},
	} {
		workspaceRequest(t, a, planPath, strings.Replace(initial, pair[0], pair[1], 1), 400)
	}
	if a.workspace.revision != before || len(a.workspace.data.Items) != 1 || len(a.workspace.data.Plans) != 0 {
		t.Fatal("invalid plan saved partially")
	}
	workspaceRequest(t, a, "/agents/A-1", `{"instructions":"Changed profile"}`, 200)
	workspaceRequest(t, a, planPath, initial, 409)
	first := checklistForPlan(t, a, "WNG-1")
	prior := planBody(t, a, first)
	latest := checklistForPlan(t, a, "WNG-1")
	workspaceRequest(t, a, planPath, prior, 409)
	workspaceRequest(t, a, "/agents/A-1", `{"provider":"claude"}`, 200)
	workspaceRequest(t, a, planPath, planBody(t, a, latest), 409)
	fresh := planBody(t, a, "")
	workspaceRequest(t, a, "/items/WNG-1", `{"description":"Updated parent"}`, 200)
	workspaceRequest(t, a, planPath, fresh, 409)
	workspaceRequest(t, a, "/items/WNG-1", `{"status":"done"}`, 200)
	workspaceRequest(t, a, planPath, planBody(t, a, ""), 409)
	if len(a.workspace.data.Items) != 1 {
		t.Fatal("accepted stale parent, checklist or agent")
	}
}

func TestPlanConcurrentWindows(t *testing.T) {
	a := checklistFixture(t)
	body := planBody(t, a, "")
	codes := make(chan int, 2)
	for range 2 {
		go func() { codes <- post(a, "/api/workspace"+planPath, body).Code }()
	}
	got := []int{<-codes, <-codes}
	slices.Sort(got)
	if !slices.Equal(got, []int{200, 409}) || len(a.workspace.data.Items) != 3 || len(a.workspace.data.Plans) != 1 {
		t.Fatal("duplicate submission", got)
	}
}

func TestPlanFailedSave(t *testing.T) {
	a := checklistFixture(t)
	file := filepath.Join(a.root.Name(), "personal.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file+".copy", raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(file+".copy", file); err != nil {
		t.Fatal(err)
	}
	before := a.workspace.revision
	workspaceRequest(t, a, planPath, planBody(t, a, ""), 409)
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(raw, after) || a.workspace.revision != before || len(a.workspace.data.Items) != 1 || len(a.workspace.data.TicketActivity) != 1 || len(a.workspace.data.Plans) != 0 {
		t.Fatal("failed save changed the workspace")
	}
}

func TestPlanCheckout(t *testing.T) {
	a := fileFixture(t)
	createLinked(t, a)
	workspaceRequest(t, a, "/agents", `{"name":"Reviewer","role":"Check","provider":"claude","instructions":""}`, 200)
	body := strings.NewReplacer("Confirm room", "Verify menu", "Find venue", "Adjust stylesheet").Replace(planBody(t, a, ""))
	workspaceRequest(t, a, planPath, body, 200)
	if len(a.tickets) != 1 {
		t.Fatal("created a Git ticket automatically")
	}
	request, err := json.Marshal(map[string]any{"action": "create", "expectedItem": a.workspace.data.Items[2]})
	if err != nil {
		t.Fatal(err)
	}
	workspaceRequest(t, a, "/items/WNG-3/review", string(request), 200)
	repo, data := a.repo, a.root.Name()
	a.close()
	b, err := openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	if len(b.workspace.data.Plans) != 1 || len(b.tickets) != 2 || b.tickets[1].Status != "backlog" || b.tickets[1].Origin.ItemID != "WNG-3" {
		t.Fatal("lost independent child review")
	}
}

func TestBlankPlanWithoutSource(t *testing.T) {
	a, err := openApp("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	workspaceRequest(t, a, "/projects", `{"name":"Planning"}`, 200)
	workspaceRequest(t, a, "/items", `{"projectID":"P-1","title":"Retreat"}`, 200)
	makeBody := func(parent workItem, n int) string {
		t.Helper()
		rows := []map[string]any{}
		for i := range n {
			deps := []int{}
			if i > 0 {
				deps = append(deps, i-1)
			}
			rows = append(rows, map[string]any{"title": "Step " + ticketID(i), "assigneeID": "", "dependsOn": deps})
		}
		raw, err := json.Marshal(map[string]any{"approved": true, "expectedItem": parent, "expectedAgents": map[string]string{}, "checklistID": "", "tasks": rows})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	parent := a.workspace.data.Items[0]
	workspaceRequest(t, a, planPath, makeBody(parent, 0), 400)
	workspaceRequest(t, a, planPath, makeBody(parent, maxSubtasks+1), 400)
	workspaceRequest(t, a, planPath, makeBody(parent, maxSubtasks), 200)
	child := a.workspace.data.Items[1]
	workspaceRequest(t, a, "/items/WNG-2/plan", makeBody(child, 1), 409)
	if len(a.workspace.data.Items) != maxSubtasks+1 || child.MessageID != "" || len(a.workspace.data.Messages) != 0 {
		t.Fatal("unexpected links or generated messages")
	}
}

func dependenciesBody(t *testing.T, a *app) string {
	t.Helper()
	state := workspaceRequest(t, a, "", "", 200)
	versions, _ := state["planRevisions"].(map[string]any)
	revision, _ := versions["WNG-1"].(string)
	return `{"approved":true,"dependencies":{"revision":"` + revision + `","tasks":[{"itemID":"WNG-2","dependsOn":[]},{"itemID":"WNG-3","dependsOn":["WNG-2"]}]}}`
}

func TestPlanDependencies(t *testing.T) {
	a := checklistFixture(t)
	source := checklistForPlan(t, a, "WNG-1")
	workspaceRequest(t, a, planPath, planBody(t, a, source), 200)
	body := dependenciesBody(t, a)
	before := a.workspace.data
	for _, change := range [][2]string{
		{`"approved":true`, `"approved":false`},
		{`"approved":true`, `"approved":true,"tasks":[]`},
		{`"WNG-3"`, `"WNG-1"`},
		{`"WNG-3"`, `"WNG-2"`},
		{`"dependsOn":[]`, `"dependsOn":null`},
		{`"dependsOn":[]`, `"dependsOn":["WNG-3"]`},
		{`["WNG-2"]`, `["WNG-2","WNG-2"]`},
		{`["WNG-2"]`, `["WNG-3"]`},
		{`["WNG-2"]`, `["WNG-4"]`},
		{`,{"itemID":"WNG-3","dependsOn":["WNG-2"]}`, ``},
	} {
		workspaceRequest(t, a, planPath, strings.Replace(body, change[0], change[1], 1), 400)
	}
	workspaceRequest(t, a, "/items/WNG-2/plan", body, 409)
	for _, update := range [][2]string{
		{"/agents/A-1", `{"role":"Updated role"}`},
		{"/items/WNG-2", `{"status":"done"}`},
		{"/items/WNG-3", `{"assigneeID":"me"}`},
		{"/items/WNG-1", `{"title":"Updated"}`},
	} {
		workspaceRequest(t, a, update[0], update[1], 200)
		workspaceRequest(t, a, planPath, body, 409)
		body = dependenciesBody(t, a)
	}
	codes := make(chan int, 2)
	for range 2 {
		go func() { codes <- post(a, "/api/workspace"+planPath, body).Code }()
	}
	got := []int{<-codes, <-codes}
	slices.Sort(got)
	if !slices.Equal(got, []int{200, 409}) {
		t.Fatal("concurrent dependency edits", got)
	}
	if !slices.Equal(before.Plans[0].Tasks[0].DependsOn, []string{"WNG-3"}) {
		t.Fatal("mutated previous snapshot")
	}
	root := a.root.Name()
	a.close()
	b, err := openApp("", root)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	data := b.workspace.data
	plan := data.Plans[0]
	if plan.ChecklistID != source || len(plan.Tasks[0].DependsOn) != 0 || !slices.Equal(plan.Tasks[1].DependsOn, []string{"WNG-2"}) || len(data.Items) != 3 || data.Items[1].Status != "done" || len(data.TaskResults) != 0 || len(data.Messages) != len(before.Messages) {
		t.Fatal("restart lost dependency changes or changed unrelated work")
	}
}

func TestPlanDependencyFailedSave(t *testing.T) {
	a := checklistFixture(t)
	workspaceRequest(t, a, planPath, planBody(t, a, ""), 200)
	body := dependenciesBody(t, a)
	file := filepath.Join(a.root.Name(), "personal.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file+".copy", raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(file+".copy", file); err != nil {
		t.Fatal(err)
	}
	before := a.workspace.revision
	workspaceRequest(t, a, planPath, body, 409)
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(raw, after) || a.workspace.revision != before || !slices.Equal(a.workspace.data.Plans[0].Tasks[0].DependsOn, []string{"WNG-3"}) {
		t.Fatal("dependency changes leaked after a failed write")
	}
}
