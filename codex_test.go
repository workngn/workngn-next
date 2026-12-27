package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/workngn/workngn-next/internal/providers"
)

type codexTest struct {
	app         *app
	server      *httptest.Server
	code, owner string
}

type response struct {
	TaskResults                                                          []taskResult
	Messages                                                             []message
	Source                                                               struct{ Path, Base, Blob, Content string }
	WorkspaceID                                                          string
	Codex                                                                readiness
	Tickets                                                              []ticket
	TicketID, Approval, Instructions, Prompt, Base, Account, Model, Plan string
	ExpiresAt                                                            time.Time
}

func withFixture(t *testing.T) *codexTest {
	return fixtureAt(t, repository(t), t.TempDir())
}

func fixtureAt(t *testing.T, repo, data string) *codexTest {
	t.Helper()
	dir := t.TempDir()
	binary := filepath.Join(dir, "codex")
	script, err := os.ReadFile("internal/providers/testdata/codex.sh")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, script, 0700); err != nil {
		t.Fatal(err)
	}
	a, err := openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.close)
	if err := a.configure(providers.Codex{Binary: binary, Home: filepath.Join(dir, "profile")}); err != nil {
		t.Fatal(err)
	}
	a.refresh(t.Context())
	code := a.newLaunch()
	s := httptest.NewUnstartedServer(nil)
	s.Config.Handler = a.handler(s.Listener.Addr().String())
	s.Start()
	t.Cleanup(s.Close)
	return &codexTest{a, s, code, rand.Text() + rand.Text()}
}

func (f *codexTest) request(t *testing.T, key, path, body string) *http.Request {
	t.Helper()
	method := "POST"
	if body == "" {
		method = "GET"
	}
	req, err := http.NewRequestWithContext(t.Context(), method, f.server.URL+"/api/"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", f.server.URL)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Workspace-ID", f.app.workspaceID)
	req.Header.Set("X-Workngn-Owner", key)
	return req
}

func (f *codexTest) read(t *testing.T, res *http.Response, status int) response {
	t.Helper()
	defer res.Body.Close()
	content, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status {
		t.Fatalf("wanted HTTP %d, got %d, read error %v", status, res.StatusCode, err)
	}
	for _, s := range []string{f.code, f.owner, "private@example.invalid", "privateID", "private data", "auth.openai.com", f.app.codex.cli.Home, f.app.codex.cli.Binary, `"scope":`} {
		if bytes.Contains(content, []byte(s)) {
			t.Fatal("private data in HTTP response")
		}
	}
	var state response
	if err := json.Unmarshal(content, &state); err != nil {
		t.Fatal(err)
	}
	return state
}

func (f *codexTest) call(t *testing.T, key, path, body string, status int) response {
	t.Helper()
	res, err := f.server.Client().Do(f.request(t, key, path, body))
	if err != nil {
		t.Fatal(err)
	}
	return f.read(t, res, status)
}

func (f *codexTest) mode(t *testing.T, mode string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.app.codex.cli.Home, "testcase"), []byte(mode), 0600); err != nil {
		t.Fatal(err)
	}
}

const newCodex = `{"title":"Write a checklist","description":"Read this once.","provider":"codex"}`
const first = "tickets/WNG-1/"

func (f *codexTest) start(t *testing.T) {
	t.Helper()
	state := f.call(t, f.owner, "codex/unlock", `{"code":"`+f.code+`"}`, 200)
	if !state.Codex.Unlocked || !state.Codex.Ready || state.Codex.Plan != "plus" || state.Codex.Account == "" {
		t.Fatal("not ready")
	}
	f.call(t, f.owner, "tickets", newCodex, 200)
}

func (f *codexTest) preview(t *testing.T) string {
	t.Helper()
	view := f.call(t, f.owner, first+"preview", "{}", 200)
	if view.TicketID != "WNG-1" || view.Model != "test-model" || view.Base == "" || view.Instructions == "" || view.Account == "" || view.Approval == "" || view.ExpiresAt.Before(time.Now()) || !strings.Contains(view.Prompt, "Read this once.") {
		t.Fatal("incomplete preview")
	}
	return `{"approved":true,"approval":"` + view.Approval + `"}`
}

func TestCodexReview(t *testing.T) {
	f := withFixture(t)
	other := rand.Text() + rand.Text()
	locked := f.call(t, other, "state", "", 200)
	if !locked.Codex.Enabled || locked.Codex.Unlocked || locked.Codex.Ready || locked.Codex.Account != "" {
		t.Fatal("exposed account")
	}
	f.call(t, other, "codex/check", "{}", 403)
	f.call(t, other, "tickets", newCodex, 403)
	f.call(t, other, "codex/unlock", `{"code":"invalid"}`, 403)
	f.start(t)
	f.call(t, other, "codex/unlock", `{"code":"`+f.code+`"}`, 403)
	f.call(t, other, first+"preview", "{}", 403)
	f.call(t, f.owner, first+"run", "{}", 409)
	consent := f.preview(t)
	f.call(t, other, first+"run", consent, 403)
	if _, err := os.Stat(filepath.Join(f.app.codex.cli.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("sent text before approval")
	}
	review := f.call(t, f.owner, first+"run", consent, 200).Tickets[0]
	if review.Status != "review" || !strings.Contains(review.Log, "Codex") || !strings.Contains(review.Patch, "+Brief text.") || strings.Contains(review.Patch, "Read this once.") {
		t.Fatal("missing generated review", review.Status)
	}
	f.call(t, f.owner, first+"run", consent, 409)
	body := `{"commit":"` + review.Commit + `"}`
	f.call(t, other, first+"accept", body, 403)
	if got := f.call(t, f.owner, first+"accept", body, 200); got.Tickets[0].Status != "accepted" {
		t.Fatal("acceptance failed")
	}
	if got, err := git(t.Context(), f.app.repo, "show", review.Commit+":docs/tasks/WNG-1.md"); err != nil || got != "Brief text." {
		t.Fatal("wrong generated file")
	}
	if head, err := git(t.Context(), f.app.repo, "rev-parse", "HEAD"); err != nil || head != review.Base {
		t.Fatal("checkout changed")
	}
	review.Provider = "demo"
	if review.verify(t.Context(), f.app.repo, true) == nil {
		t.Fatal("mislabelled generated text")
	}
	data := f.app.root.Name()
	f.server.Close()
	f.app.close()
	reopened, err := openApp(f.app.repo, data)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.close()
	if reopened.tickets[0].Status != "accepted" || reopened.tickets[0].Commit != review.Commit || reopened.codex.status.Enabled {
		t.Fatal("lost review or re-enabled Codex")
	}
}

func TestCodexConsent(t *testing.T) {
	f := withFixture(t)
	f.start(t)
	f.call(t, f.owner, "tickets", newCodex, 200)
	f.call(t, f.owner, "tickets/WNG-2/run", f.preview(t), 409)
	consent := f.preview(t)
	f.call(t, f.owner, first+"run", strings.Replace(consent, "true", "false", 1), 409)
	f.call(t, f.owner, first+"run", consent, 409)
	consent = f.preview(t)
	f.app.worker.Lock()
	f.app.codex.pending.expires = time.Now().Add(-time.Minute)
	f.app.worker.Unlock()
	f.call(t, f.owner, first+"run", consent, 409)
	consent = f.preview(t)
	if _, err := git(t.Context(), f.app.repo, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-qm", "advance"); err != nil {
		t.Fatal(err)
	}
	f.call(t, f.owner, first+"run", consent, 409)
	consent = f.preview(t)
	f.mode(t, "changed")
	state := f.call(t, f.owner, first+"run", consent, 200)
	if state.Tickets[0].Status != "failed" {
		t.Fatal("accepted account change")
	}
	f.call(t, f.owner, first+"run", consent, 409)
	if _, err := os.Stat(filepath.Join(f.app.codex.cli.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("sent text with invalid consent")
	}
	f.mode(t, "login")
	if f.call(t, f.owner, "codex/check", "{}", 200).Codex.Ready {
		t.Fatal("signed out")
	}
	f.call(t, f.owner, "tickets", newCodex, 409)
	f.mode(t, "api")
	if f.call(t, f.owner, "codex/check", "{}", 200).Codex.Ready {
		t.Fatal("billing changed")
	}
}

func TestCodexCancel(t *testing.T) {
	f := withFixture(t)
	f.start(t)
	exerciseCancel(t, f, "")
}
func exerciseCancel(t *testing.T, f *codexTest, retryMode string) {
	t.Helper()
	consent := f.preview(t)
	f.mode(t, "hang")
	req := f.request(t, f.owner, first+"run", consent)
	type result struct {
		r   *http.Response
		err error
	}
	done := make(chan result, 1)
	go func() { r, err := f.server.Client().Do(req); done <- result{r, err} }()
	until := time.Now().Add(8 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(f.app.codex.cli.Home, "called")); err == nil {
			break
		}
		if time.Now().After(until) {
			t.Fatal("request never arrived")
		}
		time.Sleep(10 * time.Millisecond)
	}
	state := f.call(t, f.owner, "state", "", 200).Tickets[0]
	if state.Status != "running" || state.RunID == "" {
		t.Fatal("no active request")
	}
	if f.call(t, "", "state", "", 200).Tickets[0].RunID != "" {
		t.Fatal("exposed active run to locked session")
	}
	body := `{"runID":"` + state.RunID + `"}`
	f.call(t, "", first+"cancel", body, 403)
	f.call(t, f.owner, first+"cancel", `{"runID":"previous"}`, 409)
	f.call(t, f.owner, first+"cancel", body, 200)
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		failed := f.read(t, got.r, 200).Tickets[0]
		if failed.Status != "failed" || failed.Commit != "" || failed.RunID != "" || !strings.Contains(failed.Log, "Stopped") {
			t.Fatal("incorrect cancellation")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not stop")
	}
	f.call(t, f.owner, first+"run", consent, 409)
	f.mode(t, "private")
	if failed := f.call(t, f.owner, first+"run", f.preview(t), 200); failed.Tickets[0].Status != "failed" {
		t.Fatal("unexpected result")
	}
	f.mode(t, retryMode)
	if retry := f.call(t, f.owner, first+"run", f.preview(t), 200); retry.Tickets[0].Status != "review" {
		t.Fatal("retry failed")
	}
}

func TestCodexProfileBoundaries(t *testing.T) {
	f := withFixture(t)
	cli := f.app.codex.cli
	for _, home := range []string{filepath.Join(f.app.repo, "profile"), filepath.Join(f.app.root.Name(), "profile"), t.TempDir()} {
		if err := f.app.configure(providers.Codex{Binary: cli.Binary, Home: home}); err == nil {
			t.Fatal("accepted unsafe profile")
		}
	}
	f.app.mu.Lock()
	f.app.codex.expires = time.Now().Add(-time.Minute)
	f.app.mu.Unlock()
	f.call(t, f.owner, "codex/unlock", `{"code":"`+f.code+`"}`, 403)
}

func TestCodexInterruptedRun(t *testing.T) {
	repo, data := repository(t), t.TempDir()
	a, err := openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.save([]ticket{{ID: "WNG-1", Provider: "codex", Title: "Draft", Status: "running", RunID: "previous"}}); err != nil {
		t.Fatal(err)
	}
	a.close()
	a, err = openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	item := a.tickets[0]
	if item.Status != "failed" || item.RunID != "" || !strings.Contains(item.Log, "usage") {
		t.Fatal("interrupted request was not recoverable")
	}
	if post(a, "/api/"+first+"run", "{}").Code != 403 {
		t.Fatal("attempted to resume a paid request without a new session")
	}
}
