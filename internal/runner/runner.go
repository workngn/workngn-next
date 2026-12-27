// Package runner prepares local changes for review. It never starts a coding CLI.
package runner

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type Provider struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Available bool   `json:"available"`
}

// Detect reports installation only. It doesn't sign in or ask programs for their versions.
func Detect() []Provider {
	_, codex := exec.LookPath("codex")
	_, claude := exec.LookPath("claude")
	return []Provider{{"demo", "Local demo", true}, {"codex", "Codex", codex == nil}, {"claude", "Claude Code", claude == nil}}
}

type Result struct {
	Base   string `json:"base"`
	Commit string `json:"commit"`
	Patch  string `json:"patch"`
	Log    string `json:"log"`
}

const ticketPattern = "[A-Z][A-Z0-9]{0,19}-[1-9][0-9]{0,18}"

var (
	ticket  = regexp.MustCompile("^" + ticketPattern + "$")
	oid     = regexp.MustCompile("^([0-9a-f]{40}|[0-9a-f]{64})$")
	receipt = regexp.MustCompile("^Add task brief for (" + ticketPattern + ")\n\nBranch: (workngn/(" + ticketPattern + ")-[0-9a-f]{16})\nPatch: ([0-9a-f]{64})(?:\nSource: (Codex))?$")
)

type project struct {
	ctx          context.Context
	dir, scratch string
	generated    bool
}

// The caller owns the checkout. Only ordinary Git directories are supported.
func open(ctx context.Context, repo string) (*project, error) {
	if !filepath.IsAbs(repo) {
		return nil, errors.New("choose an absolute project path")
	}
	repo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		return nil, errors.New("cannot open the project")
	}
	for _, name := range []string{".git", ".git/objects", ".git/refs"} {
		info, err := os.Lstat(filepath.Join(repo, name))
		if err != nil || !info.IsDir() {
			return nil, errors.New("choose a regular Git checkout")
		}
	}
	// Git follows directory links when storing loose objects, refs and reflogs.
	gitDir := filepath.Join(repo, ".git")
	invalid := errors.New("cannot use redirected Git storage")
	for _, name := range []string{"HEAD", "config", "packed-refs", "refs/heads", "refs/heads/workngn", "logs", "logs/refs", "logs/refs/heads", "logs/refs/heads/workngn", "reftable"} {
		info, err := os.Lstat(filepath.Join(gitDir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return nil, invalid
		}
	}
	if _, err := os.Lstat(filepath.Join(gitDir, "commondir")); !errors.Is(err, os.ErrNotExist) {
		return nil, invalid
	}
	objects, err := os.ReadDir(filepath.Join(gitDir, "objects"))
	if err != nil {
		return nil, invalid
	}
	for _, entry := range objects {
		if entry.Type()&os.ModeSymlink != 0 {
			return nil, invalid
		}
	}
	scratch, err := os.MkdirTemp("", "workngn-review-")
	if err != nil {
		return nil, err
	}
	return &project{ctx: ctx, dir: repo, scratch: scratch}, nil
}

func (p *project) git(input string, args ...string) (string, error) {
	flags := []string{"--no-pager", "--no-replace-objects", "--git-dir=" + filepath.Join(p.dir, ".git"), "--work-tree=" + p.scratch,
		"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "core.splitIndex=false", "-c", "core.sparseCheckout=false",
		"-c", "commit.gpgSign=false", "-c", "gc.auto=0", "-c", "maintenance.auto=false", "-c", "core.quotePath=true"}
	cmd := exec.CommandContext(p.ctx, "git", append(flags, args...)...)
	cmd.Dir = p.scratch
	name, email := "Workngn Demo", "demo@workngn.invalid"
	if p.generated {
		name, email = "Workngn", "workngn@workngn.invalid"
	}
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + p.scratch, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_INDEX_FILE=" + filepath.Join(p.scratch, "index"), "GIT_ALLOW_PROTOCOL=", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=" + name, "GIT_COMMITTER_NAME=" + name, "GIT_AUTHOR_EMAIL=" + email, "GIT_COMMITTER_EMAIL=" + email}
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.Output()
	if p.ctx.Err() != nil {
		return "", p.ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("Git %s failed", args[0])
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

// Inspect both the base tree and the checkout without following an existing link.
// Reject case-only aliases too, because the resulting branch may be opened on a Mac.
func (p *project) vacant(base, path string) error {
	parent, tree := p.dir, base
	parts := strings.Split(path, "/")
	for i, name := range parts {
		last := i == len(parts)-1
		parent = filepath.Join(parent, name)
		if info, err := os.Lstat(parent); err == nil {
			if last || !info.IsDir() {
				return errors.New("the ticket path is already in use")
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return errors.New("cannot check the ticket path")
		}
		if tree == "" {
			continue
		}
		entries, err := p.git("", "ls-tree", "-z", tree)
		if err != nil {
			return err
		}
		tree = ""
		for entry := range strings.SplitSeq(entries, "\x00") {
			header, file, ok := strings.Cut(entry, "\t")
			if !ok || !strings.EqualFold(file, name) {
				continue
			}
			hash, dir := strings.CutPrefix(header, "040000 tree ")
			if last || file != name || !dir || !oid.MatchString(hash) {
				return errors.New("the ticket path conflicts with a tracked file or link")
			}
			tree = hash
		}
	}
	return nil
}

func (p *project) diff(base, head string) (string, error) {
	patch, err := p.git("", "diff-tree", "--no-commit-id", "--no-ext-diff", "--no-textconv", "--no-renames", "--no-color", "--full-index", "--text", "--src-prefix=a/", "--dst-prefix=b/", "-r", "-p", base, head, "--")
	if err != nil || patch == "" {
		return "", errors.New("cannot read the task brief changes")
	}
	return patch + "\n", nil
}

// Run adds a new file using a private index. No checkout, filters, hooks or network.
func Run(ctx context.Context, repo, ticketID, title, description, provider string) (Result, error) {
	return runDemo(ctx, repo, ticketID, title, description, provider, "", nil)
}

// RunPinned prepares a built-in brief against an already recorded checkout
// revision. A stop can still prevent branch creation until beginRefUpdate.
func RunPinned(ctx context.Context, repo, ticketID, title, description, base string, beginRefUpdate func() bool) (Result, error) {
	if !oid.MatchString(base) || beginRefUpdate == nil {
		return Result{}, errors.New("missing local run base or branch guard")
	}
	return runDemo(ctx, repo, ticketID, title, description, "demo", base, beginRefUpdate)
}

func runDemo(ctx context.Context, repo, ticketID, title, description, provider, base string, beginRefUpdate func() bool) (Result, error) {
	if provider != "demo" {
		return Result{}, errors.New("only the local demo can run")
	}
	title = strings.TrimSpace(title)
	if !ticket.MatchString(ticketID) || title == "" || !utf8.ValidString(title) || utf8.RuneCountInString(title) > 300 || strings.ContainsAny(title, "\r\n\x00") || !utf8.ValidString(description) || len(description) > 32<<10 || strings.ContainsRune(description, 0) {
		return Result{}, errors.New("invalid ticket number, title or description")
	}
	brief := "# " + title + "\n\nTicket: " + ticketID + "\n"
	if text := strings.TrimSpace(description); text != "" {
		brief += "\n" + text + "\n"
	}
	return record(ctx, repo, ticketID, base, brief, false, beginRefUpdate)
}

// BriefBase checks the destination before the owner agrees to a paid request.
func BriefBase(ctx context.Context, repo, ticketID string) (string, error) {
	if !ticket.MatchString(ticketID) {
		return "", errors.New("invalid ticket")
	}
	p, err := open(ctx, repo)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(p.scratch)
	return p.destination(ticketID)
}

func (p *project) destination(ticketID string) (string, error) {
	base, err := p.git("", "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || !oid.MatchString(base) {
		return "", errors.New("the project needs a first commit")
	}
	return base, p.vacant(base, "docs/tasks/"+ticketID+".md")
}

// RecordCodex takes only text. The provider never chooses a path or Git command.
func RecordCodex(ctx context.Context, repo, ticketID, expected, text string) (Result, error) {
	if !ticket.MatchString(ticketID) || !oid.MatchString(expected) || !utf8.ValidString(text) || strings.ContainsRune(text, 0) || len(text) > 32<<10 || strings.TrimSpace(text) == "" {
		return Result{}, errors.New("invalid generated brief")
	}
	return record(ctx, repo, ticketID, expected, strings.TrimSpace(text)+"\n", true, nil)
}

func record(ctx context.Context, repo, ticketID, expected, brief string, generated bool, beginRefUpdate func() bool) (Result, error) {
	p, err := open(ctx, repo)
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(p.scratch)
	base, err := p.destination(ticketID)
	if err != nil {
		return Result{}, err
	}
	if expected != "" && expected != base {
		return Result{}, errors.New("the checkout changed during generation")
	}
	p.generated = generated
	path := "docs/tasks/" + ticketID + ".md"
	if _, err := p.git("", "read-tree", base); err != nil {
		return Result{}, err
	}
	blob, err := p.git(brief, "hash-object", "-w", "--stdin")
	if err != nil {
		return Result{}, err
	}
	if _, err = p.git("", "update-index", "--add", "--cacheinfo", "100644", blob, path); err != nil {
		return Result{}, err
	}
	tree, err := p.git("", "write-tree")
	if err != nil {
		return Result{}, err
	}
	patch, err := p.diff(base, tree)
	if err != nil {
		return Result{}, err
	}
	var nonce [8]byte
	rand.Read(nonce[:])
	branch := fmt.Sprintf("workngn/%s-%x", ticketID, nonce)
	message := fmt.Sprintf("Add task brief for %s\n\nBranch: %s\nPatch: %x\n", ticketID, branch, sha256.Sum256([]byte(patch)))
	if p.generated {
		message += "Source: Codex\n"
	}
	commit, err := p.git(message, "commit-tree", tree, "-p", base)
	if err != nil {
		return Result{}, err
	}
	if beginRefUpdate != nil {
		if !beginRefUpdate() {
			return Result{}, context.Canceled
		}
		// Never kill a ref transaction halfway through creating a local branch.
		final, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		p.ctx = final
	}
	if _, err = p.git("", "update-ref", "--no-deref", "refs/heads/"+branch, commit, strings.Repeat("0", len(base))); err != nil {
		return Result{}, err
	}
	return Result{Base: base, Commit: commit, Patch: patch, Log: "Created " + path + " on local branch " + branch + ".\nYour checkout is unchanged. Review the diff before accepting."}, nil
}

// Accept verifies the recorded parent, local branch and exact reviewed patch.
// It writes nothing. The caller records acceptance against the immutable pair.
func Accept(ctx context.Context, repo, base, commit string) error {
	return verify(ctx, repo, "", base, commit, "", true, false)
}

// Verify also binds the displayed patch and ticket to this exact commit.
func Verify(ctx context.Context, repo, ticketID, base, commit, patch string) error {
	if !ticket.MatchString(ticketID) || patch == "" {
		return errors.New("missing ticket or patch")
	}
	return verify(ctx, repo, ticketID, base, commit, patch, true, false)
}

// VerifyHistory permits a moved or deleted branch when reading historical reviews.
func VerifyHistory(ctx context.Context, repo, ticketID, base, commit, patch string) error {
	if !ticket.MatchString(ticketID) || patch == "" {
		return errors.New("missing ticket or patch")
	}
	return verify(ctx, repo, ticketID, base, commit, patch, false, false)
}

// VerifyCodex checks the source recorded in the commit as well as the reviewed diff.
func VerifyCodex(ctx context.Context, repo, ticketID, base, commit, patch string, requireBranch bool) error {
	if !ticket.MatchString(ticketID) || patch == "" {
		return errors.New("missing ticket or patch")
	}
	return verify(ctx, repo, ticketID, base, commit, patch, requireBranch, true)
}

func verify(ctx context.Context, repo, ticketID, base, commit, reviewed string, requireBranch, generated bool) error {
	invalid := errors.New("the reviewed commit or its local branch no longer matches")
	if !oid.MatchString(base) || !oid.MatchString(commit) || len(base) != len(commit) || base == commit {
		return invalid
	}
	p, err := open(ctx, repo)
	if err != nil {
		return err
	}
	defer os.RemoveAll(p.scratch)
	metadata, err := p.git("", "cat-file", "commit", commit)
	header, message, _ := strings.Cut(metadata, "\n\n")
	match := receipt.FindStringSubmatch(message)
	if err != nil || match == nil || (match[5] == "Codex") != generated || match[1] != match[3] || (ticketID != "" && match[1] != ticketID) {
		return invalid
	}
	if strings.Count(header, "\nparent ") != 1 || !strings.Contains(header, "\nparent "+base+"\n") {
		return invalid
	}
	if requireBranch {
		tip, err := p.git("", "rev-parse", "--verify", "refs/heads/"+match[2])
		if err != nil || tip != commit {
			return invalid
		}
	}
	files, err := p.git("", "diff-tree", "--no-commit-id", "-r", "--no-renames", "--name-status", base, commit, "--")
	if err != nil || files != "A\tdocs/tasks/"+match[1]+".md" {
		return invalid
	}
	patch, err := p.diff(base, commit)
	if err != nil || (ticketID != "" && patch != reviewed) || !strings.Contains(patch, "\nnew file mode 100644\n") || fmt.Sprintf("%x", sha256.Sum256([]byte(patch))) != match[4] {
		return invalid
	}
	return nil
}
