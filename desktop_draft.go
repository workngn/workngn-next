package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"os"
	"slices"

	"github.com/workngn/workngn-next/internal/publish"
)

var errPublishing = errors.New("Finish the GitHub draft review before saving another Git ticket.")
var errDraftContext = errors.New("Open the accepted ticket in this Mac checkout and start a new draft review.")

// Backend only. The native owner must select and verify the destination,
// GitHub CLI and profile. These fields must never be decoded from a web request.
type draftSelection struct {
	workspaceID, ticketID, commit string
	repository, base, gh, profile string
}

func (a *app) desktopDraft(ctx context.Context, key string, selection draftSelection, confirm func(context.Context, publish.Preview) bool) (publish.Receipt, error) {
	return a.reserveDraft(key, selection, func(owner publish.Owner, state os.FileInfo) (publish.Receipt, error) {
		return owner.DesktopDraft(ctx, a.dir, state, confirm)
	})
}

// Call under mu. The saved typed ticket decides eligibility, independently
// of any WebKit fields, rendered preview text or chosen destination.
func (a *app) draftEligible(key string, s draftSelection) bool {
	digest := sha256.Sum256([]byte(key))
	if !a.desktop || a.repo == "" || s.workspaceID != a.workspaceID || len(key) != 64 || subtle.ConstantTimeCompare(a.handoffKey[:], digest[:]) != 1 {
		return false
	}
	return a.sameFolders() && a.sameSnapshot("state.json", a.last) && s.commit != "" && slices.ContainsFunc(a.tickets, func(t ticket) bool {
		return t.Files == nil && t.ID == s.ticketID && t.Status == "accepted" && t.Commit == s.commit
	})
}

func (a *app) inspectDraft(key string, s draftSelection) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return !a.publishing && a.draftEligible(key, s)
}

func (a *app) reserveDraft(key string, s draftSelection, run func(publish.Owner, os.FileInfo) (publish.Receipt, error)) (publish.Receipt, error) {
	if !a.worker.TryLock() {
		return publish.Receipt{}, errPublishing
	}
	defer a.worker.Unlock()
	a.mu.Lock()
	if !a.draftEligible(key, s) {
		a.mu.Unlock()
		return publish.Receipt{}, errDraftContext
	}
	a.publishing = true
	state := a.last
	a.mu.Unlock()
	defer func() { a.mu.Lock(); a.publishing = false; a.mu.Unlock() }()
	owner := publish.Owner{TicketID: s.ticketID, Commit: s.commit, Data: a.root.Name(), Publisher: publish.Publisher{
		Checkout: a.repo, Git: "/usr/bin/git", GH: s.gh, GHConfigDir: s.profile, Repository: s.repository, Base: s.base,
	}}
	return run(owner, state)
}
