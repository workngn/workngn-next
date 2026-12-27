package runner

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// RecordEdit accepts only a complete replacement for the file the owner
// selected. Neither a filename nor a patch command comes from the model.
func RecordEdit(ctx context.Context, repo, ticketID string, source Source, replacement string) (Result, error) {
	return recordEdit(ctx, repo, ticketID, source, replacement, "Codex")
}

func recordEdit(ctx context.Context, repo, ticketID string, source Source, replacement, origin string) (Result, error) {
	if !ticket.MatchString(ticketID) || !sourceText(replacement) || source.Content == replacement {
		return Result{}, errors.New("the replacement must be different, non-sensitive UTF-8 source of up to 32 KiB")
	}
	p, err := open(ctx, repo)
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(p.scratch)
	p.generated = true
	current, err := p.selected(source.Path)
	if err != nil || current != source {
		return Result{}, errStale
	}
	if _, err := p.git("", "read-tree", source.Base); err != nil {
		return Result{}, err
	}
	blob, err := p.git(replacement, "hash-object", "-w", "--no-filters", "--stdin")
	if err != nil || !oid.MatchString(blob) {
		return Result{}, errors.New("cannot store the proposed text")
	}
	if _, err = p.git("", "update-index", "--cacheinfo", "100644", blob, source.Path); err != nil {
		return Result{}, err
	}
	tree, err := p.git("", "write-tree")
	if err != nil {
		return Result{}, err
	}
	patch, err := p.checkedPatch(source, tree, blob)
	if err != nil {
		return Result{}, err
	}
	var suffix [8]byte
	rand.Read(suffix[:])
	branch := fmt.Sprintf("workngn/%s-%x", ticketID, suffix)
	message := editMessage(ticketID, source.Path, branch, patch, origin)
	commit, err := p.git(message+"\n", "commit-tree", tree, "-p", source.Base)
	if err != nil || !oid.MatchString(commit) {
		return Result{}, errors.New("cannot create the proposed commit")
	}
	if head, err := p.git("", "rev-parse", "--verify", "HEAD^{commit}"); err != nil || head != source.Base {
		return Result{}, errStale
	}
	if _, err := p.git("", "update-ref", "--no-deref", "refs/heads/"+branch, commit, strings.Repeat("0", len(commit))); err != nil {
		return Result{}, err
	}
	return Result{Base: source.Base, Commit: commit, Patch: patch, Log: "Proposed an edit to " + source.Path + " on local branch " + branch + ". Review the diff before accepting. The checkout is unchanged."}, nil
}

func editMessage(id, path, branch, patch, origin string) string {
	return fmt.Sprintf("Edit %s for %s\n\nSource: %s\nBranch: %s\nPatch: %x", path, id, origin, branch, sha256.Sum256([]byte(patch)))
}

var errEdit = errors.New("the reviewed source change or its revision no longer matches")
var editBranch = regexp.MustCompile(`^workngn/(` + ticketPattern + `)-[0-9a-f]{16}$`)

func (p *project) checkedPatch(before Source, after, blob string) (string, error) {
	changes, err := p.git("", "diff-tree", "--no-commit-id", "--no-renames", "--raw", "--no-abbrev", "-z", "-r", before.Base, after, "--")
	expected := ":100644 100644 " + before.Blob + " " + blob + " M\x00" + before.Path + "\x00"
	if err != nil || changes != expected {
		return "", errEdit
	}
	return p.diff(before.Base, after)
}

// EditPatch reconstructs the diff from Git for the owner without keeping copies
// of the project's source in the ordinary ticket history. Historical review
// works after a branch moves. Acceptance also checks its tip and the checkout.
func EditPatch(ctx context.Context, repo, ticketID, path, base, commit string, requireBranch bool) (string, error) {
	return editPatch(ctx, repo, ticketID, path, base, commit, requireBranch, "Codex")
}

func editPatch(ctx context.Context, repo, ticketID, path, base, commit string, requireBranch bool, origin string) (string, error) {
	if !eligible(path) || !ticket.MatchString(ticketID) || !oid.MatchString(base) || !oid.MatchString(commit) || len(base) != len(commit) || base == commit {
		return "", errEdit
	}
	p, err := open(ctx, repo)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(p.scratch)
	size, err := p.git("", "cat-file", "-s", commit)
	n, parse := strconv.Atoi(size)
	if err != nil || parse != nil || n <= 0 || n > 4096 {
		return "", errEdit
	}
	metadata, err := p.git("", "cat-file", "commit", commit)
	header, message, found := strings.Cut(metadata, "\n\n")
	if err != nil || !found || strings.Count(header, "\nparent ") != 1 || !strings.Contains(header, "\nparent "+base+"\n") {
		return "", errEdit
	}
	_, suffix, _ := strings.Cut(message, "\nBranch: ")
	branch, _, _ := strings.Cut(suffix, "\n")
	if parts := editBranch.FindStringSubmatch(branch); parts == nil || parts[1] != ticketID {
		return "", errEdit
	}
	before, err := p.fromTree(base, path)
	if err != nil {
		return "", errEdit
	}
	after, err := p.fromTree(commit, path)
	if err != nil {
		return "", errEdit
	}
	patch, err := p.checkedPatch(before, commit, after.Blob)
	if err != nil || message != editMessage(ticketID, path, branch, patch, origin) {
		return "", errEdit
	}
	if requireBranch {
		current, err := p.selected(path)
		if err != nil || before != current {
			return "", errStale
		}
		tip, err := p.git("", "rev-parse", "--verify", "refs/heads/"+branch)
		if err != nil || tip != commit {
			return "", errEdit
		}
	}
	return patch, nil
}

func VerifyEdit(ctx context.Context, repo, ticketID, path, base, commit, patch string, requireBranch bool) error {
	actual, err := EditPatch(ctx, repo, ticketID, path, base, commit, requireBranch)
	if err != nil {
		return err
	}
	if patch != actual {
		return errEdit
	}
	return nil
}

// ReviewedSource retrieves the exact proposed bytes, never the working copy.
// Check both the original base and the proposal's own branch before reuse.
func ReviewedSource(ctx context.Context, repo, ticketID, path, base, commit string) (Source, error) {
	if _, err := EditPatch(ctx, repo, ticketID, path, base, commit, true); err != nil {
		return Source{}, err
	}
	p, err := open(ctx, repo)
	if err != nil {
		return Source{}, err
	}
	defer os.RemoveAll(p.scratch)
	return p.fromTree(commit, path)
}

// ValidFeedback applies the same sensitive-text and control-character checks
// as a file preview before storing an owner's revision request.
func ValidFeedback(text string) bool { return len(text) <= 4096 && sourceText(text) }
