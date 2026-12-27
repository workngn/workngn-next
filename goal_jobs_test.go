package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const briefsPath = "/items/WNG-1/briefs"

func goalFixture(t *testing.T) *app {
	t.Helper()
	a, err := openApp(repository(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.close)
	createLinked(t, a)
	for _, name := range []string{"Writer", "Reviewer"} {
		workspaceRequest(t, a, "/agents", `{"name":"`+name+`","role":"Editor","instructions":"Private instructions","provider":"demo"}`, 200)
	}
	state := workspaceRequest(t, a, "", "", 200)
	raw, _ := json.Marshal(map[string]any{"approved": true, "expectedItem": state["items"].([]any)[0], "expectedAgents": state["agentRevisions"], "checklistID": "", "tasks": []any{
		map[string]any{"title": "Search scope", "assigneeID": "A-1", "dependsOn": []int{}},
		map[string]any{"title": "Runner restart", "assigneeID": "A-2", "dependsOn": []int{}},
		map[string]any{"title": "Release review", "assigneeID": "A-1", "dependsOn": []int{0, 1}},
	}})
	workspaceRequest(t, a, planPath, string(raw), 200)
	return a
}

func goalBody(t *testing.T, a *app, ids ...string) string {
	t.Helper()
	state := workspaceRequest(t, a, "", "", 200)
	jobs := []map[string]any{}
	for _, id := range ids {
		job := map[string]any{"approved": true, "itemID": id}
		for _, entry := range state["reviews"].([]any) {
			review := entry.(map[string]any)
			if review["itemID"] == id {
				job["ticketID"] = review["ticketID"]
				job["runID"] = review["runID"]
			}
		}
		jobs = append(jobs, job)
	}
	raw, _ := json.Marshal(map[string]any{"revision": state["planRevisions"].(map[string]any)["WNG-1"], "jobs": jobs})
	return string(raw)
}

func TestGoalBriefs(t *testing.T) {
	a := goalFixture(t)
	batch := goalBody(t, a, "WNG-2", "WNG-3")
	workspaceRequest(t, a, briefsPath, batch, 409)
	a.localJobLimit = 2
	workspaceRequest(t, a, briefsPath, strings.Replace(batch, "true", "false", 1), 400)
	workspaceRequest(t, a, briefsPath, goalBody(t, a, "WNG-2", "WNG-4"), 409)
	workspaceRequest(t, a, briefsPath, goalBody(t, a, "WNG-2", "WNG-2"), 409)
	if len(a.tickets) != 0 {
		t.Fatal("partial admission")
	}
	wait, release := pauseIndexes(t)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer release()
	wg.Go(func() {
		if resp := post(a, "/api/workspace"+briefsPath, batch); resp.Code != 200 {
			t.Error(resp.Code, resp.Body)
		}
	})
	wait(2)
	state := workspaceRequest(t, a, "", "", 200)
	if state["localJobLimit"] != float64(2) || state["localJobsActive"] != float64(2) {
		t.Fatal("missing slots")
	}
	reviews := state["reviews"].([]any)
	if len(reviews) != 2 {
		t.Fatal("missing reviews")
	}
	job := reviews[0].(map[string]any)
	if job["worker"] != "local-1" || job["status"] != "running" || job["runID"] == nil {
		t.Fatal(job)
	}
	workspaceRequest(t, a, briefsPath, batch, 409)
	interrupted, _ := os.ReadFile(filepath.Join(a.root.Name(), "state.json"))
	cancel := post(a, "/api/tickets/WNG-1/cancel", `{"runID":"`+job["runID"].(string)+`"}`)
	if cancel.Code != 200 {
		t.Fatal("cancel")
	}
	release()
	wg.Wait()
	if a.tickets[0].Status != "failed" || a.tickets[1].Status != "review" || strings.Contains(a.tickets[1].Patch, "Private instructions") {
		t.Fatal("cancellation or disclosure")
	}
	workspaceRequest(t, a, briefsPath, batch, 409)
	retry := goalBody(t, a, "WNG-2")
	workspaceRequest(t, a, briefsPath, retry, 200)
	workspaceRequest(t, a, briefsPath, retry, 409)
	if len(a.tickets) != 2 || a.tickets[0].Status != "review" || a.tickets[0].LocalRunID == job["runID"] || a.workspace.data.Items[1].Status != "backlog" {
		t.Fatal("retry")
	}
	restore := t.TempDir()
	data, err := os.ReadFile(filepath.Join(a.root.Name(), a.workspace.path))
	if err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string][]byte{"state.json": interrupted, a.workspace.path: data} {
		if err = os.WriteFile(filepath.Join(restore, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := openApp(a.repo, restore)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.close()
	for _, ticket := range reopened.tickets {
		if ticket.Status != "failed" || ticket.LocalRunID == "" {
			t.Fatal("auto resumed")
		}
	}
	workspaceRequest(t, reopened, briefsPath, goalBody(t, reopened, "WNG-2"), 200)
}

func TestGoalConflicts(t *testing.T) {
	a := goalFixture(t)
	prior := goalBody(t, a, "WNG-2")
	workspaceRequest(t, a, "/items/WNG-2", `{"priority":"high"}`, 200)
	workspaceRequest(t, a, briefsPath, prior, 409)
	workspaceRequest(t, a, "/items/WNG-2", `{"assigneeID":"me"}`, 200)
	workspaceRequest(t, a, briefsPath, goalBody(t, a, "WNG-2"), 409)
	workspaceRequest(t, a, "/agents/A-1", `{"name":"Writer","role":"Editor","instructions":"","provider":"codex"}`, 200)
	workspaceRequest(t, a, "/items/WNG-2", `{"assigneeID":"A-1"}`, 200)
	workspaceRequest(t, a, briefsPath, goalBody(t, a, "WNG-2"), 409)
	if len(a.tickets) != 0 {
		t.Fatal("dispatched provider")
	}
}
