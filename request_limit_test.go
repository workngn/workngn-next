package main

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func setSessionLimit(f *codexTest, n int) {
	f.app.mu.Lock()
	f.app.codex.requests.Limit = n
	f.app.mu.Unlock()
}

func assertRemaining(t *testing.T, state response, limit, remaining int) {
	t.Helper()
	if state.Codex.RequestLimit != limit || state.Codex.RemainingRequests == nil || *state.Codex.RemainingRequests != remaining {
		t.Fatal("unexpected session request count")
	}
}

func TestPersonalSessionLimit(t *testing.T) {
	f := twoTaskFixture(t)
	if p := f.call(t, f.owner, taskEndpoint, plainPreview, 200); p.RemainingRequests != nil || p.RequestLimit != 0 {
		t.Fatal("limit enabled by default")
	}
	setSessionLimit(f, 2)
	observer := f.call(t, "", "workspace", "", 200)
	if observer.Codex.RequestLimit != 0 || observer.Codex.RemainingRequests != nil {
		t.Fatal("private count exposed")
	}
	p := f.call(t, f.owner, taskEndpoint, plainPreview, 200)
	if p.RequestLimit != 2 || p.RemainingRequests == nil || *p.RemainingRequests != 2 {
		t.Fatal("missing preview count")
	}
	f.call(t, f.owner, taskEndpoint, `{"action":"approve","approved":false,"approval":"`+p.Approval+`"}`, 409)
	f.call(t, f.owner, taskEndpoint, approveTask(p), 409)
	p = f.call(t, f.owner, taskEndpoint, plainPreview, 200)
	// The account changes during the last local check before turn/start.
	f.mode(t, "changed")
	failed := f.call(t, f.owner, taskEndpoint, approveTask(p), 200)
	assertRemaining(t, failed, 2, 2)
	if _, err := os.Stat(filepath.Join(f.app.codex.cli.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("sent a rejected request")
	}

	f.mode(t, "bad")
	held := f.call(t, f.owner, secondTask, plainPreview, 200)
	p = f.call(t, f.owner, taskEndpoint, plainPreview, 200)
	failed = f.call(t, f.owner, taskEndpoint, approveTask(p), 200)
	if last := failed.TaskResults[len(failed.TaskResults)-1]; last.Status != "failed" {
		t.Fatal("fixture did not fail after dispatch")
	}
	assertRemaining(t, failed, 2, 1)
	// The remaining number on a previous preview is no longer accurate.
	f.call(t, f.owner, secondTask, approveTask(held), 409)
	f.mode(t, "task")
	p = f.call(t, f.owner, secondTask, plainPreview, 200)
	if p.RemainingRequests == nil || *p.RemainingRequests != 1 {
		t.Fatal("stale confirmation")
	}
	assertRemaining(t, f.call(t, f.owner, secondTask, approveTask(p), 200), 2, 0)
	assertRemaining(t, f.call(t, f.owner, "codex/check", "{}", 200), 2, 0)
	f.call(t, f.owner, taskEndpoint, plainPreview, 409)
	f.call(t, f.owner, secondTask, approveTask(p), 409)
}

func TestOneRequestRaceAndCancellation(t *testing.T) {
	f := twoTaskFixture(t)
	setSessionLimit(f, 1)
	f.mode(t, "hang")
	start := make(chan struct{})
	done := make(chan *http.Response, 2)
	for _, ep := range []string{taskEndpoint, secondTask} {
		p := f.call(t, f.owner, ep, plainPreview, 200)
		req := f.request(t, f.owner, ep, approveTask(p))
		go func() { <-start; res, _ := f.server.Client().Do(req); done <- res }()
	}
	close(start)
	waitForTask(t, f)
	receive := func(code int) response {
		t.Helper()
		select {
		case res := <-done:
			if res == nil {
				t.Fatal("no response")
			}
			return f.read(t, res, code)
		case <-time.After(6 * time.Second):
			t.Fatal("request did not finish")
		}
		return response{}
	}
	receive(409)
	state := f.call(t, f.owner, "workspace", "", 200)
	assertRemaining(t, state, 1, 0)
	if len(state.TaskResults) != 1 || state.TaskResults[0].Status != "running" {
		t.Fatal("expected exactly one dispatched request")
	}
	active := state.TaskResults[0]
	endpoint := "workspace/items/" + active.ItemID + "/codex"
	f.call(t, f.owner, endpoint, `{"action":"cancel","resultID":"`+active.ID+`"}`, 200)
	assertRemaining(t, receive(200), 1, 0)
	f.call(t, f.owner, endpoint, plainPreview, 409)
}

func TestEditSessionRejectsStaleBaseWithoutDispatch(t *testing.T) {
	f := editFixture(t)
	setSessionLimit(f, 1)
	consent := f.preview(t)
	advance(t, f)
	f.call(t, f.owner, first+"run", consent, 409)
	assertRemaining(t, f.call(t, f.owner, "state", "", 200), 1, 1)
	if _, err := os.Stat(filepath.Join(f.app.codex.cli.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("sent a stale edit")
	}
}
