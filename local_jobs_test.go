package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLocalJobDefault(t *testing.T) {
	a, err := openApp(repository(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	state := post(a, "/api/tickets", createBody)
	var view struct{ LocalJobLimit int }
	if json.Unmarshal(state.Body.Bytes(), &view) != nil || view.LocalJobLimit != 1 {
		t.Fatal("expected one built-in worker by default")
	}
	if post(a, "/api/tickets/WNG-1/run", `{"localJobLimit":2}`).Code != 400 {
		t.Fatal("browser changed limit")
	}
}

// Pause real Git after both the slot and the pinned base have been saved.
// This exercises cancellation of an actual subprocess without production delays.
func pauseIndexes(t *testing.T) (func(int), func()) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "git")
	script := `#!/bin/sh
set -eu
case " $* " in
  *" read-tree "*)
    printf '%s' "$GIT_INDEX_FILE" > "$0.index.$$"
    while [ ! -e "$0.release" ]; do /bin/sleep 0.05; done;;
esac
exec "$(cat "$0.real")" "$@"
`
	if err := os.WriteFile(wrapper+".real", []byte(real), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wrapper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	wait := func(n int) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			names, _ := filepath.Glob(wrapper + ".index.*")
			unique := map[string]bool{}
			for _, path := range names {
				raw, e := os.ReadFile(path)
				if e == nil && len(raw) > 0 {
					unique[filepath.Dir(string(raw))] = true
				}
			}
			if len(unique) == n {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("did not observe %d separate Git work directories", n)
	}
	return wait, func() {
		if err := os.WriteFile(wrapper+".release", nil, 0600); err != nil {
			t.Error(err)
		}
	}
}

func localView(t *testing.T, a *app) []ticket {
	t.Helper()
	w := httptest.NewRecorder()
	a.handler(host).ServeHTTP(w, httptest.NewRequest("GET", "http://"+host+"/api/state", nil))
	var state struct{ Tickets []ticket }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil {
		t.Fatal("cannot read jobs", w.Code)
	}
	return state.Tickets
}

func TestLocalJobs(t *testing.T) {
	for _, mode := range []string{"single", "both", "cancel", "restart"} {
		t.Run(mode, func(t *testing.T) {
			repo, data := repository(t), t.TempDir()
			write := func(name, content string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			readGit := func(args ...string) string {
				t.Helper()
				text, err := git(t.Context(), repo, args...)
				if err != nil {
					t.Fatal(err)
				}
				return text
			}
			base := readGit("rev-parse", "HEAD")
			write("notes", "staged")
			readGit("add", "notes")
			write("notes", "unstaged")
			write("scratch", "untracked")
			a, err := openApp(repo, data)
			if err != nil {
				t.Fatal(err)
			}
			defer a.close()
			if mode != "single" {
				a.localJobLimit = 2
			}
			check := func(path, body string, status int) {
				t.Helper()
				w := post(a, "/api/tickets"+path, body)
				if w.Code != status {
					t.Fatalf("%s: got %d want %d", path, w.Code, status)
				}
			}
			for range 3 {
				check("", createBody, 200)
			}
			wait, release := pauseIndexes(t)
			var wg sync.WaitGroup
			defer wg.Wait()
			defer release()
			run := func(id string) {
				wg.Go(func() {
					w := post(a, "/api/tickets/"+id+"/run", "{}")
					if w.Code != 200 {
						t.Error(id, w.Code, w.Body.String())
					}
				})
			}
			run("WNG-1")
			wait(1)
			check("/WNG-1/run", "{}", 409)
			if mode == "single" {
				check("/WNG-2/run", "{}", 409)
				return
			}
			run("WNG-2")
			wait(2)
			check("/WNG-3/run", "{}", 409)
			jobs := localView(t, a)
			first, second := jobs[0], jobs[1]
			if first.Status != "running" || second.Status != "running" || first.RunID == "" ||
				second.RunID == "" || first.RunID == second.RunID || first.Base != base ||
				second.Base != base || first.AgentID != "local-1" || second.AgentID != "local-2" {
				t.Fatal("jobs were not independently pinned")
			}
			if a.worker.TryLock() {
				a.worker.Unlock()
				t.Fatal("exclusive provider lease available during offline runs")
			}
			if mode == "restart" {
				raw, err := a.root.ReadFile("state.json")
				if err != nil {
					t.Fatal(err)
				}
				a.stopRuns(false)
				wg.Wait()
				check("/WNG-3/run", "{}", 409)
				restored := t.TempDir()
				if err := os.WriteFile(filepath.Join(restored, "state.json"), raw, 0600); err != nil {
					t.Fatal(err)
				}
				reopened, err := openApp(repo, restored)
				if err != nil {
					t.Fatal(err)
				}
				defer reopened.close()
				for i, item := range localView(t, reopened)[:2] {
					if item.Status != "failed" || item.Base != base || item.RunID != jobs[i].RunID || item.AgentID != jobs[i].AgentID {
						t.Fatal("lost interrupted job")
					}
				}
				if readGit("branch", "--list", "workngn/*") != "" {
					t.Fatal("interrupted jobs replayed")
				}
				return
			}
			cancel := `{"runID":"` + first.RunID + `"}`
			check("/WNG-2/cancel", cancel, 409)
			if mode == "cancel" {
				check("/WNG-1/cancel", cancel, 200)
			}
			release()
			wg.Wait()
			jobs = localView(t, a)
			if jobs[2].Status != "backlog" {
				t.Fatal("busy ticket was queued")
			}
			if mode == "both" {
				check("/WNG-1/accept", `{"commit":"`+jobs[1].Commit+`"}`, 409)
			}
			for i, item := range jobs[:2] {
				if mode == "cancel" && i == 0 {
					if item.Status != "failed" || item.Commit != "" || readGit("branch", "--list", "workngn/WNG-1-*") != "" {
						t.Fatal("cancelled job published")
					}
					continue
				}
				if item.Status != "review" || item.Base != base || readGit("rev-parse", item.Commit+"^") != base || readGit("diff", "--name-only", base, item.Commit) != "docs/tasks/"+item.ID+".md" {
					t.Fatal("incorrect proposal")
				}
				check("/"+item.ID+"/accept", `{"commit":"`+item.Commit+`"}`, 200)
			}
			if mode == "both" {
				if len(strings.Fields(readGit("branch", "--list", "workngn/*"))) != 2 || jobs[0].Commit == jobs[1].Commit {
					t.Fatal("branches not independent")
				}
				for i, item := range localView(t, a)[:2] {
					if item.Status != "accepted" || item.RunID != jobs[i].RunID || a.tickets[i].RunID != "" {
						t.Fatal("lost review identity")
					}
				}
			}
			if readGit("rev-parse", "HEAD") != base || readGit("show", ":notes") != "staged" {
				t.Fatal("checkout or index changed")
			}
			for name, want := range map[string]string{"notes": "unstaged", "scratch": "untracked"} {
				got, err := os.ReadFile(filepath.Join(repo, name))
				if err != nil || string(got) != want {
					t.Fatal("local changes lost")
				}
			}
		})
	}
}
