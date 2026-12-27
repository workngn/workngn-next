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
	return recordEdit(ctx, repo, ticketID, []Source{source}, []string{replacement}, "Codex")
}

func recordEdit(ctx context.Context, repo, ticketID string, sources []Source, texts []string, origin string) (Result, error) {
	if !ticket.MatchString(ticketID) || len(sources) == 0 || len(sources) != len(texts) {
		return Result{}, errEdit
	}
	paths := make([]string, len(sources))
	changed := false
	for i, s := range sources {
		paths[i] = s.Path
		if !sourceText(texts[i]) || s.Base != sources[0].Base {
			return Result{}, errEdit
		}
		changed = changed || texts[i] != s.Content
	}
	if !changed || !validPaths(paths) {
		return Result{}, errors.New("provide a change to the selected non-sensitive UTF-8 source of up to 32 KiB per file")
	}
	base := sources[0].Base
	p, err := open(ctx, repo)
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(p.scratch)
	p.generated = true
	for _, s := range sources {
		if current, err := p.selected(s.Path); err != nil || current != s {
			return Result{}, errStale
		}
	}
	if _, err := p.git("", "read-tree", base); err != nil {
		return Result{}, err
	}
	blobs := make([]string, len(sources))
	for i, s := range sources {
		if s.Content == texts[i] {
			blobs[i] = s.Blob
			continue
		}
		blob, err := p.git(texts[i], "hash-object", "-w", "--no-filters", "--stdin")
		if err != nil || !oid.MatchString(blob) {
			return Result{}, errors.New("cannot store the proposed text")
		}
		if _, err = p.git("", "update-index", "--cacheinfo", "100644", blob, s.Path); err != nil {
			return Result{}, err
		}
		blobs[i] = blob
	}
	tree, err := p.git("", "write-tree")
	if err != nil {
		return Result{}, err
	}
	patch, err := p.checkedPatch(sources, tree, blobs)
	if err != nil {
		return Result{}, err
	}
	var suffix [8]byte
	rand.Read(suffix[:])
	branch := fmt.Sprintf("workngn/%s-%x", ticketID, suffix)
	names := strings.Join(paths, ", ")
	message := editMessage(ticketID, names, branch, patch, origin)
	commit, err := p.git(message+"\n", "commit-tree", tree, "-p", base)
	if err != nil || !oid.MatchString(commit) {
		return Result{}, errors.New("cannot create the proposed commit")
	}
	if head, err := p.git("", "rev-parse", "--verify", "HEAD^{commit}"); err != nil || head != base {
		return Result{}, errStale
	}
	if _, err := p.git("", "update-ref", "--no-deref", "refs/heads/"+branch, commit, strings.Repeat("0", len(commit))); err != nil {
		return Result{}, err
	}
	return Result{Base: base, Commit: commit, Patch: patch, Log: "Proposed an edit to " + names + " on local branch " + branch + ". Review the diff before accepting. The checkout is unchanged."}, nil
}

func editMessage(id, path, branch, patch, origin string) string {
	return fmt.Sprintf("Edit %s for %s\n\nSource: %s\nBranch: %s\nPatch: %x", path, id, origin, branch, sha256.Sum256([]byte(patch)))
}

var errEdit = errors.New("the reviewed source change or its revision no longer matches")
var editBranch = regexp.MustCompile(`^workngn/(` + ticketPattern + `)-[0-9a-f]{16}$`)

func validPaths(paths []string) bool {
	if len(paths) == 0 || len(paths) > 8 {
		return false
	}
	seen := map[string]bool{}
	for _, path := range paths {
		if !eligible(path) || seen[strings.ToLower(path)] {
			return false
		}
		seen[strings.ToLower(path)] = true
	}
	return true
}

// Require exactly the changed subset. Git may return paths in a different
// order from the owner's selection. Additions, deletions and mode changes fail.
func (p *project) checkedPatch(before []Source, after string, blobs []string) (string, error) {
	expected := map[string]string{}
	for i, s := range before {
		if s.Blob != blobs[i] {
			expected[s.Path] = ":100644 100644 " + s.Blob + " " + blobs[i] + " M"
		}
	}
	base := before[0].Base
	changes, err := p.git("", "diff-tree", "--no-commit-id", "--no-renames", "--raw", "--no-abbrev", "-z", "-r", base, after, "--")
	rows := strings.Split(changes, "\x00")
	if err != nil || len(expected) == 0 || len(rows) != 2*len(expected)+1 || rows[len(rows)-1] != "" {
		return "", errEdit
	}
	for i := 0; i < len(rows)-1; i += 2 {
		if meta, ok := expected[rows[i+1]]; !ok || meta != rows[i] {
			return "", errEdit
		}
		delete(expected, rows[i+1])
	}
	return p.diff(base, after)
}

// EditPatch reconstructs the diff from Git for the owner without keeping copies
// of the project's source in the ordinary ticket history. Historical review
// works after a branch moves. Acceptance also checks its tip and the checkout.
func EditPatch(ctx context.Context, repo, ticketID, path, base, commit string, requireBranch bool) (string, error) {
	return editPatch(ctx, repo, ticketID, []string{path}, base, commit, requireBranch, "Codex", nil)
}

func editPatch(ctx context.Context, repo, ticketID string, paths []string, base, commit string, requireBranch bool, origin string, expectedTexts []string) (string, error) {
	return inspectEdit(ctx, repo, ticketID, paths, base, commit, requireBranch, origin, expectedTexts, nil)
}

func inspectEdit(ctx context.Context, repo, ticketID string, paths []string, base, commit string, requireBranch bool, origin string, expectedTexts []string, selected *coordinatedReview) (string, error) {
	if !validPaths(paths) || expectedTexts != nil && len(expectedTexts) != len(paths) || !ticket.MatchString(ticketID) || !oid.MatchString(base) || !oid.MatchString(commit) || len(base) != len(commit) || base == commit {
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
	before := make([]Source, len(paths))
	blobs := make([]string, len(paths))
	for i, path := range paths {
		if requireBranch {
			before[i], err = p.selected(path)
			if err != nil || before[i].Base != base {
				return "", errStale
			}
		} else {
			before[i], err = p.fromTree(base, path)
			if err != nil {
				return "", errEdit
			}
		}
		after, err := p.fromTree(commit, path)
		if err != nil || expectedTexts != nil && expectedTexts[i] != after.Content {
			return "", errEdit
		}
		if selected != nil {
			if selected.files[i].Blob != before[i].Blob {
				return "", errEdit
			}
			selected.after = append(selected.after, after)
		}
		blobs[i] = after.Blob
	}
	if selected != nil && (!BoundedSources(before) || !BoundedSources(selected.after)) {
		return "", errEdit
	}
	patch, err := p.checkedPatch(before, commit, blobs)
	if err != nil || message != editMessage(ticketID, strings.Join(paths, ", "), branch, patch, origin) {
		return "", errEdit
	}
	if requireBranch {
		if head, err := p.git("", "rev-parse", "--verify", "HEAD^{commit}"); err != nil || head != base {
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
