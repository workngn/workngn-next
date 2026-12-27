package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Each transition writes one snapshot. Creation stores the origin on the Git
// ticket. Sharing writes the reply and its receipt together in workspace.json.
type reviewOrigin struct {
	ItemID string `json:"itemID"`
	Digest string `json:"digest"`
}

type reviewShare struct {
	TicketID string `json:"ticketID"`
	ReplyID  string `json:"replyID"`
	Digest   string `json:"digest"`
}

// This is the whole disclosure, including for private file handoffs.
type linkedReview struct {
	Worker    string `json:"worker,omitempty"`
	RunID     string `json:"runID,omitempty"`
	Edit      bool   `json:"edit,omitempty"`
	ItemID    string `json:"itemID"`
	TicketID  string `json:"ticketID"`
	Status    string `json:"status"`
	Handoff   bool   `json:"handoff"`
	Closed    bool   `json:"closed,omitempty"`
	Stale     bool   `json:"stale"`
	ChannelID string `json:"channelID,omitempty"`
	MessageID string `json:"messageID,omitempty"`
	ThreadID  string `json:"threadID,omitempty"`
	Summary   string `json:"summary,omitempty"`
	ReplyID   string `json:"replyID,omitempty"`
}

type reviewIndex struct {
	items    map[string]workItem
	messages map[string]message
	shares   map[string]reviewShare
}

func (w workspaceData) reviewIndex() reviewIndex {
	idx := reviewIndex{map[string]workItem{}, map[string]message{}, map[string]reviewShare{}}
	for _, item := range w.Items {
		idx.items[item.ID] = item
	}
	for _, m := range w.Messages {
		idx.messages[m.ID] = m
	}
	for _, share := range w.ReviewShares {
		idx.shares[share.TicketID] = share
	}
	return idx
}

func reviewDigest(parts ...any) string {
	b, _ := json.Marshal(parts)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// Bind the original conversation and copied text. Assignment, priority and
// project status remain independent of the review.
func (idx reviewIndex) origin(item workItem, t ticket) reviewOrigin {
	m := idx.messages[item.MessageID]
	return reviewOrigin{item.ID, reviewDigest(item.ID, item.ProjectID, t.ID, t.Title, t.Description, m, idx.messages[threadRoot(m)])}
}

func (t ticket) summary() string {
	return "Project ticket " + t.Origin.ItemID + " · Git review " + t.ID + " accepted locally. No merge or push."
}

func (idx reviewIndex) view(t ticket) *linkedReview {
	if t.Origin == nil {
		return nil
	}
	item := idx.items[t.Origin.ItemID]
	m := idx.messages[item.MessageID]
	v := &linkedReview{ItemID: t.Origin.ItemID, TicketID: t.ID, Status: t.Status, Handoff: t.Handoff != nil, Edit: t.Edit, MessageID: m.ID, ChannelID: m.ChannelID, ThreadID: threadRoot(m),
		Closed: item.Status == "done", Stale: item.Title != t.Title || item.Description != t.Description, ReplyID: idx.shares[t.ID].ReplyID}
	if t.Status == "accepted" && m.ID != "" && !v.Stale && v.ReplyID == "" {
		v.Summary = t.summary()
	}
	return v
}

var errReviewLink = errors.New("cannot verify the project review links. Restore matching checkout and workspace data")

func (a *app) validateReviewLinks() error {
	data := a.workspace.data
	idx := data.reviewIndex()
	seen := map[string]bool{}
	count := 0
	// A revision inherits the first ticket's immutable project binding. The
	// Git loader has already checked every parent and child in this chain.
	roots := map[string]string{}
	for _, t := range a.tickets {
		root := t.ID
		if t.RevisionOf != "" {
			root = roots[t.RevisionOf]
		}
		roots[t.ID] = root
		if t.Origin == nil {
			continue
		}
		item, ok := idx.items[t.Origin.ItemID]
		original := t
		original.ID = root
		validSource := t.Provider == "demo" && !t.Edit || t.Provider == "codex" && t.Edit
		if !ok || !validSource || seen[item.ID] || t.RevisedBy != "" || *t.Origin != idx.origin(item, original) {
			return errReviewLink
		}
		seen[item.ID] = true
		if s, ok := idx.shares[t.ID]; ok {
			reply := idx.messages[s.ReplyID]
			source := idx.messages[item.MessageID]
			if source.ID == "" || t.Status != "accepted" || s.Digest != reviewDigest(t.Origin, t.Commit, reply) || reply.ChannelID != source.ChannelID || reply.ParentID != threadRoot(source) || reply.Body != t.summary() {
				return errReviewLink
			}
			count++
		}
	}
	if count != len(data.ReviewShares) {
		return errReviewLink
	}
	return nil
}

func (a *app) workspaceReviews(data workspaceData) ([]linkedReview, int, string) {
	if a.repo == "" {
		return nil, 0, ""
	}
	idx := data.reviewIndex()
	reviews := []linkedReview{}
	a.mu.RLock()
	defer a.mu.RUnlock()
	// Only disclose what the locked Git view already shows. Never copy
	// owner readiness, request counts or private ticket content here.
	checkout := ""
	if a.desktop {
		checkout = "offline"
		if a.codex.status.Enabled {
			checkout = "enabled"
		}
	}
	for _, t := range a.tickets {
		if a.desktop && t.Status == "running" {
			checkout = "busy"
		}
		if v := idx.view(t); v != nil {
			if t.Provider == "demo" && t.Handoff == nil && !t.Edit {
				v.Worker, v.RunID = t.AgentID, t.LocalRunID
			}
			if t.Edit {
				v.Summary = ""
			}
			reviews = append(reviews, *v)
		}
	}
	active := 0
	for _, job := range a.localJobs {
		if job != nil {
			active++
		}
	}
	return reviews, active, checkout
}

func (a *app) projectReview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action       string    `json:"action"`
		ExpectedItem *workItem `json:"expectedItem"`
		TicketID     string    `json:"ticketID"`
		Approved     bool      `json:"approved"`
		Summary      string    `json:"summary"`
	}
	if !a.decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	switch in.Action {
	case "create":
		if in.ExpectedItem == nil || in.ExpectedItem.ID != id || in.Approved || in.Summary != "" || in.TicketID != "" {
			problem(w, 400, "Review the project ticket before creating a Git ticket.")
			return
		}
		created, err := a.createLinkedTicket(*in.ExpectedItem)
		if err != nil {
			problem(w, 409, err.Error())
			return
		}
		w.Header().Set("X-Created-ID", created)
	case "share":
		a.mu.RLock()
		i := slices.IndexFunc(a.tickets, func(t ticket) bool { return t.ID == in.TicketID })
		var t ticket
		if i >= 0 {
			t = a.tickets[i]
		}
		a.mu.RUnlock()
		if t.Handoff != nil || t.Edit {
			problem(w, 403, "Share a private file review from the Mac Git window.")
			return
		}
		if t.Origin == nil || t.Origin.ItemID != id || !in.Approved || in.ExpectedItem != nil || a.shareReview(r.Context(), t, in.Summary, "", "") != nil {
			problem(w, 409, "Check the accepted review and original thread before sharing.")
			return
		}
	default:
		problem(w, 400, "Choose a project review action.")
		return
	}
	a.workspaceState(w, r)
}

func (a *app) createLinkedTicket(expected workItem) (string, error) {
	// Lock the workspace first, as in the personal task path.
	ws := &a.workspace
	ws.mu.Lock()
	defer ws.mu.Unlock()
	idx := ws.data.reviewIndex()
	item, ok := idx.items[expected.ID]
	if !ok || item != expected || item.Status == "done" {
		return "", errors.New("Refresh and choose an open project ticket.")
	}
	if strings.ContainsAny(item.Title, "\u2028\u2029") {
		return "", errors.New("Use a single-line title for the Git ticket.")
	}
	if len(item.Description) > 32<<10 {
		return "", errors.New("Shorten the description to 32 KiB before creating a Git ticket.")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.sameSnapshot(ws.path, ws.last) || !a.sameSnapshot("state.json", a.last) {
		return "", errReviewLink
	}
	for _, t := range a.tickets {
		if t.Origin != nil && t.Origin.ItemID == item.ID {
			return t.ID, nil
		}
	}
	t := ticket{ID: ticketID(len(a.tickets)), Title: item.Title, Description: item.Description, Status: "backlog", Provider: "demo"}
	origin := idx.origin(item, t)
	t.Origin = &origin
	if err := a.save(append(slices.Clip(a.tickets), t)); err != nil {
		if err == errPublishing {
			return "", err
		}
		return "", errors.New("Could not confirm the new Git ticket. Refresh before trying again.")
	}
	return t.ID, nil
}

func (a *app) shareReview(ctx context.Context, t ticket, summary, commit, patchDigest string) error {
	if t.Origin == nil || t.Status != "accepted" || summary != t.summary() {
		return errReviewLink
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if t.Handoff != nil {
		if t.Commit != commit {
			return errReviewLink
		}
		patch, err := a.transfer(t).AcceptedPatch(ctx, t.Base, t.Blob, t.Commit, false)
		if err != nil || patchHash(patch) != patchDigest {
			return errReviewLink
		}
	} else if t.Edit {
		if t.Commit != commit {
			return errReviewLink
		}
		patch, err := t.editPatch(ctx, a.repo, false)
		if err != nil || patchHash(patch) != patchDigest {
			return errReviewLink
		}
	} else if t.verify(ctx, a.repo, false) != nil {
		return errReviewLink
	}

	// An accepted ticket is immutable. Serialize the duplicate check and the
	// write with all message edits so a lost response can be retried safely.
	ws := &a.workspace
	ws.mu.Lock()
	defer ws.mu.Unlock()
	a.mu.RLock()
	defer a.mu.RUnlock()
	if !a.sameSnapshot(ws.path, ws.last) || !a.sameSnapshot("state.json", a.last) {
		return errReviewLink
	}
	next := ws.data
	view := next.reviewIndex().view(t)
	if view.ReplyID != "" {
		return nil
	}
	if view.Summary != summary {
		return errReviewLink
	}
	reply := message{fmt.Sprintf("M-%d", len(next.Messages)+1), view.ChannelID, view.ThreadID, "me", summary, time.Now().UTC()}
	next.Messages = append(slices.Clip(next.Messages), reply)
	next.ReviewShares = append(slices.Clip(next.ReviewShares), reviewShare{t.ID, reply.ID, reviewDigest(t.Origin, t.Commit, reply)})
	if err := next.validate(); err != nil {
		return err
	}
	return a.replaceSnapshot(ws.path, &ws.last, workspaceFile{1, a.repo, next}, func() { ws.data = next })
}
