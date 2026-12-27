package publish

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/workngn/workngn-next/internal/runner"
)

// Owner binds a single CLI invocation to an explicitly selected accepted ticket.
type Owner struct {
	Publisher
	Data, TicketID, Commit string
}

type ownerTicket struct {
	Files                                                         json.RawMessage
	ID, Provider, Status, Commit, Base, Patch, RunID, Path, Blob  string
	Edit                                                          bool
	Title, Description, Log, AgentID, LocalRunID                  string
	RevisionOf, PreviousCommit, PreviousBlob, RevisedBy, Feedback string
	Handoff                                                       *struct {
		ID, Scope string
		Files     []runner.HandoffFile
	}
}

var (
	handoffID = regexp.MustCompile(`^[A-Z2-7]{26}$`)

	errStore     = errors.New("check the private workspace data folder, checkout and exact accepted ticket")
	errReceipt   = errors.New("no matching verified publication receipt. Check the destination and accepted commit")
	errRecording = errors.New("the GitHub draft was confirmed but its local receipt could not be saved. Check GitHub before retrying")
)

// Only the exclusive wrapper may save or refresh receipts.
type locked struct{ *snapshot }

type snapshot struct {
	digest [sha256.Size]byte
	Owner
	root             *os.Root
	dir              *os.File
	stateFile        *os.File
	repo, git, state os.FileInfo
	accepted         Accepted
}

func private(info os.FileInfo) bool {
	return info.Mode().Perm()&0077 == 0 && int(info.Sys().(*syscall.Stat_t).Uid) == os.Geteuid()
}

func (o Owner) snapshot() (*snapshot, error) {
	if !sha.MatchString(o.Commit) {
		return nil, errStore
	}
	return o.ticketSnapshot()
}

func (o Owner) ticketSnapshot() (*snapshot, error) {
	if !filepath.IsAbs(o.Checkout) || !filepath.IsAbs(o.Data) || !ticket.MatchString(o.TicketID) {
		return nil, errStore
	}
	checkout, err := filepath.EvalSymlinks(o.Checkout)
	if err != nil {
		return nil, errStore
	}
	o.Checkout = checkout
	data, err := filepath.EvalSymlinks(o.Data)
	if err != nil || inside(checkout, data) || inside(data, checkout) {
		return nil, errStore
	}
	o.Data = data
	repo, err := os.Stat(checkout)
	if err != nil || !repo.IsDir() {
		return nil, errStore
	}
	gitDir, err := os.Lstat(filepath.Join(checkout, ".git"))
	if err != nil || !gitDir.IsDir() {
		return nil, errStore
	}
	root, err := os.OpenRoot(data)
	if err != nil {
		return nil, errStore
	}
	dir, err := root.Open(".")
	if err != nil {
		root.Close()
		return nil, errStore
	}
	return &snapshot{Owner: o, root: root, dir: dir, repo: repo, git: gitDir}, nil
}

func (o Owner) open(ctx context.Context, requireBranch bool) (*locked, error) {
	view, err := o.snapshot()
	if err != nil {
		return nil, err
	}
	l := &locked{view}
	if syscall.Flock(int(l.dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		l.close()
		return nil, errors.New("stop Workngn before reading or publishing from this workspace")
	}
	if err := CheckPublisher(l.root); err != nil {
		l.close()
		return nil, err
	}
	if err := l.verify(ctx, requireBranch); err != nil {
		l.close()
		return nil, err
	}
	return l, nil
}

func (l *snapshot) close() {
	if l.stateFile != nil {
		l.stateFile.Close()
	}
	l.dir.Close()
	l.root.Close()
}

func same(path string, info os.FileInfo) bool {
	current, err := os.Lstat(path)
	return err == nil && os.SameFile(current, info)
}

func (l *snapshot) verify(ctx context.Context, requireBranch bool) error {
	dir, err := l.dir.Stat()
	if err != nil || !private(dir) || !same(l.Data, dir) || !same(l.Checkout, l.repo) || !same(filepath.Join(l.Checkout, ".git"), l.git) {
		return errStore
	}
	raw, info, file, err := readPinned(l.root, "state.json", 64<<20)
	if err != nil {
		return errStore
	}
	// Keep the original inode allocated until the last identity check. Two
	// atomic saves could otherwise recycle its number between verifications.
	if l.stateFile == nil {
		l.stateFile = file
	} else {
		file.Close()
	}
	digest := sha256.Sum256(raw)
	if l.state != nil && (!os.SameFile(l.state, info) || l.digest != digest) {
		return errStore
	}
	var h struct {
		Version int
		Repo    string
		Tickets []ownerTicket
	}
	if json.Unmarshal(raw, &h) != nil || h.Version != 1 || h.Repo != l.Checkout {
		return errStore
	}
	verify, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var a Accepted
	var provider string
	for i, t := range h.Tickets {
		if t.ID != fmt.Sprintf("WNG-%d", i+1) {
			return errStore
		}
		if t.ID == l.TicketID && t.Status == "accepted" && t.Commit == l.Commit && t.RunID == "" {
			a = Accepted{TicketID: t.ID, Base: t.Base, Commit: t.Commit, Patch: t.Patch, Path: t.Path, Blob: t.Blob}
			if len(t.Files) != 0 {
				a.codexFiles, err = coordinatedFiles(verify, l.Checkout, h.Tickets[:i], t)
				if err != nil {
					return err
				}
			} else if t.Handoff != nil {
				if t.Provider != "demo" || t.Edit || t.Patch != "" || t.Log != "" || t.AgentID != "" || t.LocalRunID != "" ||
					t.RevisionOf != "" || t.PreviousCommit != "" || t.PreviousBlob != "" || t.RevisedBy != "" || t.Feedback != "" ||
					!handoffID.MatchString(t.Handoff.ID) || t.Handoff.Scope == "" {
					return errStore
				}
				task := t.Title + "\n"
				if t.Description != "" {
					task += "\n" + t.Description + "\n"
				}
				a.manualDir = filepath.Join(l.Data, "handoff-"+t.ID+"-"+t.Handoff.ID)
				a.manualScope = t.Handoff.Scope
				a.manualFiles = t.Handoff.Files
				if a.handoff(l.Checkout).TicketScope(t.Base, t.Blob, task) != a.manualScope {
					return errStore
				}
			} else if t.Edit {
				if t.Provider != "codex" || t.Path == "" || t.Blob == "" || t.Patch != "" {
					return errStore
				}
			} else if t.Path != "" || t.Blob != "" {
				return errStore
			}
			provider = t.Provider
		}
	}
	switch {
	case a.isEdit():
		a.Patch, err = a.editPatch(verify, l.Checkout, requireBranch)
	case provider == "demo":
		check := runner.VerifyHistory
		if requireBranch {
			check = runner.Verify
		}
		err = check(verify, l.Checkout, a.TicketID, a.Base, a.Commit, a.Patch)
	case provider == "codex":
		err = runner.VerifyCodex(verify, l.Checkout, a.TicketID, a.Base, a.Commit, a.Patch, requireBranch)
	default:
		return errStore
	}
	if err != nil {
		return err
	}
	if l.state != nil && !reflect.DeepEqual(a, l.accepted) {
		return errStore
	}
	l.accepted, l.state, l.digest = a, info, digest
	return nil
}

func (a Accepted) handoff(repo string) runner.Handoff {
	return runner.Handoff{Repo: repo, Dir: a.manualDir, TicketID: a.TicketID, Path: a.Path, ExpectedScope: a.manualScope, Files: a.manualFiles}
}

// Edit history stores the selected blob ID, never source or diff text.
// The runner independently verifies the selected changes and Git receipt.
func (a Accepted) editPatch(ctx context.Context, repo string, requireBranch bool) (string, error) {
	if a.codexFiles != nil {
		if a.manualScope != "" || a.manualFiles != nil || a.Path != "" || a.Blob != "" {
			return "", errHistory
		}
		patch, _, err := runner.CoordinatedPatch(ctx, repo, a.TicketID, a.Base, a.Commit, a.codexFiles, requireBranch)
		return patch, err
	}
	if a.manualFiles != nil {
		if a.manualScope == "" || a.Path != "" || a.Blob != "" {
			return "", errHistory
		}
		return a.handoff(repo).AcceptedPatch(ctx, a.Base, "", a.Commit, requireBranch)
	}
	if !sha.MatchString(a.Blob) {
		return "", errHistory
	}
	var patch string
	var err error
	if a.manualScope != "" {
		patch, err = a.handoff(repo).AcceptedPatch(ctx, a.Base, a.Blob, a.Commit, requireBranch)
	} else {
		patch, err = runner.EditPatch(ctx, repo, a.TicketID, a.Path, a.Base, a.Commit, requireBranch)
	}
	prefix := "diff --git a/" + a.Path + " b/" + a.Path + "\nindex " + a.Blob + ".."
	if err != nil || !strings.HasPrefix(patch, prefix) {
		return "", errHistory
	}
	return patch, nil
}

// PreviewWhileOpen reads one atomic app snapshot. It cannot save a receipt
// or grant publication approval. Any ticket save invalidates the preview.
func (o Owner) PreviewWhileOpen(ctx context.Context) (Preview, error) {
	view, err := o.snapshot()
	if err != nil {
		return Preview{}, err
	}
	defer view.close()
	if err := view.verify(ctx, true); err != nil {
		return Preview{}, err
	}
	return view.readOnly(ctx)
}

func (view *snapshot) readOnly(ctx context.Context) (Preview, error) {
	p, err := view.Publisher.run(ctx, view.accepted, nil, func(ctx context.Context) error {
		if err := view.verify(ctx, true); err != nil {
			return err
		}
		// Git verification may outlive another atomic save.
		dir, err := view.dir.Stat()
		if err != nil || !private(dir) {
			return errStore
		}
		raw, current, err := readPrivate(view.root, "state.json", 64<<20)
		if err != nil || !os.SameFile(current, view.state) || sha256.Sum256(raw) != view.digest || !same(filepath.Join(view.Data, "state.json"), view.state) ||
			!same(view.Data, dir) || !same(view.Checkout, view.repo) || !same(filepath.Join(view.Checkout, ".git"), view.git) {
			return errStore
		}
		return ctx.Err()
	})
	if err != nil {
		return Preview{}, err
	}
	p.Scope = ""
	return p, nil
}

func (o Owner) Preview(ctx context.Context) (Preview, error) {
	l, err := o.open(ctx, true)
	if err != nil {
		return Preview{}, err
	}
	defer l.close()
	if l.accepted.codexFiles != nil {
		return l.readOnly(ctx)
	}
	return l.Publisher.Preview(ctx, l.accepted)
}

// Draft holds the same exclusive directory lock as the server across the
// preview, interactive confirmation and publication. There is no saved approval.
func (o Owner) Draft(ctx context.Context, confirm func(context.Context, Preview) bool) (Receipt, error) {
	l, err := o.open(ctx, true)
	if err != nil {
		return Receipt{}, err
	}
	defer l.close()
	if l.accepted.codexFiles != nil {
		return Receipt{}, errCoordinated
	}
	if confirm == nil {
		return Receipt{}, errApproval
	}
	prior, err := ReadReceipt(l.root, o.TicketID, o.Commit)
	if err == nil {
		if !l.matches(prior) {
			return Receipt{}, errReceipt
		}
		return l.refresh(ctx, prior)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return Receipt{}, err
	}
	p, err := l.Publisher.Preview(ctx, l.accepted)
	if err != nil {
		return Receipt{}, err
	}
	approval, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if !confirm(approval, p) || approval.Err() != nil {
		return Receipt{}, errApproval
	}
	if err = l.verify(approval, true); err != nil {
		return Receipt{}, err
	}
	result, err := l.Publisher.run(approval, l.accepted, &Approval{Approved: true, Scope: p.Scope}, func(ctx context.Context) error { return l.verify(ctx, true) })
	if err != nil {
		return Receipt{}, err
	}
	r := Receipt{Version: 1, TicketID: o.TicketID, Commit: o.Commit, URL: result.ExistingURL, Repository: p.Repository, Base: p.Base, Head: p.Head, State: "draft", UpdatedAt: time.Now().UTC()}
	if err = l.save(r); err != nil {
		return r, errRecording
	}
	return r, nil
}

// Status reads the last saved result without contacting GitHub.
func (o Owner) Status(ctx context.Context) (Receipt, error) {
	l, err := o.open(ctx, false)
	if err != nil {
		return Receipt{}, err
	}
	defer l.close()
	if l.accepted.codexFiles != nil {
		return Receipt{}, errCoordinated
	}
	return ReadReceipt(l.root, o.TicketID, o.Commit)
}

func (o Owner) Refresh(ctx context.Context) (Receipt, error) {
	l, err := o.open(ctx, false)
	if err != nil {
		return Receipt{}, err
	}
	defer l.close()
	if l.accepted.codexFiles != nil {
		return Receipt{}, errCoordinated
	}
	r, err := ReadReceipt(l.root, o.TicketID, o.Commit)
	if err != nil {
		return Receipt{}, err
	}
	return l.refresh(ctx, r)
}
