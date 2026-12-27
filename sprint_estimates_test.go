package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestSprintEstimates(t *testing.T) {
	a := checklistFixture(t)
	const edit = "/items/WNG-1"
	const path = "/projects/P-1/sprints"
	rev := func() string { return a.workspace.data.sprintRevisions()["P-1"] }
	for _, bad := range []string{"-1", "1.5", "01", "1e2", "1000", " "} {
		workspaceRequest(t, a, edit, `{"storyPoints":"`+bad+`","expectedStoryPoints":""}`, 400)
	}
	workspaceRequest(t, a, "/items", `{"projectID":"P-1","title":"Review","storyPoints":"0"}`, 200)
	workspaceRequest(t, a, "/items", `{"projectID":"P-1","title":"Unestimated"}`, 200)
	workspaceRequest(t, a, path, `{"action":"create","name":"Launch","goal":"Ready","tickets":["WNG-1","WNG-2","WNG-3"],"revision":"`+rev()+`"}`, 200)
	workspaceRequest(t, a, path, `{"action":"start","revision":"`+rev()+`"}`, 200)
	old := rev()
	workspaceRequest(t, a, edit, `{"storyPoints":"8","expectedStoryPoints":""}`, 200)
	workspaceRequest(t, a, edit, `{"storyPoints":"2","expectedStoryPoints":""}`, 409)
	workspaceRequest(t, a, edit, `{"storyPoints":"2"}`, 400)
	complete := func(revision string, code int) {
		workspaceRequest(t, a, path, `{"action":"complete","handling":"release","approved":true,"revision":"`+revision+`"}`, code)
	}
	complete(old, 409)
	complete(rev(), 200)
	workspaceRequest(t, a, edit, `{"storyPoints":"","expectedStoryPoints":"8"}`, 200)
	raw, err := a.root.ReadFile("personal.json")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := decodeWorkspace(raw, "")
	if err != nil {
		t.Fatal(err)
	}
	points := saved.Sprints[0].Estimates
	if len(points) != 3 || points["WNG-1"] != "8" || points["WNG-2"] != "0" || points["WNG-3"] != "" || saved.Items[0].StoryPoints != "" {
		t.Fatal("estimate snapshot changed")
	}
	for _, bad := range []string{`"WNG-1":"-1"`, `"WNG-8":"8"`} {
		if _, err := decodeWorkspace(bytes.Replace(raw, []byte(`"WNG-1":"8"`), []byte(bad), 1), ""); err == nil {
			t.Fatal("invalid estimate snapshot")
		}
	}
	saved.Sprints[0].Estimates = nil
	legacy, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeWorkspace(legacy, ""); err != nil {
		t.Fatal(err)
	}
}

func TestSprintLegacyEstimates(t *testing.T) {
	// Complete a sprint with no estimates and remove only the new snapshot field.
	a := checklistFixture(t)
	change := func(fields string) {
		t.Helper()
		rev := a.workspace.data.sprintRevisions()["P-1"]
		workspaceRequest(t, a, "/projects/P-1/sprints", `{"revision":"`+rev+`",`+fields+`}`, 200)
	}
	change(`"action":"create","name":"Legacy","goal":"Read","tickets":["WNG-1"]`)
	change(`"action":"start"`)
	change(`"action":"complete","approved":true,"handling":"release"`)
	raw, err := a.root.ReadFile("personal.json")
	if err != nil {
		t.Fatal(err)
	}
	legacy := bytes.Replace(raw, []byte(`,"estimates":{"WNG-1":""}`), nil, 1)
	if bytes.Contains(legacy, []byte("estimates")) || bytes.Contains(legacy, []byte("storyPoints")) {
		t.Fatal("invalid legacy fixture")
	}
	file, err := decodeWorkspace(legacy, "")
	if err != nil {
		t.Fatal(err)
	}
	file.apply("items", "WNG-1", map[string]string{"storyPoints": "999"})
	if file.validate() != nil || file.Sprints[0].Estimates != nil {
		t.Fatal("legacy completion gained a current estimate")
	}
	file.Sprints = nil
	file.Repo = "checkout"
	file.apply("items", "WNG-1", map[string]string{"storyPoints": ""})
	raw, err = json.Marshal(file)
	if err != nil || file.validate() != nil {
		t.Fatal("invalid checkout fixture")
	}
	if _, err := decodeWorkspace(raw, file.Repo); err == nil {
		t.Fatal("loaded personal estimate history in checkout")
	}
}
