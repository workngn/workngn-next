package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const viewsPath = "/projects/P-1/views"

func TestProjectViewGoalFilters(t *testing.T) {
	a := checklistFixture(t)
	workspaceRequest(t, a, planPath, planBody(t, a, ""), 200)
	workspaceRequest(t, a, "/items", `{"projectID":"P-1","title":"Standalone"}`, 200)
	workspaceRequest(t, a, "/projects", `{"name":"Separate"}`, 200)
	const create = `{"action":"create","name":"My blockers","layout":"board","filters":{"goal":"WNG-1","dependency":"blocking","assignee":"A-1","readiness":"ready"}}`
	before := a.workspace.revision
	workspaceRequest(t, a, "/projects/P-2/views", create, 400)
	for _, invalid := range []string{"WNG-2", "WNG-4", "WNG-99"} {
		workspaceRequest(t, a, viewsPath, strings.Replace(create, "WNG-1", invalid, 1), 400)
	}
	workspaceRequest(t, a, viewsPath, strings.Replace(create, "blocking", "invalid", 1), 400)
	if a.workspace.revision != before {
		t.Fatal("rejected filters changed the workspace")
	}
	workspaceRequest(t, a, viewsPath, create, 200)
	workspaceRequest(t, a, "/items/WNG-1", `{"title":"Revised goal"}`, 200)
	raw, err := a.root.ReadFile("personal.json")
	if err != nil {
		t.Fatal(err)
	}
	file, err := decodeWorkspace(raw, "")
	if err != nil || len(file.TicketViews) != 1 {
		t.Fatal("lost view after goal title change", err)
	}
	for _, pair := range [][2]string{
		{`"goal":"WNG-1"`, `"goal":"WNG-2"`},
		{`"dependency":"blocking"`, `"dependency":"unknown"`},
	} {
		bad := bytes.Replace(raw, []byte(pair[0]), []byte(pair[1]), 1)
		if _, err := decodeWorkspace(bad, ""); err == nil {
			t.Fatal("accepted an invalid restored filter", pair[1])
		}
	}
}

func TestProjectViews(t *testing.T) {
	dir := t.TempDir()
	a, err := openApp("", dir)
	if err != nil {
		t.Fatal(err)
	}
	workspaceRequest(t, a, "/projects", `{"name":"Work"}`, 200)
	workspaceRequest(t, a, "/projects", `{"name":"Home"}`, 200)
	workspaceRequest(t, a, "/agents", `{"name":"Editor","provider":"demo","role":"Review"}`, 200)
	const path = viewsPath
	const other = "/projects/P-2/views"
	const create = `{"action":"create","name":"Publish","layout":"board","filters":{"assignee":"A-1","status":"review","priority":"high","query":"First edition"}}`
	state := workspaceRequest(t, a, path, create, 200)
	id := state["ticketViews"].([]any)[0].(map[string]any)["id"].(string)
	workspaceRequest(t, a, other, create, 200)
	workspaceRequest(t, a, path, `{"action":"create","name":"publish","layout":"list"}`, 400)
	for _, bad := range []string{`"status":"unknown"`, `"assignee":"A-2"`, `"priority":"unknown"`, `"readiness":"done"`, `"query":"a\nb"`,
		`"query":"` + strings.Repeat("a", 501) + `"`, `"projectID":"P-2"`} {
		workspaceRequest(t, a, path, `{"action":"create","name":"Invalid","layout":"board","filters":{`+bad+`}}`, 400)
	}
	for _, name := range []string{" ", " PUBLISH ", strings.Repeat("a", 61)} {
		workspaceRequest(t, a, path, `{"action":"create","name":"`+name+`","layout":"list"}`, 400)
	}
	workspaceRequest(t, a, "/projects/P-404/views", create, 400)
	workspaceRequest(t, a, path, `{"action":"create","name":"Test","layout":"goals"}`, 400)
	workspaceRequest(t, a, path, `{"action":"rename","id":"`+id+`","name":"Release"}`, 400)
	workspaceRequest(t, a, path, `{"action":"rename","id":"`+id+`","expectedName":"Publish","layout":"list","name":"Release"}`, 400)
	rename := `{"action":"rename","id":"` + id + `","expectedName":"Publish","name":"Release"}`
	workspaceRequest(t, a, other, rename, 409)
	workspaceRequest(t, a, path, rename, 200)
	workspaceRequest(t, a, path, rename, 409)
	a.close()
	raw, err := os.ReadFile(filepath.Join(dir, "personal.json"))
	if err != nil || backupStatus(bytes.NewReader(raw), &bytes.Buffer{}) != 0 {
		t.Fatal("saved views backup")
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		t.Fatal("bad JSON")
	}
	doc["ticketViews"].([]any)[0].(map[string]any)["projectID"] = "P-404"
	bad, _ := json.Marshal(doc)
	if _, err = decodeWorkspace(bad, ""); err == nil {
		t.Fatal("invalid restored view")
	}
	a, err = openApp("", dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	state = workspaceRequest(t, a, "", "", 200)
	v := state["ticketViews"].([]any)[0].(map[string]any)
	if v["name"] != "Release" || v["layout"] != "board" || v["filters"].(map[string]any)["query"] != "First edition" {
		t.Fatal("lost saved filters")
	}
	workspaceRequest(t, a, path, `{"action":"delete","id":"`+id+`","expectedName":"Release"}`, 400)
	workspaceRequest(t, a, path, `{"action":"delete","id":"`+id+`","expectedName":"Publish","approved":true}`, 409)
	remove := `{"action":"delete","id":"` + id + `","expectedName":"Release","approved":true}`
	state = workspaceRequest(t, a, path, remove, 200)
	if len(state["ticketViews"].([]any)) != 1 || len(state["agents"].([]any)) != 1 {
		t.Fatal("changed unrelated data")
	}
	workspaceRequest(t, a, path, `{"action":"create","name":"Release","layout":"list","filters":{"assignee":"unassigned"}}`, 200)
	workspaceRequest(t, a, path, remove, 409)
}

func TestProjectViewsUnavailableInCheckout(t *testing.T) {
	checkout, err := openApp(repository(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer checkout.close()
	workspaceRequest(t, checkout, "/projects", `{"name":"Project"}`, 200)
	if post(checkout, "/api/workspace"+viewsPath, `{"action":"create","name":"Mine","layout":"list"}`).Code == 200 {
		t.Fatal("checkout accepted views")
	}
	next := checkout.workspace.data
	next.TicketViews = []ticketView{{ID: "V-" + strings.Repeat("A", 26), ProjectID: "P-1", Name: "Mine", Layout: "list"}}
	raw, err := json.Marshal(workspaceFile{1, checkout.repo, next})
	if err != nil || next.validate() != nil {
		t.Fatal("invalid fixture")
	}
	if _, err := decodeWorkspace(raw, checkout.repo); err == nil {
		t.Fatal("checkout loaded personal views")
	}
}

func TestProjectViewConcurrentWindows(t *testing.T) {
	a := checklistFixture(t)
	workspaceRequest(t, a, viewsPath, `{"action":"create","name":"Review","layout":"list","filters":{"assignee":"me"}}`, 200)
	before := a.workspace.revision
	original := a.workspace.data.TicketViews
	target := `"id":"` + original[0].ID + `","expectedName":"Review"`
	codes := make(chan int, 2)
	for _, change := range []string{`"action":"rename","name":"Later"`, `"action":"delete","approved":true`} {
		go func() { codes <- post(a, "/api/workspace"+viewsPath, "{"+target+","+change+"}").Code }()
	}
	got := []int{<-codes, <-codes}
	slices.Sort(got)
	if !slices.Equal(got, []int{200, 409}) || a.workspace.revision != before+1 || original[0].Name != "Review" {
		t.Fatal("competing edits changed the same view twice or mutated the old snapshot", got)
	}
}

func TestProjectViewFailedSave(t *testing.T) {
	a := checklistFixture(t)
	workspaceRequest(t, a, viewsPath, `{"action":"create","name":"First","layout":"board"}`, 200)
	before := a.workspace.revision
	id := a.workspace.data.TicketViews[0].ID
	file := filepath.Join(a.root.Name(), "personal.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file+".copy", raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(file+".copy", file); err != nil {
		t.Fatal(err)
	}
	workspaceRequest(t, a, viewsPath, `{"action":"delete","id":"`+id+`","expectedName":"First","approved":true}`, 409)
	after, err := os.ReadFile(file)
	views := a.workspace.data.TicketViews
	if err != nil || !bytes.Equal(raw, after) || a.workspace.revision != before || len(views) != 1 || views[0].ID != id {
		t.Fatal("failed delete changed a saved view")
	}
}
