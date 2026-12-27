package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestTicketProgress(t *testing.T) {
	a := checklistFixture(t)
	const route = "/items/WNG-1/progress"
	const body = `{"approved":true,"sourceID":"M-2","expectedBody":"WNG-1 · Backlog\nAssigned to Planner (A-1)","activityCount":1,"previousReplyID":""}`
	for _, pair := range [][2]string{{"true", "false"}, {"M-2", "M-1"}, {"Planner", "Other"}, {"Count\":1", "Count\":0"}} {
		workspaceRequest(t, a, route, strings.Replace(body, pair[0], pair[1], 1), 409)
	}
	if len(a.workspace.data.Messages) != 4 {
		t.Fatal("posted before review")
	}
	workspaceRequest(t, a, route, strings.Replace(body, "}", `,"body":"extra"}`, 1), 400)
	codes := make(chan int, 2)
	for range 2 {
		go func() { codes <- post(a, "/api/workspace"+route, body).Code }()
	}
	x, y := <-codes, <-codes
	if !(x == 200 && y == 409 || y == 200 && x == 409) {
		t.Fatal(x, y)
	}
	messages := a.workspace.data.Messages
	if len(messages) != 5 || messages[4].ParentID != "M-1" || messages[4].Body != "WNG-1 · Backlog\nAssigned to Planner (A-1)" {
		t.Fatal("wrong reply")
	}
	updated := strings.Replace(body, `ReplyID":""`, `ReplyID":"M-5"`, 1)
	workspaceRequest(t, a, route, updated, 409)
	workspaceRequest(t, a, "/items/WNG-1", `{"status":"done","assigneeID":""}`, 200)
	workspaceRequest(t, a, route, updated, 409)
	workspaceRequest(t, a, route, `{"approved":true,"sourceID":"M-2","expectedBody":"WNG-1 · Done\nUnassigned","activityCount":2,"previousReplyID":"M-5"}`, 200)
	raw, err := a.root.ReadFile("personal.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeWorkspace(raw, ""); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"WNG-1 · Done", "WNG-2 · Done"}, {`"replyID":"M-5"`, `"replyID":"M-4"`}} {
		if _, err := decodeWorkspace(bytes.Replace(raw, []byte(pair[0]), []byte(pair[1]), 1), ""); err == nil {
			t.Fatal("invalid progress accepted")
		}
	}
	workspaceRequest(t, a, "/items", `{"projectID":"P-1","title":"No thread"}`, 200)
	workspaceRequest(t, a, "/items/WNG-2/progress", body, 409)
}

func TestProgressForSharedSource(t *testing.T) {
	a := checklistFixture(t)
	workspaceRequest(t, a, planPath, planBody(t, a, ""), 200)
	workspaceRequest(t, a, "/items/WNG-2/progress", `{"approved":true,"sourceID":"M-2","expectedBody":"WNG-2 · Backlog\nAssigned to You","activityCount":1}`, 200)
	data := a.workspace.data
	if len(data.Progress) != 1 || data.Progress[0].ItemID != "WNG-2" || data.Messages[4].ParentID != "M-1" {
		t.Fatal("reply lost its subtask or thread")
	}
}

func TestProgressUnavailableInCheckout(t *testing.T) {
	a, err := openApp(repository(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	res := post(a, "/api/workspace/items/WNG-1/progress", `{"approved":true}`)
	if res.Code != 405 && res.Code != 404 {
		t.Fatal("personal route in checkout", res.Code)
	}
}
