package main

import (
	"context"
	"net/http"
	"slices"
	"time"
)

type briefReview struct {
	Action      string `json:"action"`
	ParentID    string `json:"parentID"`
	Revision    string `json:"revision"`
	TicketID    string `json:"ticketID"`
	RunID       string `json:"runID"`
	Approved    bool   `json:"approved"`
	Commit      string `json:"commit"`
	PatchDigest string `json:"patchDigest"`
}

// Called under workspace.mu then app.mu, before and after Git verification.
// The project link alone does not prove this is a local brief from this run.
func (a *app) reviewableBrief(id string, in briefReview) (int, ticket) {
	ws := &a.workspace
	data := ws.data
	if in.Revision == "" || in.RunID == "" || !a.sameFolders() || !a.sameSnapshot(ws.path, ws.last) || !a.sameSnapshot("state.json", a.last) || data.planRevisions(data.agentRevisions())[in.ParentID] != in.Revision {
		return -1, ticket{}
	}
	idx := data.reviewIndex()
	item := idx.items[id]
	if item.ID == "" || item.Status == "done" || idx.items[in.ParentID].Status == "done" || !slices.ContainsFunc(data.Plans, func(p ticketPlan) bool {
		return p.ParentID == in.ParentID && slices.ContainsFunc(p.Tasks, func(link planLink) bool {
			return link.ItemID == id && !slices.ContainsFunc(link.DependsOn, func(dep string) bool { return idx.items[dep].Status != "done" })
		})
	}) {
		return -1, ticket{}
	}
	for i, t := range a.tickets {
		if t.ID == in.TicketID && t.LocalRunID == in.RunID && t.Provider == "demo" && !t.Edit && t.Handoff == nil && t.Status == "review" &&
			t.Origin != nil && *t.Origin == idx.origin(item, t) && t.Title == item.Title && t.Description == item.Description {
			return i, t
		}
	}
	return -1, ticket{}
}

func (a *app) goalReview(w http.ResponseWriter, r *http.Request) {
	var in briefReview
	if !a.decode(w, r, &in) {
		return
	}
	if !a.worker.TryRLock() {
		problem(w, 409, "Another Git operation is in progress. Try again when it finishes.")
		return
	}
	defer a.worker.RUnlock()
	id := r.PathValue("id")
	a.workspace.mu.Lock()
	a.mu.RLock()
	i, t := a.reviewableBrief(id, in)
	a.mu.RUnlock()
	a.workspace.mu.Unlock()
	const stale = "The goal or brief changed. Refresh Goals and review the current result."
	inspect := in.Action == "inspect" && !in.Approved && in.Commit == "" && in.PatchDigest == ""
	accept := in.Action == "accept" && in.Approved && in.Commit != "" && in.Commit == t.Commit && in.PatchDigest == patchHash(t.Patch)
	if i < 0 || (!inspect && !accept) {
		problem(w, 409, stale)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	if err := t.verify(ctx, a.repo, true); err != nil {
		problem(w, 409, "Cannot verify this brief. Check the local branch and refresh Goals.")
		return
	}
	a.workspace.mu.Lock()
	a.mu.Lock()
	j, current := a.reviewableBrief(id, in)
	valid := i == j && current == t
	var err error
	if valid && accept {
		t.Status = "accepted"
		err = a.replaceLocked(i, t)
	}
	a.mu.Unlock()
	a.workspace.mu.Unlock()
	switch {
	case !valid:
		problem(w, 409, stale)
	case err != nil:
		problem(w, 500, "Cannot save this decision. Check the data folder and refresh Goals.")
	case inspect:
		writeJSON(w, 200, map[string]string{"workspaceID": a.workspaceID, "itemID": id, "ticketID": t.ID, "runID": t.LocalRunID, "base": t.Base, "commit": t.Commit, "patch": t.Patch, "patchDigest": patchHash(t.Patch)})
	default:
		a.workspaceState(w, r)
	}
}
