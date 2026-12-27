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
	f.app.worker.Lock()
	f.app.codex.task.expires = time.Now().Add(-time.Minute)
	f.app.worker.Unlock()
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
