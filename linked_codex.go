package main

import (
	"net/http"

	"github.com/workngn/workngn-next/internal/runner"
)

// The native owner selects tracked files. This only binds local Git
// history. Sending them still requires a new preview and approval.
func (a *app) selectLinkedEdit(w http.ResponseWriter, r *http.Request) {
	if !a.requireOwner(w, r) {
		return
	}
	var in struct {
		Approved bool     `json:"approved"`
		ItemID   string   `json:"itemID"`
		Base     string   `json:"base"`
		Path     *string  `json:"path"`
		Paths    []string `json:"paths"`
	}
	i, t, ok := a.action(w, r, &in, "backlog")
	if !ok {
		return
	}
	defer a.worker.Unlock()
	if !a.allowRequest(w) {
		return
	}
	if !in.Approved || t.Origin == nil || t.Origin.ItemID != in.ItemID || t.Provider != "demo" || t.LocalRunID != "" || t.RunID != "" || t.Base != "" || t.Commit != "" || t.Log != "" || t.Patch != "" || !a.codex.unchanged() {
		problem(w, 409, "Choose an unstarted project review in a connected Mac Git window.")
		return
	}
	sources, err := selectEdit(r.Context(), a.repo, in.Path, in.Paths)
	if err != nil {
		problem(w, 400, "Choose 1–4 tracked, non-sensitive UTF-8 source files of up to 32 KiB combined.")
		return
	}
	if len(sources) == 0 || in.Base != sources[0].Base || !a.bindLinkedEdit(i, t, sources) {
		problem(w, 409, "Check the checkout revision, connection and original project ticket. Refresh before choosing a file again.")
		return
	}
	if p := a.filePreview; p != nil && p.ticket.ID == t.ID {
		a.filePreview = nil
	}
	a.state(w, r)
}

// Check the saved project text while holding workspace.mu. Other edits,
// such as reassignment, remain independent of the Git review.
func (a *app) currentLinkedEdit(t ticket) bool {
	ws := &a.workspace
	idx := ws.data.reviewIndex()
	item, ok := idx.items[t.Origin.ItemID]
	return ok && item.Status != "done" && !idx.view(t).Stale && a.sameSnapshot(ws.path, ws.last)
}

// Serialize the last context check with marking the ticket running. Release
// the workspace lock before any provider interaction.
func (a *app) checkLinkedEdit(w http.ResponseWriter, t ticket, apply func() bool) bool {
	if t.Origin != nil {
		a.workspace.mu.Lock()
		defer a.workspace.mu.Unlock()
		if !a.currentLinkedEdit(t) {
			problem(w, 409, "The project ticket changed or closed. Check its saved text and status before previewing again.")
			return false
		}
	}
	return apply == nil || apply()
}

func (a *app) bindLinkedEdit(i int, t ticket, sources []runner.Source) bool {
	ws := &a.workspace
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if !a.currentLinkedEdit(t) {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.codex.stopping || !a.codex.status.Ready || a.tickets[i] != t {
		return false
	}
	t.Provider = "codex"
	t.bindSources(sources)
	return a.replaceLocked(i, t) == nil
}

func (a *app) shareLinkedEdit(w http.ResponseWriter, r *http.Request) {
	if !a.requireOwner(w, r) {
		return
	}
	var in struct {
		Approved    bool   `json:"approved"`
		Summary     string `json:"summary"`
		Commit      string `json:"commit"`
		PatchDigest string `json:"patchDigest"`
	}
	_, t, ok := a.action(w, r, &in, "accepted")
	if !ok {
		return
	}
	defer a.worker.Unlock()
	if !in.Approved || !t.Edit || t.RevisedBy != "" || a.shareReview(r.Context(), t, in.Summary, in.Commit, in.PatchDigest) != nil {
		problem(w, 409, "Check the latest accepted review and original thread before sharing.")
		return
	}
	a.state(w, r)
}
