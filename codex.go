package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/workngn/workngn-next/internal/providers"
	"github.com/workngn/workngn-next/internal/runner"
)

type readiness struct {
	RequestLimit      int    `json:"requestLimit,omitempty"`
	RemainingRequests *int   `json:"remainingRequests,omitempty"`
	Enabled           bool   `json:"enabled"`
	Unlocked          bool   `json:"unlocked"`
	Ready             bool   `json:"ready"`
	Version           string `json:"version"`
	Account           string `json:"account"`
	Plan              string `json:"plan"`
	Message           string `json:"message"`
}

type codexConnection struct {
	requests        sessionRequests
	cli             providers.Codex
	binary, profile os.FileInfo
	// All mutable fields use app.mu except pending, serialized by app.worker.
	launch, owner [32]byte
	expires       time.Time
	status        readiness
	pending       *approval
	tasks         map[string]*taskApproval
	active        *activeRun
	stopping      bool
}

type approval struct {
	id, workspace, base string
	expires             time.Time
	ticket              ticket
	model, scope        string
}

type activeRun struct {
	ticketID, id string
	cancel       context.CancelFunc
}

func (a *app) configure(cli providers.Codex) error {
	if !filepath.IsAbs(cli.Binary) || !filepath.IsAbs(cli.Home) {
		return errors.New("choose both -codex-bin and -codex-home with absolute paths")
	}
	excluded := a.repo
	if excluded == "" {
		excluded = a.root.Name()
	}
	binary, err := filepath.EvalSymlinks(cli.Binary)
	if err != nil || outsideCheckout(excluded, binary) != nil || outsideCheckout(excluded, cli.Home) != nil || outsideCheckout(a.root.Name(), cli.Home) != nil {
		return errors.New("keep the Codex binary and dedicated profile outside the checkout, and the profile separate from ticket data")
	}
	cli.Binary = binary
	prepare := cli.Init
	if a.desktop && a.repo != "" {
		prepare = cli.Existing
	}
	if err := prepare(excluded); err != nil {
		return err
	}
	if outsideCheckout(cli.Home, a.root.Name()) != nil {
		return errors.New("keep the profile separate from the ticket data folder")
	}
	a.codex.binary, err = os.Lstat(cli.Binary)
	if err != nil || !a.codex.binary.Mode().IsRegular() {
		return errors.New("choose a trusted Codex executable")
	}
	a.codex.profile, err = os.Lstat(cli.Home)
	if err != nil {
		return errors.New("check the private Codex profile")
	}
	a.codex.cli = cli
	return nil
}

func (c *codexConnection) unchanged() bool {
	executable, err := os.Lstat(c.cli.Binary)
	if err != nil || !os.SameFile(c.binary, executable) || c.binary.Size() != executable.Size() || !c.binary.ModTime().Equal(executable.ModTime()) {
		return false
	}
	profile, err := os.Lstat(c.cli.Home)
	return err == nil && os.SameFile(c.profile, profile)
}

// Only the computer owner can initiate login. Never route the sign-in URL
// through the ticket service, its logs or the workspace page.
func login(ctx context.Context, cli providers.Codex) error {
	status, err := cli.Login(ctx, func(url string) error {
		browser := "/usr/bin/open"
		if runtime.GOOS == "linux" {
			browser = "/usr/bin/xdg-open"
		}
		return exec.CommandContext(ctx, browser, url).Run()
	})
	if err != nil || !status.Ready {
		return errors.New("Codex could not confirm ChatGPT sign-in. Check the dedicated profile and try again")
	}
	fmt.Println("Codex confirmed ChatGPT sign-in. Start Workngn again without -codex-login.")
	return nil
}

// A loopback connection alone cannot identify the owner. The launch link
// reaches only the controlling terminal. The browser exchanges the code once in a POST body.
func (a *app) launchLink(authority string) error {
	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return errors.New("start Workngn in an interactive terminal to get a private link")
	}
	defer tty.Close()
	access := "Codex"
	if a.receiptsOnly {
		access = "saved GitHub results only"
	}
	code := a.newLaunch()
	_, err = fmt.Fprintf(tty, "Open this private link once within five minutes to enable %s in this browser session. Do not share it.\nhttp://%s/#connect=%s\n", access, authority, code)
	return err
}

func (a *app) newLaunch() string {
	code := rand.Text()
	a.codex.launch = sha256.Sum256([]byte(code))
	a.codex.expires = time.Now().Add(5 * time.Minute)
	return code
}

func ownerKey(r *http.Request) [32]byte {
	values := r.Header.Values("X-Workngn-Owner")
	if len(values) != 1 || len(values[0]) < 32 || len(values[0]) > 128 {
		return [32]byte{}
	}
	return sha256.Sum256([]byte(values[0]))
}

func (a *app) owner(r *http.Request) bool {
	return !a.receiptsOnly && a.unlocked(r)
}

func (a *app) unlocked(r *http.Request) bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.codex.owner != [32]byte{} && a.codex.owner == ownerKey(r)
}

func (a *app) unlock(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if !a.decode(w, r, &in) {
		return
	}
	key := ownerKey(r)
	a.mu.Lock()
	ok := key != [32]byte{} && time.Now().Before(a.codex.expires) && a.codex.launch == sha256.Sum256([]byte(in.Code))
	if ok {
		a.codex.owner = key
		a.codex.launch = [32]byte{}
		a.codex.expires = time.Time{}
	}
	a.mu.Unlock()
	if !ok {
		problem(w, 403, "The private link is invalid or expired. Restart Workngn to obtain a new link.")
		return
	}
	a.state(w, r)
}

func (a *app) requireOwner(w http.ResponseWriter, r *http.Request) bool {
	if !a.owner(r) {
		problem(w, 403, "Use the private link from the terminal that started Workngn.")
		return false
	}
	return true
}

func (a *app) refresh(ctx context.Context) {
	status, err := a.codex.cli.Check(ctx)
	state := readiness{Enabled: true, Unlocked: true, Version: status.Version, Account: status.Account, Plan: status.Plan, Ready: status.Ready && err == nil}
	if err != nil {
		state.Message = "Check the supported Codex CLI and dedicated ChatGPT profile."
	} else if !state.Ready {
		state.Message = "Sign in with ChatGPT using -codex-login in a terminal."
		if a.desktop {
			state.Message = "Close this Git window and sign in through Workngn on your Mac."
		}
	}
	a.mu.Lock()
	a.codex.status = state
	a.mu.Unlock()
}

func (a *app) checkCodex(w http.ResponseWriter, r *http.Request) {
	if !a.decode(w, r, &struct{}{}) || !a.requireOwner(w, r) {
		return
	}
	if !a.worker.TryLock() {
		problem(w, 409, "Wait for the current operation to finish.")
		return
	}
	defer a.worker.Unlock()
	a.codex.pending = nil
	a.mu.Lock()
	clear(a.codex.tasks)
	a.mu.Unlock()
	if !a.codex.unchanged() {
		problem(w, 409, "The Codex executable or profile changed. Restart Workngn.")
		return
	}
	a.refresh(r.Context())
	a.state(w, r)
}

func brief(t ticket) providers.Brief {
	return providers.Brief{TicketID: t.ID, Title: t.Title, Description: t.Description}
}

// Resolve the committed source anew for both preview and generation. The
// approval retains a digest, never a copy of the prompt or source.
func (t ticket) input(ctx context.Context, repo string) ([]runner.Source, error) {
	if !t.Edit {
		base, err := runner.BriefBase(ctx, repo, t.ID)
		return []runner.Source{{Base: base}}, err
	}
	var paths []string
	blobs := []string{t.Blob}
	path := &t.Path
	if t.Files != nil {
		path = nil
		blobs = nil
		for _, f := range *t.Files {
			paths = append(paths, f.Path)
			blobs = append(blobs, f.Blob)
		}
	}
	sources, err := selectEdit(ctx, repo, path, paths)
	if err != nil {
		return nil, err
	}
	for i, s := range sources {
		if s.Base != t.Base || s.Blob != blobs[i] {
			return nil, errors.New("source changed")
		}
	}
	return sources, nil
}

func (t ticket) editRequest(source runner.Source) providers.Edit {
	return providers.Edit{Brief: brief(t), Path: source.Path, Base: source.Base, Blob: source.Blob, Content: source.Content, RevisionOf: t.RevisionOf, Feedback: t.Feedback}
}

func (a *app) preview(w http.ResponseWriter, r *http.Request) {
	_, t, ok := a.action(w, r, &struct{}{}, "backlog", "failed")
	if !ok {
		return
	}
	defer a.worker.Unlock()
	if t.Provider != "codex" {
		problem(w, 409, "Only Codex tickets need approval.")
		return
	}
	a.codex.pending = nil
	if !a.allowRequest(w) || !a.checkLinkedEdit(w, t, nil) {
		return
	}
	if !a.codex.unchanged() {
		problem(w, 409, "The Codex executable or profile changed. Restart Workngn.")
		return
	}
	source, err := t.input(r.Context(), a.repo)
	if err != nil {
		if t.Edit {
			problem(w, 409, "The selected revision or source changed. Create a new ticket for the current file.")
		} else {
			problem(w, 409, "Check the project and confirm that the task brief path is free.")
		}
		return
	}
	input, err := t.requestSources(r.Context(), a.repo, source)
	if err != nil {
		problem(w, 409, "The previous proposal changed. Check the original review.")
		return
	}
	var p providers.Preview
	if t.Files != nil {
		p, err = a.codex.cli.PrepareFiles(r.Context(), t.coordinated(input))
	} else if t.Edit {
		p, err = a.codex.cli.PrepareEdit(r.Context(), t.editRequest(input[0]))
	} else {
		p, err = a.codex.cli.Prepare(r.Context(), brief(t))
	}
	if err != nil || !p.Ready {
		problem(w, 409, "Check Codex and your ChatGPT sign-in, then preview the ticket again.")
		return
	}
	pending := &approval{id: rand.Text(), workspace: a.workspaceID, base: source[0].Base, expires: time.Now().Add(5 * time.Minute), ticket: t, scope: p.Scope, model: p.Model}
	a.codex.pending = pending
	response := map[string]any{"ticketID": t.ID, "approval": pending.id, "expiresAt": pending.expires, "base": source[0].Base,
		"prompt": p.Prompt, "instructions": p.Instructions, "version": p.Version, "model": p.Model, "account": p.Account, "plan": p.Plan}
	if t.Files != nil {
		response["sources"] = input
	} else if t.Edit {
		response["source"] = input[0]
	}
	a.codex.requests.disclose(response)
	writeJSON(w, 200, response)
}

type confirmation struct {
	Approval string `json:"approval"`
	Approved bool   `json:"approved"`
}

func (a *app) runCodex(w http.ResponseWriter, r *http.Request, i int, t ticket, in confirmation) {
	p := a.codex.pending
	a.codex.pending = nil // never replay, even on failure or uncertain delivery
	if !a.allowRequest(w) {
		return
	}
	if p == nil || !in.Approved || p.id != in.Approval || p.workspace != a.workspaceID || p.ticket != t || !time.Now().Before(p.expires) {
		problem(w, 409, "Preview this ticket again before approving a Codex request.")
		return
	}
	if !a.codex.unchanged() {
		problem(w, 409, "The Codex executable or profile changed. Restart Workngn.")
		return
	}
	source, err := t.input(r.Context(), a.repo)
	if err != nil || source[0].Base != p.base || !time.Now().Before(p.expires) {
		problem(w, 409, "The project or approval changed. Preview the ticket again.")
		return
	}
	input, err := t.requestSources(r.Context(), a.repo, source)
	if err != nil || !time.Now().Before(p.expires) {
		problem(w, 409, "The proposal or approval changed. Preview the ticket again.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	t.Status, t.RunID, t.Log = "running", rand.Text(), "Waiting for Codex to return a task brief."
	a.mu.Lock()
	a.codex.active = &activeRun{t.ID, t.RunID, cancel}
	if a.codex.stopping {
		cancel()
	}
	a.mu.Unlock()
	if t.Edit {
		t.Log = "Waiting for Codex to propose a source edit."
	}
	if !a.checkLinkedEdit(w, t, func() bool { return a.replace(w, i, t) }) {
		a.mu.Lock()
		a.codex.active = nil
		a.mu.Unlock()
		return
	}
	var text string
	var texts []string
	consent := a.requestConsent(p.scope, p.expires)
	if t.Files != nil {
		texts, err = a.codex.cli.GenerateFiles(ctx, t.coordinated(input), consent)
	} else if t.Edit {
		text, err = a.codex.cli.GenerateEdit(ctx, t.editRequest(input[0]), consent)
	} else {
		text, err = a.codex.cli.Generate(ctx, brief(t), consent)
	}
	a.mu.Lock()
	a.codex.active = nil
	stopped := ctx.Err()
	a.mu.Unlock()
	t.RunID = ""
	t.Status = "failed"
	switch {
	case errors.Is(stopped, context.Canceled):
		t.Log = "Stopped the Codex run. Any usage already sent may count against your plan. Check before approving another request."
	case err == nil && stopped == nil && t.Files == nil && t.RevisionOf != "" && text == input[0].Content:
		t.Log = "Codex returned the previous proposal unchanged. Check your usage before approving another request."
	case err != nil || stopped != nil:
		t.Log = "Could not confirm a Codex result. Check your account and usage before approving another request."
	default:
		// After generation, record the text even if the browser closes during Git work.
		saveCtx, done := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Second)
		defer done()
		t.Log = "Codex returned text but the local change could not be saved. Check Git and your usage before retrying."
		if a.sameFolders() {
			var result runner.Result
			if t.Edit {
				if t.Files == nil {
					texts = []string{text}
				}
				result, err = runner.RecordEdits(saveCtx, a.repo, t.ID, source, texts)
			} else {
				result, err = runner.RecordCodex(saveCtx, a.repo, t.ID, p.base, text)
			}
			if err == nil {
				t.Status = "review"
				t.Log = "Generated by Codex using " + p.model + ". " + result.Log
				t.Base, t.Commit = result.Base, result.Commit
				if !t.Edit {
					t.Patch = result.Patch
				}
			}
		}
	}
	if a.replace(w, i, t) {
		a.state(w, r)
	}
}

func (a *app) cancelRun(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RunID string `json:"runID"`
	}
	if !a.decode(w, r, &in) {
		return
	}
	_, t, ok := a.ticketForAction(w, r, "running")
	if !ok {
		return
	}
	a.mu.Lock()
	current := a.codex.active
	if t.Provider == "demo" {
		current = nil
		for _, job := range a.localJobs {
			if job != nil && job.ticketID == t.ID {
				current = job
				break
			}
		}
	}
	ok = current != nil && current.cancel != nil && current.id == in.RunID && current.ticketID == t.ID
	if ok {
		current.cancel()
	}
	a.mu.Unlock()
	if !ok {
		problem(w, 409, "This run can no longer be stopped. Refresh the ticket.")
		return
	}
	a.state(w, r)
}
