package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/workngn/workngn-next/internal/publish"
	"github.com/workngn/workngn-next/internal/runner"
)

// Only the folder suffix and immutable scope accompany the selected Git
// metadata on disk. Read the patch from Git, never from the editable copy.
type fileBinding struct {
	ID    string               `json:"id"`
	Scope string               `json:"scope"`
	Files []runner.HandoffFile `json:"files,omitempty"`
}

type filePreview struct {
	ticket  ticket
	id      string
	expires time.Time
}

type fileAction struct {
	Summary     string   `json:"summary"`
	Action      string   `json:"action"`
	Path        string   `json:"path"`
	Paths       []string `json:"paths"`
	Approval    string   `json:"approval"`
	Approved    bool     `json:"approved"`
	Commit      string   `json:"commit"`
	PatchDigest string   `json:"patchDigest"`
}

func (t ticket) taskText() string {
	text := t.Title + "\n"
	if t.Description != "" {
		text += "\n" + t.Description + "\n"
	}
	return text
}

func (a *app) transfer(t ticket) runner.Handoff {
	return runner.Handoff{Repo: a.repo, TicketID: t.ID, Path: t.Path, Files: t.Handoff.Files, ExpectedScope: t.Handoff.Scope,
		Dir: filepath.Join(a.root.Name(), "handoff-"+t.ID+"-"+t.Handoff.ID)}
}

var folderSuffix = regexp.MustCompile(`^[A-Z2-7]{26}$`)

func (a *app) validFileTicket(t ticket) bool {
	if t.Provider != "demo" || t.Edit || t.RunID != "" || t.LocalRunID != "" || t.AgentID != "" || t.Patch != "" || t.Log != "" ||
		!folderSuffix.MatchString(t.Handoff.ID) || t.Handoff.Scope == "" {
		return false
	}
	h := a.transfer(t)
	if h.TicketScope(t.Base, t.Blob, t.taskText()) != t.Handoff.Scope {
		return false
	}
	switch t.Status {
	case "prepared":
		return t.Commit == ""
	case "running", "interrupted", "cancelled":
		if t.Commit == "" {
			return true
		}
	case "review", "accepted":
	default:
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := h.TicketPatch(ctx, t.Base, t.Commit)
	return err == nil
}

func (a *app) handoffOwner(r *http.Request) bool {
	keys := r.Header.Values("X-Workngn-Handoff")
	if len(keys) != 1 || len(keys[0]) != 64 {
		return false
	}
	digest := sha256.Sum256([]byte(keys[0]))
	return subtle.ConstantTimeCompare(a.handoffKey[:], digest[:]) == 1
}

func (a *app) fileHandoff(w http.ResponseWriter, r *http.Request) {
	if !a.handoffOwner(r) {
		problem(w, 403, "Use the Mac checkout window.")
		return
	}
	var in fileAction
	if !a.decode(w, r, &in) {
		return
	}
	if in.Action != "preview" && (in.Paths != nil || in.Path != "") {
		problem(w, 400, "Select files only when previewing.")
		return
	}
	if !a.worker.TryLock() {
		problem(w, 409, "Wait for the other Git operation to finish, then try again.")
		return
	}
	defer a.worker.Unlock()
	a.mu.RLock()
	i := slices.IndexFunc(a.tickets, func(t ticket) bool { return t.ID == r.PathValue("id") })
	var t ticket
	if i >= 0 && !a.codex.stopping {
		t = a.tickets[i]
	}
	a.mu.RUnlock()
	if t.Provider != "demo" || t.Edit {
		problem(w, 409, "Select a built-in ticket that has never run.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
	defer cancel()
	if in.Action == "preview" || in.Action == "prepare" {
		if t.Status != "backlog" || t.Handoff != nil {
			problem(w, 409, "This ticket has already started. Create a new ticket.")
			return
		}
		a.prepareFile(ctx, w, i, t, in)
		return
	}
	if t.Handoff == nil {
		problem(w, 409, "Prepare a file handoff first.")
		return
	}
	h := a.transfer(t)
	if in.Action == "share" {
		if !in.Approved || a.shareReview(ctx, t, in.Summary, in.Commit, in.PatchDigest) != nil {
			problem(w, 409, "Check the accepted review and original thread before sharing.")
			return
		}
		a.showFile(ctx, w, t, "read")
		return
	}
	if in.Action == "read" {
		a.showFile(ctx, w, t, in.Action)
		return
	}
	if t.Status != "prepared" && t.Status != "review" {
		problem(w, 409, "This handoff is closed. Check its folder before starting a new ticket.")
		return
	}
	switch in.Action {
	case "cancel":
		if !in.Approved {
			problem(w, 409, "Confirm cancellation first.")
			return
		}
		t.Status = "cancelled"
	case "review":
		if !a.reserveFile(w, i, t) {
			return
		}
		result, err := h.Review(ctx)
		if err != nil {
			if a.replace(w, i, t) {
				problem(w, 409, "Check the original checkout and task. Edit only the selected files and review again.")
			}
			return
		}
		t.Status, t.Commit = "review", result.Commit
	case "accept":
		if !in.Approved || t.Status != "review" || in.Commit != t.Commit {
			problem(w, 409, "Confirm the latest reviewed commit.")
			return
		}
		patch, err := h.TicketPatch(ctx, t.Base, t.Commit)
		if err != nil || patchHash(patch) != in.PatchDigest {
			problem(w, 409, "Review the exact diff again.")
			return
		}
		if !a.reserveFile(w, i, t) {
			return
		}
		if err := h.Accept(ctx, t.Commit); err != nil {
			if a.replace(w, i, t) {
				problem(w, 409, "The checkout, branch or handoff changed. Review again before accepting.")
			}
			return
		}
		t.Status = "accepted"
	default:
		problem(w, 400, "Unknown handoff action.")
		return
	}
	if a.replace(w, i, t) {
		a.showFile(ctx, w, t, in.Action)
	}
}

// Save an interruption marker before touching the private copy or Git.
// A process exit cannot convert an unfinished write into an acceptance.
func (a *app) reserveFile(w http.ResponseWriter, i int, t ticket) bool {
	t.Status = "running"
	return a.replace(w, i, t)
}

func (a *app) prepareFile(ctx context.Context, w http.ResponseWriter, i int, t ticket, in fileAction) {
	p := a.filePreview
	a.filePreview = nil
	if in.Action == "preview" {
		paths := in.Paths
		if paths == nil {
			paths = []string{in.Path}
		} else if len(paths) < 2 || in.Path != "" {
			problem(w, 400, "Choose one file or a set of two to eight files.")
			return
		}
		sources, err := runner.SelectSources(ctx, a.repo, paths)
		if err != nil {
			problem(w, 400, "Choose up to eight distinct, non-sensitive committed source files of up to 32 KiB each.")
			return
		}
		t.Base = sources[0].Base
		t.Handoff = &fileBinding{ID: rand.Text()}
		if len(sources) == 1 {
			t.Path, t.Blob = sources[0].Path, sources[0].Blob
		} else {
			for _, s := range sources {
				t.Handoff.Files = append(t.Handoff.Files, runner.HandoffFile{Path: s.Path, Blob: s.Blob})
			}
		}
		h := a.transfer(t)
		t.Handoff.Scope = h.TicketScope(t.Base, t.Blob, t.taskText())
		if t.Handoff.Scope == "" {
			problem(w, 400, "Use a non-sensitive task of up to 32 KiB.")
			return
		}
		t.Status = "preview"
		p = &filePreview{t, rand.Text(), time.Now().Add(5 * time.Minute)}
		a.filePreview = p
		out := a.fileDetails(t)
		if len(sources) == 1 {
			out["content"] = sources[0].Content
		} else {
			files := make([]map[string]string, len(sources))
			for i, s := range sources {
				files[i] = map[string]string{"path": s.Path, "blob": s.Blob, "content": s.Content}
			}
			out["files"] = files
		}
		out["approval"], out["expiresAt"] = p.id, p.expires.UTC().Format(time.RFC3339Nano)
		writeJSON(w, 200, out)
		return
	}
	if p == nil || !in.Approved || p.id != in.Approval || p.ticket.ID != t.ID || p.ticket.taskText() != t.taskText() || !time.Now().Before(p.expires) {
		problem(w, 409, "Preview the file and destination again.")
		return
	}
	t = p.ticket
	h := a.transfer(t)
	if !a.reserveFile(w, i, t) {
		return
	}
	if err := h.Prepare(ctx, t.taskText()); err != nil {
		t.Status = "interrupted"
		if a.replace(w, i, t) {
			problem(w, 409, "Preparation stopped. Inspect any partial folder and use a new ticket.")
		}
		return
	}
	t.Status = "prepared"
	if a.replace(w, i, t) {
		a.showFile(ctx, w, t, in.Action)
	}
}

func (a *app) fileDetails(t ticket) map[string]any {
	out := map[string]any{"workspaceID": a.workspaceID, "ticketID": t.ID, "status": t.Status, "title": t.Title,
		"task": t.taskText(), "base": t.Base, "dir": a.transfer(t).Dir}
	if t.Handoff.Files != nil {
		out["files"] = t.Handoff.Files
	} else {
		out["path"], out["blob"] = t.Path, t.Blob
	}
	return out
}

func patchHash(patch string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(patch))) }

func (a *app) showFile(ctx context.Context, w http.ResponseWriter, t ticket, action string) {
	out := a.fileDetails(t)
	if t.Origin != nil {
		a.workspace.mu.Lock()
		out["review"] = a.workspace.data.reviewIndex().view(t)
		a.workspace.mu.Unlock()
	}
	if t.Status == "review" || t.Status == "accepted" {
		patch, err := a.transfer(t).TicketPatch(ctx, t.Base, t.Commit)
		if err != nil {
			problem(w, 409, "The saved Git review could not be verified.")
			return
		}
		out["commit"], out["patch"], out["patchDigest"] = t.Commit, patch, patchHash(patch)
	}
	// Only the authenticated native read can attach a local receipt. Never
	// include it in the observer snapshot or save it with the ticket.
	if action == "read" && t.Status == "accepted" {
		receipt, err := publish.ReadReceipt(a.root, t.ID, t.Commit)
		if err == nil {
			out["receipt"] = receipt
		} else if !errors.Is(err, os.ErrNotExist) {
			out["receiptInvalid"] = true
		}
	}
	writeJSON(w, 200, out)
}
