// Package publish opens owner-approved GitHub drafts for individual accepted
// task briefs or selected source edits. The caller authenticates the owner and supplies persisted review
// data. No path, executable, destination or patch comes from the approval form.
package publish

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/workngn/workngn-next/internal/runner"
)

type Publisher struct {
	Checkout, Repository, Base string
	Git, GH, GHConfigDir       string
}

type Accepted struct {
	TicketID, Base, Commit, Patch string
	// Path and Blob identify the original source for a single-file edit.
	Path, Blob string
	// Populated only from the private desktop acceptance record.
	manualDir, manualScope string
	manualFiles            []runner.HandoffFile
	codexFiles             []runner.EditFile
}

func (a Accepted) isEdit() bool { return a.Path != "" || a.manualFiles != nil || a.codexFiles != nil }

func (a Accepted) selection() []runner.HandoffFile {
	if a.codexFiles == nil {
		return a.manualFiles
	}
	files := make([]runner.HandoffFile, len(a.codexFiles))
	for i, f := range a.codexFiles {
		files[i] = runner.HandoffFile{Path: f.Path, Blob: f.Blob}
	}
	return files
}

func (a Accepted) names() string {
	files := a.selection()
	if files == nil {
		return a.Path
	}
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.Path
	}
	return strings.Join(paths, ", ")
}

type PublishedFile struct {
	Unchanged bool   `json:"unchanged,omitempty"`
	Path      string `json:"path"`
	Content   string `json:"content"`
}

type Approval struct {
	Scope    string
	Approved bool
	desktop  *Preview
}

type Preview struct {
	Coordinated bool            `json:"coordinated,omitempty"`
	Files       []PublishedFile `json:"files,omitempty"`
	Path        string          `json:"path"`
	Content     string          `json:"content"`
	Metadata    string          `json:"metadata"`
	Repository  string          `json:"repository"`
	Visibility  string          `json:"visibility"`
	Base        string          `json:"base"`
	BaseSHA     string          `json:"baseSHA"`
	Head        string          `json:"head"`
	Commit      string          `json:"commit"`
	Patch       string          `json:"patch"`
	Title       string          `json:"title"`
	Body        string          `json:"body"`
	Scope       string          `json:"scope"`
	ExistingURL string          `json:"existingURL,omitempty"`
}

// Preview reads GitHub metadata and downloads the selected base. It never
// pushes the local commit or creates a draft.
func (p Publisher) Preview(ctx context.Context, a Accepted) (Preview, error) {
	return p.run(ctx, a, nil, nil)
}

// Publish repeats all checks. The caller must consume approval once. A fresh
// preview can safely resume a partial publication on the same branch.
func (p Publisher) Publish(ctx context.Context, a Accepted, approval Approval) (string, error) {
	if !approval.Approved || !sha256Hex(approval.Scope) {
		return "", errApproval
	}
	result, err := p.run(ctx, a, &approval, nil)
	if err != nil {
		return "", err
	}
	return result.ExistingURL, nil
}

func sha256Hex(s string) bool { return len(s) == 64 && strings.Trim(s, "0123456789abcdef") == "" }

func (p Publisher) run(ctx context.Context, a Accepted, approval *Approval, recheck func(context.Context) error) (Preview, error) {
	var empty Preview
	if a.codexFiles != nil && approval != nil {
		return empty, errCoordinated
	}
	if err := p.validate(a); err != nil {
		return empty, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if a.isEdit() {
		patch, err := a.editPatch(ctx, p.Checkout, true)
		if err != nil || patch != a.Patch {
			return empty, errHistory
		}
	} else if a.Blob != "" {
		return empty, errHistory
	}
	dir, err := os.MkdirTemp("/tmp", "workngn-publish-")
	if err != nil {
		return empty, errConfig
	}
	defer os.RemoveAll(dir)
	w := workspace{p, ctx, dir}
	if _, err = w.git("", "init", "--bare", "--quiet", "--template=", "."); err != nil {
		return empty, errConfig
	}
	if _, err = w.git("", "check-ref-format", "refs/heads/"+p.Base); err != nil {
		return empty, errConfig
	}
	visibility, err := w.visibility()
	if err != nil {
		return empty, err
	}
	v := Preview{Repository: p.Repository, Visibility: visibility, Base: p.Base, BaseSHA: a.Base, Commit: a.Commit, Patch: a.Patch,
		Head: "workngn/" + a.TicketID + "-" + a.Commit, Title: "Review task brief " + a.TicketID, Body: "Review the accepted task brief for " + a.TicketID + "."}
	if a.isEdit() {
		v.Title = "Review source edit " + a.TicketID
		if a.manualScope != "" {
			v.Title = "Review manual source edit " + a.TicketID
		}
		v.Body = "Review the accepted change to `" + a.Path + "` for " + a.TicketID + "."
		if a.codexFiles != nil {
			v.Coordinated = true
			v.Title = "Review coordinated Codex edit " + a.TicketID
		}
		if a.manualFiles != nil || a.codexFiles != nil {
			v.Body = "Review the accepted changes for " + a.TicketID + "."
		}
	}
	if v.Head == p.Base {
		return empty, errConfig
	}
	if err = w.verify(a, &v); err != nil {
		return empty, err
	}
	if !v.Coordinated {
		raw, _ := json.Marshal([]any{"workngn-draft-v1", p, v})
		v.Scope = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	if approval != nil && (!approval.Approved || approval.Scope != v.Scope) {
		return empty, errApproval
	}
	exists, err := w.refs(v)
	if err != nil {
		return empty, err
	}
	v.ExistingURL, err = w.lookup(v)
	if err != nil || (!exists && v.ExistingURL != "") {
		return empty, errDestination
	}
	// Destination checks can take time. The workspace lock does not stop an
	// external editor from changing a handoff after confirmation.
	supervised := approval != nil && approval.desktop != nil
	if supervised && v.ExistingURL != approval.desktop.ExistingURL {
		return empty, errDestination
	}
	livePreview := approval == nil && recheck != nil
	if livePreview || supervised {
		if current, err := w.lookup(v); err != nil || current != v.ExistingURL {
			return empty, errDestination
		}
	}
	if livePreview || supervised || approval != nil && a.manualFiles != nil && v.ExistingURL == "" {
		if visibility, err := w.visibility(); err != nil || visibility != v.Visibility {
			return empty, errDestination
		}
		if current, err := w.refs(v); err != nil || current != exists {
			return empty, errDestination
		}
	}
	if recheck != nil {
		if err := recheck(ctx); err != nil {
			return empty, err
		}
	} else if approval != nil && a.manualScope != "" {
		patch, err := a.editPatch(ctx, p.Checkout, true)
		if err != nil || patch != a.Patch {
			return empty, errHistory
		}
	}
	if approval == nil || v.ExistingURL != "" {
		return v, nil
	}
	if !exists {
		if _, err = w.git("", "push", "--porcelain", "--no-verify", "--no-follow-tags", w.url(), a.Commit+":refs/heads/"+v.Head); err != nil {
			return empty, errDelivery
		}
	}
	if ok, err := w.refs(v); err != nil || !ok {
		return empty, errDelivery
	}
	if supervised {
		if visibility, err := w.visibility(); err != nil || visibility != v.Visibility {
			return empty, errDelivery
		}
		if existing, err := w.lookup(v); err != nil || existing != "" {
			return empty, errDelivery
		}
		if err := recheck(ctx); err != nil {
			return empty, errDelivery
		}
	}
	v.ExistingURL, err = w.create(v)
	if err != nil {
		return empty, errDelivery
	}
	return v, nil
}

// Rebuild the exact commit in a fresh bare repo from the remote base plus
// the accepted regular files. Other local objects are never available to git push.
func (w workspace) verify(a Accepted, v *Preview) error {
	if _, err := w.git("", "fetch", "--no-tags", "--no-recurse-submodules", "--depth=1", w.url(), "refs/heads/"+w.Base+":refs/heads/base"); err != nil {
		return errDestination
	}
	base, err := w.git("", "rev-parse", "refs/heads/base")
	if err != nil || strings.TrimSpace(base) != a.Base {
		return errHistory
	}
	commit, err := w.read("commit", a.Commit)
	if err != nil || !knownMetadata(a, commit) {
		return errHistory
	}
	selected := a.selection()
	if selected == nil {
		path := a.Path
		if !a.isEdit() {
			path = "docs/tasks/" + a.TicketID + ".md"
		}
		selected = []runner.HandoffFile{{Path: path, Blob: a.Blob}}
	}
	if _, err = w.git("", "read-tree", a.Base); err != nil {
		return errHistory
	}
	for _, file := range selected {
		if a.isEdit() {
			original, err := w.git("", "ls-tree", "-z", a.Base, "--", file.Path)
			if err != nil || original != "100644 blob "+file.Blob+"\t"+file.Path+"\x00" {
				return errHistory
			}
		}
		data, err := w.read("blob", a.Commit+":"+file.Path)
		if err != nil || len(data) == 0 || len(data) > 64<<10 || strings.ContainsRune(data, 0) || !utf8.ValidString(data) {
			return errHistory
		}
		blob, err := w.git(data, "hash-object", "-w", "--no-filters", "--stdin")
		if err != nil {
			return errHistory
		}
		id := strings.TrimSpace(blob)
		if id == file.Blob {
			if v.Coordinated {
				v.Files = append(v.Files, PublishedFile{Path: file.Path, Content: data, Unchanged: true})
			}
			continue
		}
		if _, err = w.git("", "update-index", "--add", "--cacheinfo", "100644", id, file.Path); err != nil {
			return errHistory
		}
		if a.manualFiles != nil || v.Coordinated {
			v.Files = append(v.Files, PublishedFile{Path: file.Path, Content: data})
		} else {
			v.Path, v.Content = file.Path, data
		}
	}
	if v.Path == "" && len(v.Files) == 0 {
		return errHistory
	}
	tree, err := w.git("", "write-tree")
	if err != nil || !strings.HasPrefix(commit, "tree "+tree) {
		return errHistory
	}
	oid, err := w.git(commit, "hash-object", "-w", "-t", "commit", "--stdin")
	if err != nil || strings.TrimSpace(oid) != a.Commit {
		return errHistory
	}
	parents, err := w.git("", "rev-list", "--parents", a.Base+".."+a.Commit)
	if err != nil || strings.TrimSpace(parents) != a.Commit+" "+a.Base {
		return errHistory
	}
	patch, err := w.git("", "diff-tree", "--no-commit-id", "--no-ext-diff", "--no-textconv", "--no-renames", "--no-color", "--full-index", "--text", "-r", "-p", a.Base, a.Commit, "--")
	if err != nil || patch != a.Patch {
		return errHistory
	}
	if !a.isEdit() && !strings.HasPrefix(patch, "diff --git a/"+v.Path+" b/"+v.Path+"\nnew file mode 100644\n") {
		return errHistory
	}
	v.Metadata = commit
	return nil
}

// Missing head is allowed only before pushing. Refuse any competing tip.
func (w workspace) refs(v Preview) (bool, error) {
	base, head := "refs/heads/"+v.Base, "refs/heads/"+v.Head
	lines, err := w.git("", "ls-remote", "--refs", "--heads", w.url(), base, head)
	if err != nil {
		return false, errDestination
	}
	var found, exists bool
	for line := range strings.SplitSeq(strings.TrimSpace(lines), "\n") {
		switch line {
		case v.BaseSHA + "\t" + base:
			found = true
		case v.Commit + "\t" + head:
			exists = true
		default:
			return false, errDestination
		}
	}
	if !found {
		return false, errDestination
	}
	return exists, nil
}

var stamp = regexp.MustCompile(`^[0-9]{10} [+-][0-9]{4}$`)
var nonce = regexp.MustCompile(`^[0-9a-f]{16}$`)

// Publishing a commit reveals its headers and message as well as its tree.
// Accept only the two exact identity and receipt formats used by Workngn.
func knownMetadata(a Accepted, commit string) bool {
	header, message, ok := strings.Cut(commit, "\n\n")
	lines := strings.Split(header, "\n")
	if !ok || len(lines) != 4 || lines[1] != "parent "+a.Base {
		return false
	}
	identity := "Workngn Demo <demo@workngn.invalid> "
	if a.isEdit() {
		identity = "Workngn <workngn@workngn.invalid> "
	} else if strings.HasSuffix(message, "Source: Codex\n") {
		identity = "Workngn <workngn@workngn.invalid> "
		message = strings.TrimSuffix(message, "Source: Codex\n")
	}
	for i, prefix := range []string{"author ", "committer "} {
		date, ok := strings.CutPrefix(lines[i+2], prefix+identity)
		if !ok || !stamp.MatchString(date) {
			return false
		}
	}
	prefix := "Add task brief for " + a.TicketID + "\n\n"
	if a.isEdit() {
		prefix = "Edit " + a.names() + " for " + a.TicketID + "\n\nSource: "
		if a.manualScope != "" {
			prefix += "Manual\nHandoff: " + a.manualScope + "\n"
		} else {
			prefix += "Codex\n"
		}
	}
	rest, ok := strings.CutPrefix(message, prefix+"Branch: workngn/"+a.TicketID+"-")
	branchID, receipt, hasReceipt := strings.Cut(rest, "\n")
	return ok && hasReceipt && nonce.MatchString(branchID) && receipt == fmt.Sprintf("Patch: %x\n", sha256.Sum256([]byte(a.Patch)))
}
