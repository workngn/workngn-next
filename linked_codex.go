package main

import (
	"net/http"

	"github.com/workngn/workngn-next/internal/runner"
)

// The native owner selects one tracked file. This only binds local Git
// history. Sending the file still requires a new preview and approval.
func (a *app) selectLinkedEdit(w http.ResponseWriter, r *http.Request) {
	if !a.requireOwner(w, r) {
		return
	}
	var in struct {
		Path string `json:"path"`
	}
	i, t, ok := a.action(w, r, &in, "backlog")
	if !ok {
		return
	}
	defer a.worker.Unlock()
	if t.Origin == nil || t.Provider != "demo" || t.LocalRunID != "" || t.RunID != "" || t.Base != "" || t.Commit != "" || t.Log != "" || t.Patch != "" || !a.codex.unchanged() {
		problem(w, 409, "Choose an unstarted project review in a connected Mac Git window.")
		return
	}
	source, err := runner.SelectSource(r.Context(), a.repo, in.Path)
	if err != nil {
		problem(w, 400, "Choose a tracked, non-sensitive UTF-8 source file of up to 32 KiB.")
		return
	}
	if !a.bindLinkedEdit(i, t, source) {
		problem(w, 409, "Check the connection and the original project ticket. Refresh before choosing a file again.")
		return
	}
	if p := a.filePreview; p != nil && p.ticket.ID == t.ID {
		a.filePreview = nil
	}
	a.state(w, r)
}

func (a *app) bindLinkedEdit(i int, t ticket, source runner.Source) bool {
	ws := &a.workspace
	ws.mu.Lock()
	defer ws.mu.Unlock()
	idx := ws.data.reviewIndex()
	item := idx.items[t.Origin.ItemID]
	if item.Status == "done" || idx.view(t).Stale {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.codex.stopping || !a.codex.status.Ready || a.tickets[i] != t || !a.sameSnapshot(ws.path, ws.last) {
		return false
	}
	t.Provider, t.Edit = "codex", true
	t.Path, t.Base, t.Blob = source.Path, source.Base, source.Blob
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
