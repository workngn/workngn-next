package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const goalReviewPath = "/items/WNG-2/brief-review"

func TestGoalReview(t *testing.T) {
	a := goalFixture(t)
	a.localJobLimit = 2
	state := workspaceRequest(t, a, briefsPath, goalBody(t, a, "WNG-2", "WNG-3"), 200)
	first := a.tickets[0]
	in := map[string]any{"action": "inspect", "parentID": "WNG-1", "revision": state["planRevisions"].(map[string]any)["WNG-1"], "ticketID": first.ID, "runID": first.LocalRunID}
	call := func(want int) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(in)
		return workspaceRequest(t, a, goalReviewPath, string(raw), want)
	}
	preview := call(200)
	if preview["patch"] != first.Patch || preview["commit"] != first.Commit || preview["base"] != first.Base || preview["patchDigest"] != patchHash(first.Patch) || preview["tickets"] != nil || preview["workspaceID"] != a.workspaceID {
		t.Fatal("missing or unrelated disclosure")
	}
	in["action"], in["approved"], in["commit"], in["patchDigest"] = "accept", true, first.Commit, preview["patchDigest"]
	for key, bad := range map[string]any{"ticketID": a.tickets[1].ID, "parentID": "WNG-3", "runID": "earlier", "approved": false, "commit": first.Base, "patchDigest": "other"} {
		saved := in[key]
		in[key] = bad
		call(409)
		in[key] = saved
	}
	updated := workspaceRequest(t, a, "/items/WNG-3", `{"priority":"high"}`, 200)
	call(409)
	in["revision"] = updated["planRevisions"].(map[string]any)["WNG-1"]
	if a.tickets[0] != first {
		t.Fatal("stale acceptance")
	}
	branch, err := git(t.Context(), a.repo, "branch", "--list", "--format=%(refname)", "workngn/WNG-1-*")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = git(t.Context(), a.repo, "update-ref", branch, first.Base, first.Commit); err != nil {
		t.Fatal(err)
	}
	call(409)
	if _, err = git(t.Context(), a.repo, "update-ref", branch, first.Commit, first.Base); err != nil {
		t.Fatal(err)
	}
	accepted := call(200)
	call(409)
	if a.tickets[0].Status != "accepted" || a.tickets[1].Status != "review" || a.workspace.data.Items[1].Status != "backlog" || len(state["messages"].([]any)) != len(accepted["messages"].([]any)) {
		t.Fatal("unrelated update")
	}
	restore := t.TempDir()
	for _, name := range []string{"state.json", a.workspace.path} {
		raw, err := os.ReadFile(filepath.Join(a.root.Name(), name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(restore, name), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	reopened, err := openApp(a.repo, restore)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.close()
	if reopened.tickets[0].Status != "accepted" || reopened.tickets[1].Status != "review" {
		t.Fatal("lost review status")
	}
}

func TestGoalReviewRejectsStaleLink(t *testing.T) {
	a := goalFixture(t)
	workspaceRequest(t, a, briefsPath, goalBody(t, a, "WNG-2"), 200)
	state := workspaceRequest(t, a, "/items/WNG-2", `{"title":"Different goal"}`, 200)
	first := a.tickets[0]
	raw, _ := json.Marshal(map[string]any{"action": "inspect", "parentID": "WNG-1", "revision": state["planRevisions"].(map[string]any)["WNG-1"], "ticketID": first.ID, "runID": first.LocalRunID})
	if workspaceRequest(t, a, goalReviewPath, string(raw), 409)["patch"] != nil {
		t.Fatal("stale disclosure")
	}
}
