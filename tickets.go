package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/workngn/workngn-next/internal/runner"
)

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// An HTML form cannot submit application/json. We also check the origin on all
// requests and never grant cross-origin preflights.
func (a *app) decode(w http.ResponseWriter, r *http.Request, target any) bool {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
		problem(w, http.StatusUnsupportedMediaType, "Send JSON with Content-Type application/json.")
		return false
	}
	if ids := r.Header.Values("X-Workspace-ID"); len(ids) != 1 || ids[0] != a.workspaceID {
		problem(w, http.StatusConflict, "Workngn restarted or changed projects. Reload the page before continuing.")
		return false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		problem(w, http.StatusRequestEntityTooLarge, "The request could not be read or was too large.")
		return false
	}
	raw = bytes.TrimSpace(raw)
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if len(raw) == 0 || raw[0] != '{' || !utf8.Valid(raw) || d.Decode(target) != nil || d.Decode(new(any)) != io.EOF {
		problem(w, http.StatusBadRequest, "Send one JSON object with the expected fields.")
		return false
	}
	return true
}

func (a *app) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title       string  `json:"title"`
		Description string  `json:"description"`
		Provider    string  `json:"provider"`
		Path        *string `json:"path"`
	}
	if !a.decode(w, r, &in) {
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || utf8.RuneCountInString(in.Title) > 300 || strings.IndexFunc(in.Title, unicode.IsControl) >= 0 || strings.ContainsAny(in.Title, "\u2028\u2029") {
		problem(w, http.StatusBadRequest, "Enter a single-line title of up to 300 characters.")
		return
	}
	if len(in.Description) > 32<<10 || strings.ContainsRune(in.Description, 0) {
		problem(w, http.StatusBadRequest, "Enter plain text up to 32 KiB for the description.")
		return
	}
	if in.Provider == "claude" {
		problem(w, http.StatusBadRequest, "Workngn only checks whether Claude Code is installed. It cannot run Claude tickets.")
		return
	}
	if in.Provider != "demo" {
		if in.Provider != "codex" || a.codex.cli.Binary == "" {
			problem(w, 400, "Only the local demo is enabled.")
			return
		}
		if a.desktop && in.Path == nil {
			problem(w, 400, "Choose a tracked source file for your Codex edit.")
			return
		}
		if !a.requireOwner(w, r) {
			return
		}
		a.mu.RLock()
		ready := a.codex.status.Ready
		a.mu.RUnlock()
		if !ready {
			problem(w, 409, "Check Codex before creating a ticket.")
			return
		}
	}
	item := ticket{Title: in.Title, Description: in.Description, Status: "backlog", Provider: in.Provider}
	if in.Path != nil {
		if in.Provider != "codex" {
			problem(w, 400, "Source selection requires Codex.")
			return
		}
		source, err := runner.SelectSource(r.Context(), a.repo, *in.Path)
		if err != nil {
			problem(w, 400, "Choose a tracked, non-sensitive UTF-8 source file of up to 32 KiB.")
			return
		}
		item.Edit, item.Path, item.Base, item.Blob = true, source.Path, source.Base, source.Blob
	}
	a.mu.Lock()
	item.ID = ticketID(len(a.tickets))
	err := a.save(append(a.tickets, item))
	a.mu.Unlock()
	if err == errPublishing {
		problem(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		problem(w, http.StatusInternalServerError, "Could not save the ticket. Check the data folder and refresh before retrying.")
		return
	}
	w.Header().Set("X-Ticket-ID", item.ID)
	a.state(w, r)
}

// Provider operations and revisions require exclusive access. Built-in jobs
// use independent indexes and may overlap with a read-only Git verification.
func (a *app) action(w http.ResponseWriter, r *http.Request, target any, allowed ...string) (int, ticket, bool) {
	if !a.decode(w, r, target) {
		return 0, ticket{}, false
	}
	if !a.worker.TryLock() {
		problem(w, http.StatusConflict, "Another Git operation is in progress. Try again when it finishes.")
		return 0, ticket{}, false
	}
	i, t, ok := a.ticketForAction(w, r, allowed...)
	if !ok {
		a.worker.Unlock()
	}
	return i, t, ok
}

func (a *app) ticketForAction(w http.ResponseWriter, r *http.Request, allowed ...string) (int, ticket, bool) {
	owner := a.owner(r)
	a.mu.RLock()
	defer a.mu.RUnlock()
	i := slices.IndexFunc(a.tickets, func(t ticket) bool { return t.ID == r.PathValue("id") })
	if i < 0 {
		problem(w, http.StatusNotFound, "Ticket not found.")
		return 0, ticket{}, false
	}
	item := a.tickets[i]
	if item.Handoff != nil {
		problem(w, 409, "Use the Mac app to review this file handoff.")
		return 0, ticket{}, false
	}
	if item.Provider == "codex" && !owner {
		problem(w, 403, "Open the private link from the terminal that started Workngn.")
		return 0, ticket{}, false
	}
	if a.desktop && item.Provider == "codex" && !item.Edit {
		problem(w, 403, "Open a browser workspace to manage Codex briefs.")
		return 0, ticket{}, false
	}
	if !slices.Contains(allowed, item.Status) {
		problem(w, http.StatusConflict, "The ticket has changed. Refresh to see its current status.")
		return 0, ticket{}, false
	}
	return i, item, true
}

func (a *app) replaceLocked(i int, t ticket) error {
	next := slices.Clone(a.tickets)
	next[i] = t
	return a.save(next)
}

func (a *app) replace(w http.ResponseWriter, i int, t ticket) bool {
	a.mu.Lock()
	err := a.replaceLocked(i, t)
	a.mu.Unlock()
	if err != nil {
		problem(w, http.StatusInternalServerError, "Cannot save the ticket. Check the data folder and local Git branches before restarting Workngn.")
		return false
	}
	return true
}

func (a *app) run(w http.ResponseWriter, r *http.Request) {
	var in confirmation
	if !a.decode(w, r, &in) {
		return
	}
	i, t, ok := a.ticketForAction(w, r, "backlog", "failed")
	if !ok {
		return
	}
	if t.Provider == "demo" {
		if in.Approval != "" || in.Approved {
			problem(w, 400, "The local demo does not take an approval.")
			return
		}
		a.runLocal(w, r, i, t)
		return
	}
	if !a.worker.TryLock() {
		problem(w, 409, "Another Git operation is in progress. Try again when it finishes.")
		return
	}
	defer a.worker.Unlock()
	// Another action could have completed while acquiring the exclusive lease.
	i, t, ok = a.ticketForAction(w, r, "backlog", "failed")
	if ok {
		a.runCodex(w, r, i, t, in)
	}
}

func (a *app) accept(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Commit      string `json:"commit"`
		PatchDigest string `json:"patchDigest"`
	}
	if !a.decode(w, r, &in) {
		return
	}
	if !a.worker.TryRLock() {
		problem(w, 409, "Another Git operation is in progress. Try again when it finishes.")
		return
	}
	defer a.worker.RUnlock()
	i, t, ok := a.ticketForAction(w, r, "review")
	if !ok {
		return
	}
	if t.RevisedBy != "" || in.Commit == "" || in.Commit != t.Commit {
		problem(w, http.StatusConflict, "The commit changed. Refresh and review the current diff before accepting.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	if t.Edit {
		patch, err := runner.EditPatch(ctx, a.repo, t.ID, t.Path, t.Base, t.Commit, true)
		if err != nil || in.PatchDigest != fmt.Sprintf("%x", sha256.Sum256([]byte(patch))) {
			problem(w, 409, "The source review changed. Refresh and check the exact diff before accepting.")
			return
		}
	} else if err := t.verify(ctx, a.repo, true); err != nil {
		problem(w, http.StatusConflict, err.Error())
		return
	}
	a.mu.Lock()
	if a.tickets[i] != t {
		a.mu.Unlock()
		problem(w, 409, "The ticket has changed. Refresh to see its current status.")
		return
	}
	t.Status = "accepted"
	saved := a.replaceLocked(i, t)
	a.mu.Unlock()
	if saved != nil {
		problem(w, 500, "Cannot save the ticket. Check the data folder and local Git branches before restarting Workngn.")
		return
	}
	a.state(w, r)
}
