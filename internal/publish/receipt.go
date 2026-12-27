package publish

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Receipt is a local snapshot for a single accepted commit. Never store API
// responses, account details, check output or ticket text here.
type Receipt struct {
	Version     int       `json:"version"`
	TicketID    string    `json:"ticketID"`
	Commit      string    `json:"commit"`
	Repository  string    `json:"repository"`
	Base        string    `json:"base"`
	Head        string    `json:"head"`
	URL         string    `json:"url"`
	State       string    `json:"state"`
	MergeCommit string    `json:"mergeCommit,omitempty"`
	Checks      Checks    `json:"checks"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type Checks struct {
	Known   bool `json:"known"`
	Passed  int  `json:"passed"`
	Failed  int  `json:"failed"`
	Pending int  `json:"pending"`
	Other   int  `json:"other"`
}

func receiptFile(commit string) string { return "publication-" + commit + ".json" }

func readPrivate(root *os.Root, name string, limit int64) ([]byte, os.FileInfo, error) {
	raw, info, f, err := readPinned(root, name, limit)
	if f != nil {
		f.Close()
	}
	return raw, info, err
}

// The caller owns the open file on success.
func readPinned(root *os.Root, name string, limit int64) ([]byte, os.FileInfo, *os.File, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, nil, nil, err
	}
	if !info.Mode().IsRegular() || !private(info) || info.Sys().(*syscall.Stat_t).Nlink != 1 || info.Size() > limit {
		return nil, nil, nil, errStore
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, nil, nil, errStore
	}
	open, err := f.Stat()
	if err != nil || !os.SameFile(open, info) || !private(open) || open.Sys().(*syscall.Stat_t).Nlink != 1 {
		f.Close()
		return nil, nil, nil, errStore
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) != info.Size() {
		f.Close()
		return nil, nil, nil, errStore
	}
	return b, info, f, nil
}

func (r Receipt) number() string {
	prefix := "https://github.com/" + r.Repository + "/pull/"
	raw, ok := strings.CutPrefix(r.URL, prefix)
	n, err := strconv.Atoi(raw)
	if !ok || err != nil || n < 1 || strconv.Itoa(n) != raw {
		return ""
	}
	return raw
}

func (r Receipt) valid(id, commit string) bool {
	_, name, _ := strings.Cut(r.Repository, "/")
	if r.Version != 1 || r.TicketID != id || r.Commit != commit || r.UpdatedAt.IsZero() || !repository.MatchString(r.Repository) || name == "." || name == ".." ||
		!branch.MatchString(r.Base) || r.Head != "workngn/"+id+"-"+commit || r.number() == "" {
		return false
	}
	switch r.State {
	case "open", "closed", "draft":
		if r.MergeCommit != "" {
			return false
		}
	case "merged":
		if !sha.MatchString(r.MergeCommit) {
			return false
		}
	default:
		return false
	}
	c := r.Checks
	for _, n := range []int{c.Passed, c.Failed, c.Pending, c.Other} {
		if n < 0 || n > 2000 || !c.Known && n != 0 {
			return false
		}
	}
	return c.Passed+c.Failed+c.Pending+c.Other <= 2000
}

// ReadReceipt only reads a private regular file and validates the URL, ticket
// and SHA before returning any fields for display. A missing file is normal.
func ReadReceipt(root *os.Root, id, commit string) (Receipt, error) {
	if !ticket.MatchString(id) || !sha.MatchString(commit) {
		return Receipt{}, errReceipt
	}
	b, _, err := readPrivate(root, receiptFile(commit), 16<<10)
	if errors.Is(err, os.ErrNotExist) {
		return Receipt{}, os.ErrNotExist
	}
	var r Receipt
	if err != nil || json.Unmarshal(b, &r) != nil || !r.valid(id, commit) {
		return Receipt{}, errReceipt
	}
	return r, nil
}

func (l *locked) matches(r Receipt) bool {
	return r.Repository == l.Repository && r.Base == l.Base && r.valid(l.TicketID, l.Commit)
}

func (l *locked) save(r Receipt) error {
	if !l.matches(r) {
		return errReceipt
	}
	old, err := ReadReceipt(l.root, l.TicketID, l.Commit)
	if err == nil {
		if !l.matches(old) || old.URL != r.URL {
			return errReceipt
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return errReceipt
	}
	name := ".publication-" + rand.Text()
	f, err := l.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errReceipt
	}
	defer l.root.Remove(name)
	err = json.NewEncoder(f).Encode(r)
	if err == nil {
		err = f.Sync()
	}
	if f.Close() != nil || err != nil {
		return errReceipt
	}
	dir, err := l.dir.Stat()
	if err != nil || !same(l.Data, dir) || !same(l.Checkout, l.repo) || !same(l.Checkout+"/.git", l.git) {
		return errReceipt
	}
	info, err := l.root.Lstat("state.json")
	if err != nil || !os.SameFile(info, l.state) || info.Size() != l.state.Size() || !info.ModTime().Equal(l.state.ModTime()) {
		return errReceipt
	}
	if l.root.Rename(name, receiptFile(l.Commit)) != nil || l.dir.Sync() != nil {
		return errReceipt
	}
	return nil
}

func (l *locked) refresh(ctx context.Context, r Receipt) (Receipt, error) {
	if !l.matches(r) {
		return Receipt{}, errReceipt
	}
	if err := l.Publisher.validate(l.accepted); err != nil {
		return Receipt{}, err
	}
	latest, err := l.Publisher.readStatus(ctx, r)
	if err != nil {
		return Receipt{}, err
	}
	if err = l.save(latest); err != nil {
		return Receipt{}, err
	}
	return latest, nil
}

// Only read the exact PR in the verified receipt. Never ask for a new draft,
// recover a branch or infer a merge from a missing head.
func (p Publisher) readStatus(ctx context.Context, r Receipt) (Receipt, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp("/tmp", "workngn-status-")
	if err != nil {
		return Receipt{}, errConfig
	}
	defer os.RemoveAll(dir)
	w := workspace{p, ctx, dir}
	previous := r
	if err = w.readPR(&r); err != nil {
		return Receipt{}, err
	}
	if previous.State == "merged" && (r.State != "merged" || r.MergeCommit != previous.MergeCommit) {
		return Receipt{}, errDestination
	}
	before := r
	r.Checks = w.checks(r.Commit)
	// Recheck after pagination in case the PR changed while collecting checks.
	if err = w.readPR(&r); err != nil {
		return Receipt{}, err
	}
	if ctx.Err() != nil || r.State != before.State || r.MergeCommit != before.MergeCommit || !r.valid(previous.TicketID, previous.Commit) {
		return Receipt{}, errDestination
	}
	r.UpdatedAt = time.Now().UTC()
	return r, nil
}

func (w workspace) readPR(r *Receipt) error {
	var response struct {
		pull
		Draft    *bool
		Merged   *bool
		MergeSHA string `json:"merge_commit_sha"`
	}
	if w.api("GET", "/pulls/"+r.number(), nil, &response) != nil {
		return errDestination
	}
	p := response.pull
	if p.URL != r.URL || strconv.Itoa(p.Number) != r.number() || p.Base.Repo.FullName != r.Repository || p.Head.Repo.FullName != r.Repository || p.Head.Ref != r.Head || p.Base.Ref != r.Base || p.Head.SHA != r.Commit || response.Merged == nil || response.Draft == nil || !sha.MatchString(p.Base.SHA) {
		return errDestination
	}
	r.MergeCommit = ""
	switch {
	case *response.Merged && !*response.Draft && p.State == "closed" && sha.MatchString(response.MergeSHA):
		r.State = "merged"
		r.MergeCommit = response.MergeSHA
	case *response.Merged:
		return errDestination
	case p.State == "closed":
		r.State = "closed"
	case p.State == "open" && *response.Draft:
		r.State = "draft"
	case p.State == "open":
		r.State = "open"
	default:
		return errDestination
	}
	return nil
}
