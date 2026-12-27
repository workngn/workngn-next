package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestSprintLifecycle(t *testing.T) {
	a := checklistFixture(t)
	workspaceRequest(t, a, "/items", `{"projectID":"P-1","title":"Send invites"}`, 200)
	workspaceRequest(t, a, "/projects", `{"name":"Other"}`, 200)
	workspaceRequest(t, a, "/items", `{"projectID":"P-2","title":"Other work"}`, 200)
	const path = "/projects/P-1/sprints"
	revision := func() string {
		s := workspaceRequest(t, a, "", "", 200)
		if s["sprintRevisions"] == nil {
			t.Fatal("no sprint revision")
		}
		return s["sprintRevisions"].(map[string]any)["P-1"].(string)
	}
	send := func(rev, fields string, status int) map[string]any {
		return workspaceRequest(t, a, path, `{"revision":"`+rev+`",`+fields+`}`, status)
	}
	const create = `"action":"create","name":"First","goal":"Book the venue","target":"2028-02-29","tickets":["WNG-1"]`
	first := revision()
	for _, bad := range []string{`"tickets":["WNG-3"]`, `"tickets":["WNG-1","WNG-1"]`, `"target":"2027-02-29","tickets":[]`} {
		send(first, `"action":"create","name":"Invalid","goal":"Test",`+bad, 400)
	}
	send(first, create, 200)
	send(first, create, 409)
	send(revision(), `"action":"edit","name":"First","goal":"Plan event","tickets":["WNG-1","WNG-2"]`, 200)
	send(revision(), `"action":"start"`, 200)
	old := revision()
	workspaceRequest(t, a, "/items/WNG-1", `{"status":"done"}`, 200)
	const complete = `"action":"complete","approved":true,"handling":"carry","name":"Second","goal":"Invite members"`
	send(old, complete, 409)
	send(revision(), `"action":"complete","approved":true`, 400)
	send(revision(), `"action":"complete","handling":"release"`, 400)
	before := workspaceRequest(t, a, "", "", 200)
	state := send(revision(), complete, 200)
	for _, key := range []string{"items", "ticketActivity", "messages", "taskResults", "agents", "plans"} {
		x, _ := json.Marshal(before[key])
		y, _ := json.Marshal(state[key])
		if !bytes.Equal(x, y) {
			t.Fatal("changed", key)
		}
	}
	rows := state["sprints"].([]any)
	if len(rows) != 2 || rows[0].(map[string]any)["state"] != "completed" || rows[1].(map[string]any)["tickets"].([]any)[0] != "WNG-2" {
		t.Fatal("bad carryover")
	}
	send(revision(), `"action":"start"`, 200)
	send(revision(), `"action":"complete","approved":true,"handling":"release"`, 200)
	raw, err := a.root.ReadFile("personal.json")
	if err != nil || backupStatus(bytes.NewReader(raw), &bytes.Buffer{}) != 0 {
		t.Fatal("bad backup")
	}
	if _, err := decodeWorkspace(bytes.Replace(raw, []byte(`"unfinished":["WNG-2"]`), []byte(`"unfinished":["WNG-3"]`), 1), ""); err == nil {
		t.Fatal("invalid history")
	}
}

func TestSprintTransitions(t *testing.T) {
	a := checklistFixture(t)
	change := func(fields string, status int) {
		t.Helper()
		rev := a.workspace.data.sprintRevisions()["P-1"]
		workspaceRequest(t, a, "/projects/P-1/sprints", `{"revision":"`+rev+`",`+fields+`}`, status)
	}
	const empty = `"action":"create","name":"First","goal":"Prepare","tickets":[]`
	change(empty, 200)
	change(empty, 400)
	change(`"action":"start"`, 400)
	change(`"action":"edit","name":"First","goal":"Prepare","tickets":["WNG-1"]`, 200)
	change(`"action":"complete","approved":true`, 400)
	change(`"action":"start"`, 200)
	change(`"action":"start"`, 400)
	change(`"action":"edit","name":"First","goal":"Prepare","tickets":[]`, 400)
	workspaceRequest(t, a, "/items/WNG-1", `{"status":"done"}`, 200)
	change(`"action":"complete","approved":true,"handling":"release"`, 400)
	change(`"action":"complete","approved":true`, 200)
	workspaceRequest(t, a, "/items/WNG-1", `{"status":"backlog"}`, 200)
	if len(a.workspace.data.Sprints[0].Unfinished) != 0 {
		t.Fatal("reopened ticket changed history")
	}
	change(`"action":"edit","name":"Closed","goal":"Modify","tickets":[]`, 400)
}

func TestSprintPersonalOnly(t *testing.T) {
	a, err := openApp(repository(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	state := workspaceRequest(t, a, "/projects", `{"name":"Checkout"}`, 200)
	workspaceRequest(t, a, "/items", `{"projectID":"P-1","title":"Review","storyPoints":"3"}`, 400)
	if state["sprintRevisions"] != nil {
		t.Fatal("checkout includes sprint controls")
	}
	response := post(a, "/api/workspace/projects/P-1/sprints", `{}`)
	if response.Code != 404 && response.Code != 405 {
		t.Fatal("personal route in checkout")
	}
	data := a.workspace.data
	data.Sprints = []sprint{{ID: "S-1", ProjectID: "P-1", State: "planned", Name: "First", Goal: "Prepare", Tickets: []string{}}}
	raw, err := json.Marshal(workspaceFile{1, a.repo, data})
	if err != nil || data.validate() != nil {
		t.Fatal("bad fixture")
	}
	if _, err := decodeWorkspace(raw, a.repo); err == nil {
		t.Fatal("loaded personal sprint in checkout")
	}
}

func TestSprintScope(t *testing.T) {
	a := checklistFixture(t)
	for _, title := range []string{"Plan", "Draft", "Proof"} {
		workspaceRequest(t, a, "/items", `{"projectID":"P-1","title":"`+title+`"}`, 200)
	}
	workspaceRequest(t, a, "/projects", `{"name":"Other"}`, 200)
	workspaceRequest(t, a, "/items", `{"projectID":"P-2","title":"Other"}`, 200)
	change := func(fields string, status int) {
		t.Helper()
		rev := a.workspace.data.sprintRevisions()["P-1"]
		workspaceRequest(t, a, "/projects/P-1/sprints", `{"revision":"`+rev+`",`+fields+`}`, status)
	}
	const scope = `"action":"scope","approved":true,"tickets":["WNG-1","WNG-3"]`
	change(`"action":"create","name":"First","goal":"Prepare","tickets":["WNG-1","WNG-2"]`, 200)
	change(scope, 400)
	change(`"action":"start"`, 200)
	workspaceRequest(t, a, "/items/WNG-1", `{"status":"done"}`, 200)
	workspaceRequest(t, a, "/items/WNG-4", `{"status":"done"}`, 200)
	for _, bad := range []string{
		`"action":"scope","tickets":["WNG-1","WNG-3"]`,
		`"action":"edit","name":"First","goal":"Prepare","tickets":["WNG-1"]`,
		`"action":"scope","approved":true,"tickets":["WNG-2"]`,
		`"action":"scope","approved":true,"tickets":["WNG-1","WNG-4"]`,
		`"action":"scope","approved":true,"tickets":["WNG-1","WNG-5"]`,
		`"action":"scope","approved":true,"tickets":["WNG-1","WNG-2"]`,
	} {
		change(bad, 400)
	}
	prior := a.workspace.data
	change(scope, 200)
	change(`"action":"scope","approved":true,"tickets":["WNG-1","WNG-2","WNG-3"]`, 200)
	change(`"action":"complete","handling":"release","approved":true`, 200)
	change(scope, 400)
	raw, err := a.root.ReadFile("personal.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(`"removed":["WNG-2"]`)) || !bytes.Contains(raw, []byte(`"added":["WNG-3"]`)) {
		t.Fatal("missing scope changes")
	}
	if _, err := decodeWorkspace(raw, ""); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"WNG-5", "WNG-1", "WNG-3"} {
		bad := bytes.Replace(raw, []byte(`"removed":["WNG-2"]`), []byte(`"removed":["`+id+`"]`), 1)
		if _, err := decodeWorkspace(bad, ""); err == nil {
			t.Fatal("invalid restored scope", id)
		}
	}
	if prior.Sprints[0].Tickets[1] != "WNG-2" || prior.Sprints[0].State != "active" {
		t.Fatal("modified earlier snapshot")
	}
}
