package runner

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// HandoffFile stores immutable selection metadata, never source text.
type HandoffFile struct {
	Path string `json:"path"`
	Blob string `json:"blob"`
}

// Handoff copies committed files into a new private folder. Only the files
// subdirectory is for editing. The owner supplies these same fields on return.
type Handoff struct {
	Repo, Dir, TicketID, Path string
	// The desktop flow binds the exact preview to its private destination.
	// Standalone file handoffs retain their existing scope format.
	ExpectedScope string
	// Multi-file CLI requests supply only paths. Desktop requests also pin the original blobs.
	Files []HandoffFile
}

func (h Handoff) paths() []string {
	if h.Files == nil {
		return []string{h.Path}
	}
	paths := make([]string, len(h.Files))
	for i, f := range h.Files {
		paths[i] = f.Path
	}
	return paths
}

// SelectSources reads a bounded selection from the same committed revision.
func SelectSources(ctx context.Context, repo string, paths []string) ([]Source, error) {
	if !validPaths(paths) {
		return nil, errSource
	}
	p, err := open(ctx, repo)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(p.scratch)
	sources := make([]Source, len(paths))
	for i, path := range paths {
		sources[i], err = p.selected(path)
		if err != nil || sources[i].Base != sources[0].Base {
			return nil, errSource
		}
	}
	return sources, nil
}

func (h Handoff) validSelection(base, blob string) bool {
	if !oid.MatchString(base) {
		return false
	}
	if h.Files == nil {
		return oid.MatchString(blob) && eligible(h.Path)
	}
	if h.Path != "" || blob != "" || len(h.Files) < 2 || !validPaths(h.paths()) {
		return false
	}
	for _, f := range h.Files {
		if !oid.MatchString(f.Blob) || len(f.Blob) != len(base) {
			return false
		}
	}
	return true
}

func (h Handoff) TicketScope(base, blob, task string) string {
	if !sourceText(task) || !h.validSelection(base, blob) {
		return ""
	}
	if h.Files != nil {
		fields := []string{"handoff-set-v1", h.Repo, h.Dir, h.TicketID, base, task}
		for _, f := range h.Files {
			fields = append(fields, f.Path, f.Blob)
		}
		raw, _ := json.Marshal(fields)
		return fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	s := Source{Base: base, Blob: blob, Path: h.Path, selection: filepath.Join(h.Repo, h.Path)}
	return h.desktopScope(s, task)
}

func (h Handoff) desktopScope(s Source, task string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(h.Dir+"\x00"+h.scope(s, task))))
}

// TicketPatch reads the exact immutable review without importing new edits.
func (h Handoff) TicketPatch(ctx context.Context, base, commit string) (string, error) {
	if h.ExpectedScope == "" {
		return "", errHandoff
	}
	return editPatch(ctx, h.Repo, h.TicketID, h.paths(), base, commit, false, "Manual\nHandoff: "+h.ExpectedScope, nil)
}

var errFolder = errors.New("choose a new private handoff folder outside the checkout")
var errFiles = errors.New("keep only the original TASK.txt and the selected regular source files in files")
var errHandoff = errors.New("the checkout, task or reviewed result changed. Check the handoff and review again")

func (h Handoff) selectFiles(ctx context.Context) ([]Source, error) {
	if !filepath.IsAbs(h.Dir) || filepath.Clean(h.Dir) != h.Dir || !ticket.MatchString(h.TicketID) {
		return nil, errFolder
	}
	repo, err := os.Stat(h.Repo)
	if err != nil {
		return nil, errFolder
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(h.Dir))
	if err != nil {
		return nil, errFolder
	}
	for {
		info, err := os.Stat(parent)
		if err != nil || os.SameFile(repo, info) {
			return nil, errFolder
		}
		if parent == filepath.Dir(parent) {
			break
		}
		parent = filepath.Dir(parent)
	}
	sources, err := SelectSources(ctx, h.Repo, h.paths())
	if err != nil {
		return nil, err
	}
	if h.Files != nil {
		if h.Path != "" || len(h.Files) < 2 {
			return nil, errHandoff
		}
		for i, s := range sources {
			if h.ExpectedScope == "" && h.Files[i].Blob == "" {
				continue
			}
			if h.ExpectedScope == "" || h.Files[i].Blob != s.Blob {
				return nil, errHandoff
			}
		}
	}
	return sources, nil
}

func (h Handoff) boundScope(sources []Source, task string) string {
	first := sources[0]
	if h.Files != nil && h.ExpectedScope == "" {
		// Distinct from a desktop approval. Bind every original in flag order.
		fields := []string{"cli-handoff-set-v1", h.Dir}
		for _, s := range sources {
			fields = append(fields, h.scope(s, task))
		}
		raw, _ := json.Marshal(fields)
		return fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	if h.Files != nil {
		return h.TicketScope(first.Base, "", task)
	}
	if h.ExpectedScope != "" {
		return h.desktopScope(first, task)
	}
	return h.scope(first, task)
}

// Pin the exact bytes without putting the original repository path, local
// configuration or more source files in the editable directory.
func (h Handoff) scope(s Source, task string) string {
	raw, _ := json.Marshal([]string{"handoff-v1", s.selection, h.TicketID, s.Base, s.Blob, s.Path, task})
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func createFile(root *os.Root, path, value string) error {
	f, err := root.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.WriteString(f, value)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

// Prepare never reuses or removes a directory, even on interruption.
func (h Handoff) Prepare(ctx context.Context, task string) error {
	if !sourceText(task) {
		return errors.New("provide a non-sensitive UTF-8 task of up to 32 KiB")
	}
	sources, err := h.selectFiles(ctx)
	if err != nil {
		return err
	}
	scope := h.boundScope(sources, task)
	if scope == "" || h.ExpectedScope != "" && scope != h.ExpectedScope {
		return errHandoff
	}
	if err = os.Mkdir(h.Dir, 0700); err != nil {
		return errFolder
	}
	root, err := os.OpenRoot(h.Dir)
	if err != nil {
		return errFolder
	}
	defer root.Close()
	for _, s := range sources {
		if err = root.MkdirAll(filepath.Join("files", filepath.Dir(s.Path)), 0700); err != nil {
			return err
		}
		if err = createFile(root, "files/"+s.Path, s.Content); err != nil {
			return err
		}
	}
	if err = createFile(root, "files/TASK.txt", task); err != nil {
		return err
	}
	return createFile(root, "scope", scope)
}

func readFile(root *os.Root, name string) (string, error) {
	before, err := root.Lstat(name)
	if err != nil {
		return "", err
	}
	if !before.Mode().IsRegular() || before.Mode()&0111 != 0 || before.Size() > MaxSourceBytes || before.Sys().(*syscall.Stat_t).Nlink != 1 {
		return "", errFiles
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", errFiles
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		return "", errFiles
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxSourceBytes+1))
	if err != nil || int64(len(data)) != before.Size() || !sourceText(string(data)) {
		return "", errFiles
	}
	return string(data), nil
}

// Check the entire shape, including hidden files, exact spelling and empty
// directories. No extra entries or aliases can be silently left out of review.
func checkLayout(root *os.Root, paths []string) error {
	dirs := map[string]map[string]bool{"files": {"TASK.txt": true}}
	for _, path := range paths {
		dir := "files"
		for part := range strings.SplitSeq(path, "/") {
			if dirs[dir] == nil {
				dirs[dir] = map[string]bool{}
			}
			dirs[dir][part] = true
			dir += "/" + part
		}
	}
	for dir, want := range dirs {
		info, err := root.Lstat(dir)
		if err != nil || !info.IsDir() {
			return errFiles
		}
		f, err := root.Open(dir)
		if err != nil {
			return errFiles
		}
		entries, err := f.ReadDir(len(want) + 1)
		f.Close()
		if err != nil {
			return errFiles
		}
		for _, entry := range entries {
			if !want[entry.Name()] {
				return errFiles
			}
			delete(want, entry.Name())
		}
		if len(want) != 0 {
			return errFiles
		}
	}
	return nil
}

// Review imports a proposed edit onto a new local branch. Repeating it with
// unchanged bytes reconstructs the same review from Git.
func (h Handoff) Review(ctx context.Context) (Result, error) {
	return h.inspect(ctx, "", nil)
}

// Accept records a local decision only. No merge, push or ticket state change.
func (h Handoff) Accept(ctx context.Context, commit string) error {
	if !oid.MatchString(commit) {
		return errHandoff
	}
	_, err := h.inspect(ctx, commit, nil)
	return err
}

// AcceptedPatch verifies a desktop ticket without ever creating a review or
// recording acceptance. Historical receipt reads can outlive the local branch.
func (h Handoff) AcceptedPatch(ctx context.Context, base, blob, commit string, requireBranch bool) (string, error) {
	if h.ExpectedScope == "" || !oid.MatchString(commit) || !ticket.MatchString(h.TicketID) || !h.validSelection(base, blob) {
		return "", errHandoff
	}
	result, err := h.inspect(ctx, commit, &acceptedSource{Source{Base: base, Blob: blob, Path: h.Path, selection: filepath.Join(h.Repo, h.Path)}, requireBranch})
	return result.Patch, err
}

type acceptedSource struct {
	source        Source
	requireBranch bool
}

func (h Handoff) inspect(ctx context.Context, accept string, verify *acceptedSource) (Result, error) {
	var sources []Source
	if verify != nil {
		sources = []Source{verify.source}
	} else {
		var err error
		sources, err = h.selectFiles(ctx)
		if err != nil {
			return Result{}, err
		}
	}
	info, err := os.Lstat(h.Dir)
	if err != nil || !info.IsDir() || info.Mode()&0077 != 0 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return Result{}, errFolder
	}
	root, err := os.OpenRoot(h.Dir)
	if err != nil {
		return Result{}, errFolder
	}
	defer root.Close()
	lock, err := root.Open(".")
	if err != nil {
		return Result{}, errFolder
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return Result{}, errors.New("another handoff operation is running")
	}
	if err = checkLayout(root, h.paths()); err != nil {
		return Result{}, err
	}
	task, err := readFile(root, "files/TASK.txt")
	if err != nil {
		return Result{}, errFiles
	}
	scope, err := readFile(root, "scope")
	if err != nil {
		return Result{}, errHandoff
	}
	if scope != h.boundScope(sources, task) || h.ExpectedScope != "" && scope != h.ExpectedScope {
		return Result{}, errHandoff
	}
	paths := h.paths()
	texts := make([]string, len(paths))
	for i, path := range paths {
		texts[i], err = readFile(root, "files/"+path)
		if err != nil {
			return Result{}, errFiles
		}
	}
	unchanged := func() bool {
		if checkLayout(root, paths) != nil {
			return false
		}
		if now, err := readFile(root, "files/TASK.txt"); err != nil || now != task {
			return false
		}
		for i, path := range paths {
			if now, err := readFile(root, "files/"+path); err != nil || now != texts[i] {
				return false
			}
		}
		return true
	}
	origin := "Manual\nHandoff: " + scope
	data := []byte(texts[0])
	if len(texts) > 1 {
		data, _ = json.Marshal(texts)
	}
	name := fmt.Sprintf("review-%x", sha256.Sum256(data))
	commit, err := readFile(root, name)
	accepted, acceptedErr := readFile(root, "accepted")
	if verify != nil && (acceptedErr != nil || accepted != accept) {
		return Result{}, errHandoff
	}
	if !os.IsNotExist(acceptedErr) && (acceptedErr != nil || accepted != commit) {
		return Result{}, errHandoff
	}
	if verify == nil && os.IsNotExist(err) && accept == "" {
		result, err := recordEdit(ctx, h.Repo, h.TicketID, sources, texts, origin)
		if err != nil {
			return Result{}, err
		}
		if err = createFile(root, name, result.Commit); err != nil {
			return Result{}, errors.New("could not save the review reference. Check local branches before retrying")
		}
		if !unchanged() {
			return Result{}, errHandoff
		}
		return result, nil
	}
	if err != nil || !oid.MatchString(commit) || accept != "" && commit != accept {
		return Result{}, errHandoff
	}
	patch, err := editPatch(ctx, h.Repo, h.TicketID, paths, sources[0].Base, commit, verify == nil || verify.requireBranch, origin, texts)
	if err != nil {
		return Result{}, err
	}
	if !unchanged() {
		return Result{}, errHandoff
	}
	if verify == nil && accept != "" && acceptedErr != nil {
		if err = createFile(root, "accepted", commit); err != nil {
			return Result{}, err
		}
	}
	return Result{Base: sources[0].Base, Commit: commit, Patch: patch, Log: "Manual review on a separate local branch."}, nil
}
