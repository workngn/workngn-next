package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/workngn/workngn-next/internal/publish"
	"github.com/workngn/workngn-next/internal/runner"
)

type project struct {
	Name   string `json:"name"`
	Branch string `json:"branch"`
	Head   string `json:"head"`
}

func git(ctx context.Context, repo string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-replace-objects", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Dir = repo
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_TERMINAL_PROMPT=0"}
	out, err := cmd.Output()
	return strings.TrimSuffix(string(out), "\n"), err
}

func describe(ctx context.Context, repo string) (project, error) {
	info, err := os.Lstat(filepath.Join(repo, ".git"))
	if err != nil || !info.IsDir() {
		return project{}, errors.New("-repo must be a regular Git checkout with its own .git directory")
	}
	root, err := git(ctx, repo, "rev-parse", "--show-toplevel")
	if err != nil || root != repo {
		return project{}, errors.New("-repo must point to the top of the Git checkout")
	}
	head, err := git(ctx, repo, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return project{}, errors.New("the project must have a commit before Workngn can use it")
	}
	branch, err := git(ctx, repo, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return project{}, errors.New("cannot read the current branch")
	}
	return project{Name: filepath.Base(repo), Branch: branch, Head: head}, nil
}

type ticket struct {
	Files   *[]runner.EditFile `json:"files,omitempty"`
	Origin  *reviewOrigin      `json:"reviewOrigin,omitempty"`
	Handoff *fileBinding       `json:"handoff,omitempty"`

	AgentID        string `json:"agentID,omitempty"`
	LocalRunID     string `json:"localRunID,omitempty"`
	RevisionOf     string `json:"revisionOf,omitempty"`
	PreviousCommit string `json:"previousCommit,omitempty"`
	PreviousBlob   string `json:"previousBlob,omitempty"`
	Feedback       string `json:"feedback,omitempty"`
	RevisedBy      string `json:"revisedBy,omitempty"`
	Edit           bool   `json:"edit,omitempty"`
	Path           string `json:"path,omitempty"`
	Blob           string `json:"blob,omitempty"`
	RunID          string `json:"runID,omitempty"`
	ID             string `json:"id"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	Status         string `json:"status"`
	Provider       string `json:"provider"`
	Log            string `json:"log"`
	Patch          string `json:"patch"`
	Base           string `json:"base"`
	Commit         string `json:"commit"`
}

type history struct {
	Version int      `json:"version"`
	Repo    string   `json:"repo"`
	Tickets []ticket `json:"tickets"`
}

type app struct {
	reviewRevision    uint64
	handoffKey        [32]byte
	filePreview       *filePreview // protected by worker
	desktop           bool
	workspace         workspaceStore
	receiptsOnly      bool
	codex             codexConnection
	repo, workspaceID string
	checkout, gitDir  os.FileInfo
	root              *os.Root
	dir               *os.File
	last              os.FileInfo
	publishing        bool // guarded by mu
	worker            sync.RWMutex
	localJobLimit     int
	localJobs         [2]*activeRun
	mu                sync.RWMutex
	tickets           []ticket
}

func openApp(repo, data string) (*app, error) {
	if repo == "" {
		if data == "" {
			config, err := os.UserConfigDir()
			if err != nil {
				return nil, err
			}
			data = filepath.Join(config, "workngn-next", "personal")
		}
		return openData("", data, nil, nil)
	}
	return openCheckout(repo, data, false)
}

var (
	errMissingGit  = errors.New("Git is unavailable")
	errInvalidRepo = errors.New("choose a regular Git checkout with at least one commit")
)

func openCheckout(requested, data string, desktop bool) (*app, error) {
	if !filepath.IsAbs(requested) {
		if desktop {
			return nil, errInvalidRepo
		}
		return nil, errors.New("provide -repo with the absolute path of a Git checkout")
	}
	repo, err := filepath.EvalSymlinks(requested)
	if desktop && (err != nil || repo != requested) {
		return nil, errInvalidRepo
	}
	if err != nil {
		return nil, err
	}
	checkout, err := os.Lstat(repo)
	if err != nil {
		return nil, err
	}
	gitDir, err := os.Lstat(filepath.Join(repo, ".git"))
	if desktop {
		if err != nil || !gitDir.IsDir() {
			return nil, errInvalidRepo
		}
		if _, err := git(context.Background(), repo, "--version"); err != nil {
			return nil, errMissingGit
		}
	}
	if err != nil {
		return nil, errors.New("choose a Git checkout with a .git directory")
	}
	if _, err := describe(context.Background(), repo); err != nil {
		if desktop {
			return nil, errInvalidRepo
		}
		return nil, err
	}
	if data == "" {
		config, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		data = filepath.Join(config, "workngn-next", fmt.Sprintf("%x", sha256.Sum256([]byte(repo))))
	}
	if desktop {
		// A redirected checkout folder must not open personal workspace data.
		for _, dir := range []string{filepath.Dir(data), data} {
			info, err := os.Lstat(dir)
			if !errors.Is(err, os.ErrNotExist) && (err != nil || !info.IsDir()) {
				return nil, errNativeUnavailable
			}
		}
	}
	return openData(repo, data, checkout, gitDir)
}

var errDataBusy = errors.New("cannot lock the data folder. Check whether Workngn is already running")

func openData(repo, data string, checkout, gitDir os.FileInfo) (*app, error) {
	data, err := filepath.Abs(data)
	if err != nil {
		return nil, err
	}
	if repo != "" {
		if err := outsideCheckout(repo, data); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(data, 0700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(data)
	if err != nil {
		return nil, err
	}
	dir, err := root.Open(".")
	if err != nil {
		root.Close()
		return nil, err
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		dir.Close()
		root.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errDataBusy
		}
		return nil, err
	}
	a := &app{localJobLimit: 1, repo: repo, workspaceID: rand.Text(), root: root, dir: dir, checkout: checkout, gitDir: gitDir, tickets: []ticket{}}
	if repo != "" {
		if err := publish.CheckPublisher(root); err != nil {
			a.close()
			return nil, err
		}
		if err := a.load(); err != nil {
			a.close()
			return nil, err
		}
	}
	if err := a.openWorkspace(); err != nil {
		a.close()
		return nil, err
	}
	if err := a.validateReviewLinks(); err != nil {
		a.close()
		return nil, err
	}
	return a, nil
}

// Check before creating any directories, including below a link into the checkout.
func outsideCheckout(repo, data string) error {
	root, err := os.Stat(repo)
	if err != nil {
		return err
	}
	for {
		parent, err := filepath.EvalSymlinks(data)
		if errors.Is(err, os.ErrNotExist) && data != filepath.Dir(data) {
			data = filepath.Dir(data)
			continue
		}
		if err != nil {
			return err
		}
		for {
			info, err := os.Stat(parent)
			if err != nil {
				return err
			}
			if os.SameFile(root, info) {
				return errors.New("-data must be outside the project checkout")
			}
			if parent == filepath.Dir(parent) {
				return nil
			}
			parent = filepath.Dir(parent)
		}
	}
}

func (a *app) close() {
	a.dir.Close()
	a.root.Close()
}

// A checkout or backup restored under the same path belongs to a new session.
func (a *app) sameFolders() bool {
	if a.repo != "" {
		checkout, err := os.Lstat(a.repo)
		if err != nil || !os.SameFile(a.checkout, checkout) {
			return false
		}
		gitDir, err := os.Lstat(filepath.Join(a.repo, ".git"))
		if err != nil || !os.SameFile(a.gitDir, gitDir) {
			return false
		}
	}
	open, err := a.dir.Stat()
	if err != nil {
		return false
	}
	current, err := os.Stat(a.root.Name())
	return err == nil && os.SameFile(open, current)
}

func (a *app) load() error {
	name := "state.json"
	info, err := a.root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return a.save(a.tickets)
	}
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("the ticket history must be a regular file")
	}
	a.last = info
	content, err := a.root.ReadFile(name)
	if err != nil {
		return err
	}
	var h history
	if err := json.Unmarshal(content, &h); err != nil || h.Version != 1 || h.Tickets == nil {
		return errors.New("cannot read this ticket history. The original file is unchanged")
	}
	if h.Repo != a.repo {
		return errors.New("this data folder belongs to a different project")
	}
	if !validRevisions(h.Tickets) {
		return errors.New("invalid linked revision in project history")
	}
	changed := false
	for i := range h.Tickets {
		t := &h.Tickets[i]
		if t.ID != ticketID(i) || (t.Provider != "demo" && t.Provider != "codex") {
			return errors.New("invalid ticket in project history")
		}
		if t.Handoff != nil {
			if !a.validFileTicket(*t) {
				return errors.New("cannot verify the saved file handoff. Restore matching Git history and private data")
			}
			if t.Status == "running" {
				t.Status = "interrupted"
				changed = true
			}
			continue
		}
		if t.Edit && (t.Provider != "codex" || t.Files == nil && (t.Path == "" || t.Blob == "") || t.Base == "" || t.Patch != "") || !t.Edit && (t.Path != "" || t.Blob != "") {
			return errors.New("invalid source ticket in project history")
		}
		switch t.Status {
		case "review", "accepted":
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := t.verify(ctx, a.repo, false)
			cancel()
			if err != nil {
				return fmt.Errorf("cannot verify the saved diff for %s. Check its Git commit and data folder. The history is unchanged", t.ID)
			}
		case "backlog", "failed":
		case "running":
			t.Status = "failed"
			t.Log = "Workngn stopped during the run. Check the local Git branches before retrying."
			if t.Provider == "codex" {
				t.RunID = ""
				t.Log = "The Codex run was interrupted. Check your usage and local Git branches before approving another request."
			}
			changed = true
		default:
			return errors.New("unknown ticket status in project history")
		}
	}
	if changed {
		return a.save(h.Tickets)
	}
	a.tickets = h.Tickets
	return nil
}

func ticketID(index int) string { return fmt.Sprintf("WNG-%d", index+1) }

// Publish each complete snapshot only after its replacement is durable on disk.
// Callers hold mu while changing an open project.
func (a *app) save(next []ticket) error {
	if a.publishing {
		return errPublishing
	}
	return a.replaceSnapshot("state.json", &a.last, history{Version: 1, Repo: a.repo, Tickets: next}, func() {
		for i, t := range next {
			if (t.Origin != nil || t.LocalRunID != "") && (i >= len(a.tickets) || t != a.tickets[i]) {
				a.reviewRevision++
				break
			}
		}
		a.tickets = next
	})
}

func (a *app) sameSnapshot(target string, last os.FileInfo) bool {
	current, err := a.root.Lstat(target)
	if last == nil {
		return errors.Is(err, os.ErrNotExist)
	}
	return err == nil && os.SameFile(last, current) && last.ModTime().Equal(current.ModTime()) && current.Size() == last.Size()
}

func (a *app) replaceSnapshot(target string, last *os.FileInfo, payload any, publish func()) error {
	if !a.sameFolders() {
		return errors.New("the project or data folder changed")
	}
	name := ".state-" + rand.Text()
	file, err := a.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer a.root.Remove(name)
	err = json.NewEncoder(file).Encode(payload)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	// Don't overwrite an external restore while the server is running.
	if !a.sameSnapshot(target, *last) {
		return errors.New("the ticket history changed outside Workngn")
	}
	nextInfo, err := a.root.Lstat(name)
	if err != nil {
		return err
	}
	if err := a.root.Rename(name, target); err != nil {
		return err
	}
	*last = nextInfo
	publish()
	// All personal and checkout workspace snapshots publish under workspace.mu.
	// Revision numbers only have meaning within this server's workspaceID.
	if last == &a.workspace.last {
		a.workspace.revision++
	}
	return a.dir.Sync()
}

func (t ticket) verify(ctx context.Context, repo string, requireBranch bool) error {
	if t.Edit {
		_, err := t.editPatch(ctx, repo, requireBranch)
		return err
	}
	if t.Provider == "codex" {
		return runner.VerifyCodex(ctx, repo, t.ID, t.Base, t.Commit, t.Patch, requireBranch)
	}
	if requireBranch {
		return runner.Verify(ctx, repo, t.ID, t.Base, t.Commit, t.Patch)
	}
	return runner.VerifyHistory(ctx, repo, t.ID, t.Base, t.Commit, t.Patch)
}

// Receipts are local snapshots. Keep them out of persisted tickets and out
// of responses to clients that have not redeemed the private terminal link.
type publishedTicketView struct {
	ticket
	Review         *linkedReview    `json:"review,omitempty"`
	Receipt        *publish.Receipt `json:"receipt,omitempty"`
	ReceiptInvalid bool             `json:"receiptInvalid,omitempty"`
}

func (a *app) snapshot(ctx context.Context, p project, unlocked bool) any {
	owner := unlocked && !a.receiptsOnly
	a.workspace.mu.Lock()
	data := a.workspace.data
	a.mu.RLock()
	tickets := slices.Clone(a.tickets)
	status := a.codex.status
	if !owner {
		status = readiness{Enabled: status.Enabled}
	} else if s := a.codex.requests; s.Limit > 0 {
		status.RequestLimit = s.Limit
		status.RemainingRequests = new(s.Limit - s.Sent)
	}
	a.mu.RUnlock()
	a.workspace.mu.Unlock()
	idx := data.reviewIndex()
	visible := make([]any, 0, len(tickets))
	for _, t := range tickets {
		review := idx.view(t)
		t.Origin = nil
		if t.Handoff != nil {
			item := map[string]any{"id": t.ID, "status": t.Status, "handoff": true}
			if review != nil {
				item["review"] = review
			}
			visible = append(visible, item)
			continue
		}
		if t.Provider == "demo" {
			// The publisher requires the stored active run ID to be empty on
			// acceptance. Keep local history separate from provider run IDs.
			t.RunID, t.LocalRunID = t.LocalRunID, ""
		} else if !owner {
			t.RunID = ""
		}
		if !owner && t.Edit {
			visible = append(visible, map[string]any{"id": t.ID, "status": t.Status, "edit": true})
			continue
		}
		if t.Edit && (t.Status == "review" || t.Status == "accepted") {
			var err error
			t.Patch, err = t.editPatch(ctx, a.repo, false)
			if err != nil {
				t.Patch = ""
				t.Log = "Could not verify the source change. Check the local Git history."
			}
		}
		view := publishedTicketView{ticket: t, Review: review}
		if unlocked && t.Files == nil && t.Status == "accepted" && (!t.Edit || (owner && t.Patch != "")) {
			result, err := publish.ReadReceipt(a.root, t.ID, t.Commit)
			if err == nil {
				view.Receipt = &result
			} else if !errors.Is(err, os.ErrNotExist) {
				view.ReceiptInvalid = true
			}
			visible = append(visible, view)
			continue
		}
		if review != nil {
			visible = append(visible, view)
		} else {
			visible = append(visible, t)
		}
	}
	access := "off"
	if unlocked {
		access = "unlocked"
	} else if status.Enabled || a.receiptsOnly {
		access = "locked"
	}
	var available []runner.Provider
	if a.desktop {
		available = []runner.Provider{{ID: "demo", Name: "Local demo", Available: true}}
	} else {
		available = runner.Detect()
	}
	return struct {
		DesktopHandoff bool              `json:"desktopHandoff,omitempty"`
		Desktop        bool              `json:"desktop"`
		LocalJobLimit  int               `json:"localJobLimit"`
		ReceiptAccess  string            `json:"receiptAccess"`
		Codex          readiness         `json:"codex"`
		WorkspaceID    string            `json:"workspaceID"`
		Project        project           `json:"project"`
		Providers      []runner.Provider `json:"providers"`
		Tickets        []any             `json:"tickets"`
	}{a.desktop && a.handoffKey != [32]byte{}, a.desktop, a.localJobLimit, access, status, a.workspaceID, p, available, visible}
}
