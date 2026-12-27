package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const taskEndpoint = "workspace/items/WNG-1/codex"
const taskPreview = `{"action":"preview","messageIDs":["M-2"]}`

func taskFixture(t *testing.T) *codexTest {
	t.Helper()
	f := fixtureAt(t, "", t.TempDir())
	f.mode(t, "task")
	f.call(t, f.owner, "codex/unlock", `{"code":"`+f.code+`"}`, 200)
	f.call(t, "", "workspace/projects", `{"name":"Book club"}`, 200)
	f.call(t, "", "workspace/messages", `{"channelID":"C-1","body":"Unselected private note"}`, 200)
	f.call(t, "", "workspace/messages", `{"channelID":"C-1","parentID":"M-1","body":"Meet at noon"}`, 200)
	f.call(t, "", "workspace/messages", `{"channelID":"C-1","body":"Other thread"}`, 200)
	f.call(t, "", "workspace/agents", `{"name":"Planner","role":"Editor","provider":"codex","instructions":"Be concise"}`, 200)
	f.call(t, "", "workspace/items", `{"messageID":"M-1","title":"Draft a reminder","projectID":"P-1","assigneeID":"A-1"}`, 200)
	return f
}

func approveTask(p response) string {
	return `{"action":"approve","approved":true,"approval":"` + p.Approval + `"}`
}

func TestPersonalTaskReview(t *testing.T) {
	f := taskFixture(t)
	f.call(t, "", taskEndpoint, taskPreview, 403)
	f.call(t, f.owner, taskEndpoint, `{"action":"preview","messageIDs":["M-3"]}`, 400)
	p := f.call(t, f.owner, taskEndpoint, taskPreview, 200)
	if p.Approval == "" || p.Account == "" || !strings.Contains(p.Prompt, "Meet at noon") || strings.Contains(p.Prompt, "Unselected") {
		t.Fatal("wrong disclosure")
	}
	f.call(t, "", taskEndpoint, approveTask(p), 403)
	state := f.call(t, f.owner, taskEndpoint, approveTask(p), 200)
	f.call(t, f.owner, taskEndpoint, approveTask(p), 409)
	one := state.TaskResults[0]
	if one.Status != "review" || one.Text == "" || len(state.Messages) != 3 {
		t.Fatal("expected a private review")
	}
	locked := f.call(t, "", "workspace", "", 200)
	if locked.TaskResults[0].Text != "" || locked.TaskResults[0].Log != "" || locked.Codex.Account != "" || locked.Codex.Ready || state.Codex.Account != "" {
		t.Fatal("exposed owner data")
	}
	f.mode(t, "")
	p = f.call(t, f.owner, taskEndpoint, `{"action":"preview","previousID":"`+one.ID+`","feedback":"Shorten"}`, 200)
	if !strings.Contains(p.Prompt, one.Text) || !strings.Contains(p.Prompt, "Shorten") {
		t.Fatal("missing revision context")
	}
	state = f.call(t, f.owner, taskEndpoint, approveTask(p), 200)
	two := state.TaskResults[1]
	if two.PreviousID != one.ID || two.Status != "review" {
		t.Fatal("revision not preserved")
	}
	f.mode(t, "private")
	p = f.call(t, f.owner, taskEndpoint, `{"action":"preview","previousID":"`+two.ID+`","feedback":"Shorter"}`, 200)
	failure := f.call(t, f.owner, taskEndpoint, approveTask(p), 200)
	if failure.TaskResults[2].Status != "failed" {
		t.Fatal("expected failed revision")
	}
	decision := func(action string, result taskResult) string {
		return fmt.Sprintf(`{"action":"%s","approved":true,"resultID":"%s","textDigest":"%x"}`, action, result.ID, sha256.Sum256([]byte(result.Text)))
	}
	f.call(t, f.owner, taskEndpoint, decision("accept", one), 409)
	f.call(t, f.owner, taskEndpoint, decision("share", two), 409)
	f.call(t, "", taskEndpoint, decision("accept", two), 403)
	changed := two
	changed.Text += "x"
	f.call(t, f.owner, taskEndpoint, decision("accept", changed), 409)
	state = f.call(t, f.owner, taskEndpoint, decision("accept", two), 200)
	if len(state.Messages) != 3 || state.TaskResults[1].Status != "accepted" {
		t.Fatal("implicit share")
	}
	late := `{"action":"preview","previousID":"` + two.ID + `","feedback":"Already accepted"}`
	f.call(t, f.owner, taskEndpoint, late, 400)
	f.call(t, f.owner, taskEndpoint, approveTask(p), 409)
	data := f.app.root.Name()
	f.server.Close()
	f.app.close()
	g := fixtureAt(t, "", data)
	g.call(t, g.owner, "codex/unlock", `{"code":"`+g.code+`"}`, 200)
	g.call(t, g.owner, taskEndpoint, decision("share", changed), 409)
	g.call(t, g.owner, taskEndpoint, decision("share", two), 200)
	g.call(t, g.owner, taskEndpoint, decision("share", two), 409)
	g.call(t, g.owner, taskEndpoint, late, 400)
	shared := g.call(t, "", "workspace", "", 200)
	if len(shared.Messages) != 4 || shared.Messages[3].ParentID != "M-1" || shared.Messages[3].Body != "Codex · WNG-1\n\n"+two.Text || shared.TaskResults[1].ReplyID != "M-4" {
		t.Fatal("bad thread share")
	}
	raw, err := g.app.root.ReadFile("personal.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{p.Approval, p.Account, f.owner, g.owner, "privateID", "private@example.invalid"} {
		if strings.Contains(string(raw), part) {
			t.Fatal("stored private profile or consent value")
		}
	}
}

func TestPersonalTaskScope(t *testing.T) {
	f := taskFixture(t)
	preview := func() response { return f.call(t, f.owner, taskEndpoint, taskPreview, 200) }
	p := preview()
	f.app.mu.Lock()
	f.app.codex.tasks["WNG-1"].expires = time.Now().Add(-time.Minute)
	f.app.mu.Unlock()
	f.call(t, f.owner, taskEndpoint, approveTask(p), 409)
	p = preview()
	f.call(t, "", "workspace/items/WNG-1", `{"status":"in_progress"}`, 200)
	f.call(t, f.owner, taskEndpoint, approveTask(p), 409)
	p = preview()
	f.call(t, "", "workspace/agents/A-1", `{"instructions":"Changed"}`, 200)
	f.call(t, f.owner, taskEndpoint, approveTask(p), 409)
	p = preview()
	f.call(t, "", "workspace/agents/A-1", `{"provider":"demo"}`, 200)
	f.call(t, f.owner, taskEndpoint, approveTask(p), 409)
	f.call(t, f.owner, taskEndpoint, taskPreview, 400)
	if _, err := os.Stat(filepath.Join(f.app.codex.cli.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("stale request reached the provider")
	}
}

func waitForTask(t *testing.T, f *codexTest) {
	t.Helper()
	until := time.Now().Add(8 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(f.app.codex.cli.Home, "called")); err == nil {
			break
		}
		if time.Now().After(until) {
			t.Fatal("provider never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestPersonalTaskCancellation(t *testing.T) {
	f := taskFixture(t)
	f.mode(t, "hang")
	consent := approveTask(f.call(t, f.owner, taskEndpoint, taskPreview, 200))
	req := f.request(t, f.owner, taskEndpoint, consent)
	type result struct {
		res *http.Response
		err error
	}
	done := make(chan result, 1)
	go func() { r, e := f.server.Client().Do(req); done <- result{r, e} }()
	waitForTask(t, f)
	current := f.call(t, f.owner, "workspace", "", 200).TaskResults[0]
	if current.Status != "running" {
		t.Fatal("missing active run")
	}
	cancel := `{"action":"cancel","resultID":"` + current.ID + `"}`
	f.call(t, "", taskEndpoint, cancel, 403)
	f.call(t, f.owner, taskEndpoint, `{"action":"cancel","resultID":"wrong"}`, 409)
	// A concurrent personal edit must survive the asynchronous result.
	f.call(t, "", "workspace/messages", `{"channelID":"C-1","body":"During generation"}`, 200)
	f.call(t, f.owner, taskEndpoint, cancel, 200)
	select {
	case result := <-done:
		if result.err != nil {
			t.Fatal(result.err)
		}
		state := f.read(t, result.res, 200)
		if state.TaskResults[0].Status != "failed" || !strings.Contains(state.TaskResults[0].Log, "Stopped") || len(state.Messages) != 4 {
			t.Fatal("lost cancellation or new message")
		}
	case <-time.After(6 * time.Second):
		t.Fatal("did not stop")
	}
	f.call(t, f.owner, taskEndpoint, consent, 409)
	f.mode(t, "task")
	retry := approveTask(f.call(t, f.owner, taskEndpoint, taskPreview, 200))
	state := f.call(t, f.owner, taskEndpoint, retry, 200)
	if state.TaskResults[1].Status != "review" {
		t.Fatal("retry was not preserved")
	}
}

func TestPersonalTaskInterrupted(t *testing.T) {
	f := taskFixture(t)
	f.server.Close()
	data := f.app.root.Name()
	next := f.app.workspace.data
	next.TaskResults = []taskResult{{ID: "interrupted", ItemID: "WNG-1", AgentID: "A-1", AgentName: "Planner", Status: "running", CreatedAt: time.Now()}}
	if err := f.app.savePersonal(next); err != nil {
		t.Fatal(err)
	}
	f.app.close()
	a, err := openApp("", data)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	saved := a.workspace.data.TaskResults[0]
	if saved.Status != "failed" || !strings.Contains(saved.Log, "Interrupted") {
		t.Fatal("lost interrupted work")
	}
}

const secondTask = "workspace/items/WNG-2/codex"
const plainPreview = `{"action":"preview"}`

func twoTaskFixture(t *testing.T) *codexTest {
	t.Helper()
	f := taskFixture(t)
	f.call(t, "", "workspace/items", `{"projectID":"P-1","title":"Draft a follow-up","assigneeID":"A-1"}`, 200)
	return f
}

func TestPersonalIndependentPreviews(t *testing.T) {
	f := twoTaskFixture(t)
	preview := func(endpoint string) response {
		t.Helper()
		return f.call(t, f.owner, endpoint, plainPreview, 200)
	}
	first := preview(taskEndpoint)
	second := preview(secondTask)
	if first.Approval == second.Approval || !strings.Contains(second.Prompt, "Draft a follow-up") || strings.Contains(first.Prompt, "Draft a follow-up") {
		t.Fatal("previews not separated")
	}
	// Sending the wrong token cannot discard either ticket's current preview.
	f.call(t, f.owner, secondTask, approveTask(first), 409)
	replacement := preview(secondTask)
	f.call(t, f.owner, secondTask, approveTask(second), 409)
	f.call(t, f.owner, taskEndpoint, approveTask(first), 200)
	f.call(t, f.owner, taskEndpoint, approveTask(first), 409)
	state := f.call(t, f.owner, secondTask, approveTask(replacement), 200)
	if len(state.TaskResults) != 2 || state.TaskResults[0].ItemID != "WNG-1" || state.TaskResults[1].ItemID != "WNG-2" || state.TaskResults[0].Status != "review" || state.TaskResults[1].Status != "review" {
		t.Fatal("independent reviews lost")
	}
}

func TestPersonalApprovalsInvalidated(t *testing.T) {
	f := twoTaskFixture(t)
	one, two := f.call(t, f.owner, taskEndpoint, plainPreview, 200), f.call(t, f.owner, secondTask, plainPreview, 200)
	f.call(t, f.owner, "codex/check", "{}", 200)
	f.call(t, f.owner, taskEndpoint, approveTask(one), 409)
	f.call(t, f.owner, secondTask, approveTask(two), 409)
	one, two = f.call(t, f.owner, taskEndpoint, plainPreview, 200), f.call(t, f.owner, secondTask, plainPreview, 200)
	data := f.app.root.Name()
	f.server.Close()
	f.app.close()
	g := fixtureAt(t, "", data)
	g.call(t, g.owner, "codex/unlock", `{"code":"`+g.code+`"}`, 200)
	g.call(t, g.owner, taskEndpoint, approveTask(one), 409)
	g.call(t, g.owner, secondTask, approveTask(two), 409)
	if _, err := os.Stat(filepath.Join(g.app.codex.cli.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("stale approval reached provider")
	}
}

func TestPersonalReviewWhileRunning(t *testing.T) {
	f := twoTaskFixture(t)
	p := f.call(t, f.owner, taskEndpoint, plainPreview, 200)
	result := f.call(t, f.owner, taskEndpoint, approveTask(p), 200).TaskResults[0]
	called := filepath.Join(f.app.codex.cli.Home, "called")
	if err := os.Remove(called); err != nil {
		t.Fatal(err)
	}
	f.call(t, "", "workspace/items", `{"projectID":"P-1","title":"Third task","assigneeID":"A-1"}`, 200)
	const third = "workspace/items/WNG-3/codex"
	pending := f.call(t, f.owner, third, plainPreview, 200)
	f.call(t, "", "workspace/items", `{"projectID":"P-1","title":"Fourth task","assigneeID":"A-1"}`, 200)
	const fourth = "workspace/items/WNG-4/codex"
	untouched := f.call(t, f.owner, fourth, plainPreview, 200)
	f.mode(t, "hang")
	second := f.call(t, f.owner, secondTask, plainPreview, 200)
	req := f.request(t, f.owner, secondTask, approveTask(second))
	done := make(chan *http.Response, 1)
	go func() { res, _ := f.server.Client().Do(req); done <- res }()
	waitForTask(t, f)
	state := f.call(t, f.owner, "workspace", "", 200)
	if state.Codex.TaskLimit != 1 || len(state.TaskResults) != 2 || state.TaskResults[1].Status != "running" {
		t.Fatal("missing active task")
	}
	active := state.TaskResults[1]
	cancel := `{"action":"cancel","resultID":"` + active.ID + `"}`
	f.call(t, f.owner, taskEndpoint, cancel, 409)
	f.call(t, f.owner, third, approveTask(pending), 409)
	f.call(t, f.owner, third, plainPreview, 409)
	decision := func(action string) string {
		return fmt.Sprintf(`{"action":"%s","approved":true,"resultID":"%s","textDigest":"%x"}`, action, result.ID, sha256.Sum256([]byte(result.Text)))
	}
	f.call(t, f.owner, secondTask, decision("accept"), 409)
	f.call(t, f.owner, taskEndpoint, decision("accept"), 200)
	state = f.call(t, f.owner, taskEndpoint, decision("share"), 200)
	if state.TaskResults[1].Status != "running" || state.TaskResults[0].Status != "shared" {
		t.Fatal("review affected another task")
	}
	f.call(t, f.owner, secondTask, cancel, 200)
	select {
	case res := <-done:
		if res == nil {
			t.Fatal("missing response")
		}
		state = f.read(t, res, 200)
	case <-time.After(6 * time.Second):
		t.Fatal("task did not stop")
	}
	if len(state.TaskResults) != 2 || state.TaskResults[1].Status != "failed" || state.TaskResults[0].Status != "shared" || len(state.Messages) != 4 {
		t.Fatal("cancellation lost a decision or enqueued a request")
	}
	f.mode(t, "task")
	f.call(t, f.owner, third, approveTask(pending), 409)
	state = f.call(t, f.owner, fourth, approveTask(untouched), 200)
	if len(state.TaskResults) != 3 || state.TaskResults[2].ItemID != "WNG-4" || state.TaskResults[2].Status != "review" {
		t.Fatal("cancellation invalidated an unrelated preview")
	}
}

func TestPersonalAccountChangeBeforeTurn(t *testing.T) {
	f := twoTaskFixture(t)
	first := f.call(t, f.owner, taskEndpoint, taskPreview, 200)
	second := f.call(t, f.owner, secondTask, plainPreview, 200)
	f.mode(t, "changed")
	state := f.call(t, f.owner, taskEndpoint, approveTask(first), 200)
	if len(state.TaskResults) != 1 || state.TaskResults[0].Status != "failed" {
		t.Fatal("accepted changed account")
	}
	f.mode(t, "api")
	state = f.call(t, f.owner, secondTask, approveTask(second), 200)
	if len(state.TaskResults) != 2 || state.TaskResults[1].Status != "failed" {
		t.Fatal("accepted billing change")
	}
	if _, err := os.Stat(filepath.Join(f.app.codex.cli.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("sent a task to a different account")
	}
}

func TestPersonalDiscardPreview(t *testing.T) {
	f := twoTaskFixture(t)
	one := f.call(t, f.owner, taskEndpoint, plainPreview, 200)
	second := f.call(t, f.owner, secondTask, plainPreview, 200)
	replacement := f.call(t, f.owner, secondTask, plainPreview, 200)
	revoke := func(p response) string { return `{"action":"discard","approval":"` + p.Approval + `"}` }
	f.call(t, "", taskEndpoint, revoke(one), 403)
	f.call(t, f.owner, secondTask, revoke(one), 409)
	f.call(t, f.owner, secondTask, revoke(second), 409)
	f.app.worker.Lock()
	func() {
		defer f.app.worker.Unlock()
		f.call(t, f.owner, taskEndpoint, revoke(one), 200)
	}()
	f.call(t, f.owner, taskEndpoint, revoke(one), 409)
	f.call(t, f.owner, taskEndpoint, approveTask(one), 409)
	state := f.call(t, f.owner, secondTask, approveTask(replacement), 200)
	if len(state.TaskResults) != 1 || state.TaskResults[0].ItemID != "WNG-2" || state.TaskResults[0].Status != "review" {
		t.Fatal("discard affected another preview or dispatched unexpected work")
	}
}
