package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/workngn/workngn-next/internal/runner"
)

func (a *app) revise(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Commit      string `json:"commit"`
		PatchDigest string `json:"patchDigest"`
		Feedback    string `json:"feedback"`
	}
	i, t, ok := a.action(w, r, &in, "review")
	if !ok {
		return
	}
	defer a.worker.Unlock()
	if !t.Edit || t.Provider != "codex" || t.RevisedBy != "" || in.Commit == "" || in.Commit != t.Commit {
		problem(w, 409, "Only the latest source review can be revised. Refresh the ticket.")
		return
	}
	text := strings.TrimSpace(in.Feedback)
	if !runner.ValidFeedback(text) {
		problem(w, 400, "Enter non-sensitive feedback of up to 4 KiB.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	patch, err := t.editPatch(ctx, a.repo, true)
	if err != nil || in.PatchDigest != fmt.Sprintf("%x", sha256.Sum256([]byte(patch))) {
		problem(w, 409, "The reviewed change no longer matches. Refresh the ticket.")
		return
	}
	proposed, err := t.proposed(ctx, a.repo)
	if err != nil {
		problem(w, 409, "The reviewed branch or project base changed.")
		return
	}
	// Update both links together, including tickets created during verification.
	a.mu.Lock()
	child := ticket{ID: ticketID(len(a.tickets)), Status: "backlog", Provider: t.Provider, Edit: true, Path: t.Path, Base: t.Base, Blob: t.Blob,
		Title: t.Title, Description: t.Description, RevisionOf: t.ID, PreviousCommit: t.Commit, Feedback: text}
	if t.Files == nil {
		child.PreviousBlob = proposed[0].Blob
	} else {
		files := slices.Clone(*t.Files)
		for i := range files {
			files[i].PreviousBlob = proposed[i].Blob
		}
		child.Files = &files
	}
	next := slices.Clone(a.tickets)
	// The project follows only the latest review. Move its link in the
	// same durable snapshot as both ends of the revision.
	child.Origin, next[i].Origin = t.Origin, nil
	next[i].RevisedBy = child.ID
	err = a.save(append(next, child))
	a.mu.Unlock()
	if err != nil {
		problem(w, 500, "Could not save the revision. Refresh before retrying.")
		return
	}
	a.codex.pending = nil
	w.Header().Set("X-Ticket-ID", child.ID)
	a.state(w, r)
}

// A revision sends the previous proposal. Its eventual diff still compares
// against the original checkout commit.
func (t ticket) requestSources(ctx context.Context, repo string, original []runner.Source) ([]runner.Source, error) {
	if t.RevisionOf == "" {
		return original, nil
	}
	previous := t
	previous.ID = t.RevisionOf
	previous.Commit = t.PreviousCommit
	sources, err := previous.proposed(ctx, repo)
	if err != nil {
		return nil, err
	}
	for i, s := range sources {
		blob := t.PreviousBlob
		if t.Files != nil {
			blob = (*t.Files)[i].PreviousBlob
		}
		if s.Blob != blob {
			return nil, errors.New("previous proposal changed")
		}
	}
	return sources, nil
}

func validRevisions(tickets []ticket) bool {
	seen := make(map[string]ticket)
	pending := 0
	for _, t := range tickets {
		if t.Files != nil && (!t.Edit || t.Handoff != nil || t.Path != "" || t.Blob != "" || t.PreviousBlob != "" || !runner.ValidFiles(*t.Files, t.Base, t.RevisionOf != "")) {
			return false
		}
		if t.RevisionOf == "" {
			if t.Feedback != "" || t.PreviousCommit != "" || t.PreviousBlob != "" {
				return false
			}
		} else {
			parent, ok := seen[t.RevisionOf]
			if !ok || parent.RevisedBy != t.ID || !t.Edit || !runner.ValidFeedback(t.Feedback) || t.PreviousCommit != parent.Commit || !t.sameSelection(parent) ||
				parent.Path != t.Path || parent.Base != t.Base || parent.Blob != t.Blob || parent.Title != t.Title || parent.Description != t.Description {
				return false
			}
			pending--
		}
		if t.RevisedBy != "" {
			if !t.Edit || t.Status != "review" {
				return false
			}
			pending++
		}
		seen[t.ID] = t
	}
	return pending == 0
}
