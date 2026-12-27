package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const host = "127.0.0.1:8787"
const createBody = `{"title":"Draft a task","provider":"demo"}`

func post(a *app, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "http://"+host+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	req.Header.Set("X-Workspace-ID", a.workspaceID)
	a.handler(host).ServeHTTP(w, req)
	return w
}

func TestLocalAccess(t *testing.T) {
	if err := serve("", "", "0.0.0.0:8787"); err == nil || !strings.Contains(err.Error(), "-listen") {
		t.Fatal("accepted public interface")
	}
	a, err := openApp(repository(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	for _, tc := range []struct {
		host, origin, site, kind string
		want                     int
	}{
		{"external.example:8787", "", "", "application/json", 403},
		{host, "http://external.example", "", "application/json", 403},
		{host, "null", "", "application/json", 403},
		{host, "http://127.0.0.1:1234", "same-site", "application/json", 403},
		{host, "", "cross-site", "application/json", 403},
		{host, "", "", "text/plain", 415},
		{host, "", "", "application/x-www-form-urlencoded", 415},
		{host, "", "", "", 415},
	} {
		req := httptest.NewRequest("POST", "http://"+tc.host+"/api/tickets", strings.NewReader(createBody))
		for k, v := range map[string]string{"Origin": tc.origin, "Sec-Fetch-Site": tc.site, "Content-Type": tc.kind} {
			if v != "" {
				req.Header.Set(k, v)
			}
		}
		w := httptest.NewRecorder()
		a.handler(host).ServeHTTP(w, req)
		if w.Code != tc.want || w.Header().Get("Access-Control-Allow-Origin") != "" || len(a.tickets) != 0 {
			t.Fatalf("unexpected response for %+v: %d", tc, w.Code)
		}
	}
	for _, body := range []string{"", "null", createBody + "{}", `{"title":" ","provider":"demo"}`, `{"title":"One","provider":"codex"}`, `{"title":"One","provider":"claude"}`, `{"title":"One","provider":"demo","status":"accepted"}`, strings.Repeat("a", 257<<10)} {
		if w := post(a, "/api/tickets", body); w.Code < 400 || len(a.tickets) != 0 {
			t.Fatal("accepted invalid ticket")
		}
	}
}

func TestReviewAndRetry(t *testing.T) {
	repo, data := repository(t), t.TempDir()
	a, err := openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	created := post(a, "/api/tickets", createBody)
	if created.Code != 200 || created.Header().Get("X-Ticket-ID") != "WNG-1" {
		t.Fatal(created.Code, created.Body)
	}
	const run = "/api/tickets/WNG-1/run"
	const accept = "/api/tickets/WNG-1/accept"
	if post(a, accept, "{}").Code != 409 || post(a, "/api/tickets/WNG-2/run", "{}").Code != 404 {
		t.Fatal("invalid transition")
	}
	// A local file prevents the demo from creating its task directory.
	if err := os.WriteFile(filepath.Join(repo, "docs"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if w := post(a, run, "{}"); w.Code != 200 || a.tickets[0].Status != "failed" || a.tickets[0].Log == "" {
		t.Fatal(w.Body)
	}
	if err := os.Remove(filepath.Join(repo, "docs")); err != nil {
		t.Fatal(err)
	}
	if w := post(a, run, "{}"); w.Code != 200 || a.tickets[0].Status != "review" {
		t.Fatal(w.Body)
	}
	for _, body := range []string{"{}", `{"commit":"old"}`, `{"commit":"` + a.tickets[0].Base + `"}`} {
		if w := post(a, accept, body); w.Code != 409 || a.tickets[0].Status != "review" {
			t.Fatal("accepted stale approval", w.Body)
		}
	}
	if post(a, run, "{}").Code != 409 {
		t.Fatal("ran twice")
	}
	item := a.tickets[0]
	item.Patch = "unrelated content"
	if err := a.save([]ticket{item}); err != nil {
		t.Fatal(err)
	}
	if post(a, accept, `{"commit":"`+item.Commit+`"}`).Code != 409 {
		t.Fatal("accepted a changed patch")
	}
	a.close()
	if opened, err := openApp(repo, data); err == nil {
		opened.close()
		t.Fatal("loaded a changed patch")
	}
}

func TestDataIsolationAndRecovery(t *testing.T) {
	repo, data := repository(t), t.TempDir()
	link := filepath.Join(t.TempDir(), "checkout")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	for _, inside := range []string{repo, filepath.Join(repo, "data"), filepath.Join(link, "data")} {
		if a, err := openApp(repo, inside); err == nil {
			a.close()
			t.Fatal("allowed data in checkout")
		}
	}
	if _, err := os.Stat(filepath.Join(repo, "data")); !os.IsNotExist(err) {
		t.Fatal("created checkout files")
	}
	a, err := openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	if other, err := openApp(repo, data); err == nil {
		other.close()
		t.Fatal("concurrent writer")
	}
	if err := a.save([]ticket{{ID: "WNG-1", Title: "Draft", Status: "running", Provider: "demo"}}); err != nil {
		t.Fatal(err)
	}
	a.close()
	if other, err := openApp(repository(t), data); err == nil {
		other.close()
		t.Fatal("cross-project state")
	}
	a, err = openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	if a.tickets[0].Status != "failed" || !strings.Contains(a.tickets[0].Log, "stopped") {
		t.Fatal("interruption not recovered")
	}
	a.close()
	name := filepath.Join(data, "state.json")
	if info, err := os.Stat(name); err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal("state file not private")
	}
	if err := os.WriteFile(name, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if a, err := openApp(repo, data); err == nil {
		a.close()
		t.Fatal("invalid state silently reset")
	}
	if b, err := os.ReadFile(name); err != nil || string(b) != "broken" {
		t.Fatal("overwrote damaged state")
	}
}

func TestConcurrentRequests(t *testing.T) {
	repo, data := repository(t), t.TempDir()
	a, err := openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			w := post(a, "/api/tickets", createBody)
			var state struct{ Tickets []ticket }
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil || len(state.Tickets) == 0 {
				t.Error(w.Code, w.Body)
			}
		})
	}
	wg.Wait()
	for range 3 {
		wg.Go(func() {
			if code := post(a, "/api/tickets/WNG-1/run", "{}").Code; code != 200 && code != 409 {
				t.Error(code)
			}
		})
	}
	wg.Wait()
	a.close()
	a, err = openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	if len(a.tickets) != 4 || a.tickets[0].Status != "review" {
		t.Fatal("lost an update")
	}
	if branches, err := git(t.Context(), repo, "branch", "--list", "workngn/*"); err != nil || len(strings.Fields(branches)) != 1 {
		t.Fatal("expected one branch", branches, err)
	}
}

func TestWorkspaceAfterRestart(t *testing.T) {
	repo, data := repository(t), t.TempDir()
	a, err := openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	if w := post(a, "/api/tickets", createBody); w.Code != 200 {
		t.Fatal(w.Code)
	}
	previous := a.workspaceID
	a.close()
	a, err = openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	for _, id := range []string{"", previous} {
		for path, body := range map[string]string{"/api/tickets": createBody, "/api/tickets/WNG-1/run": "{}", "/api/tickets/WNG-1/accept": "{}"} {
			req := httptest.NewRequest("POST", "http://"+host+path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			if id != "" {
				req.Header.Set("X-Workspace-ID", id)
			}
			w := httptest.NewRecorder()
			a.handler(host).ServeHTTP(w, req)
			if w.Code != 409 || !strings.Contains(w.Body.String(), "Reload") {
				t.Fatal(path, "accepted a stale tab", w.Code)
			}
		}
	}
	if len(a.tickets) != 1 || a.tickets[0].Status != "backlog" {
		t.Fatal("stale tab changed data")
	}
}

func TestReplacedFolders(t *testing.T) {
	for _, target := range []string{"checkout", "git", "data", "history"} {
		t.Run(target, func(t *testing.T) {
			repo, data := repository(t), t.TempDir()
			a, err := openApp(repo, data)
			if err != nil {
				t.Fatal(err)
			}
			defer a.close()
			name := map[string]string{"checkout": repo, "git": filepath.Join(repo, ".git"), "data": data, "history": filepath.Join(data, "state.json")}[target]
			if err := os.Rename(name, filepath.Join(t.TempDir(), "original")); err != nil {
				t.Fatal(err)
			}
			if target != "history" {
				if err := os.Mkdir(name, 0700); err != nil {
					t.Fatal(err)
				}
			}
			state := filepath.Join(data, "state.json")
			if err := os.WriteFile(state, []byte("restored"), 0600); err != nil {
				t.Fatal(err)
			}
			if w := post(a, "/api/tickets", createBody); w.Code < 400 || len(a.tickets) != 0 {
				t.Fatal("wrote after replacement")
			}
			if b, err := os.ReadFile(state); err != nil || string(b) != "restored" {
				t.Fatal("overwrote restored data")
			}
		})
	}
}
