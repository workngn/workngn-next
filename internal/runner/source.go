package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

const MaxSourceBytes = 32 << 10

// Source is a transient owner preview, never a stored ticket or a client
// submission. Keep the original value on the server until the owner approves.
type Source struct {
	Path      string `json:"path"`
	Base      string `json:"base"`
	Blob      string `json:"blob"`
	Content   string `json:"content"`
	selection string
}

var (
	errSource   = errors.New("choose a tracked, non-sensitive source file with regular permissions and up to 32 KiB of UTF-8 text")
	errStale    = errors.New("the selected source or revision changed. Create a ticket for the current revision")
	sourceName  = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9_-]*/)*[a-zA-Z][a-zA-Z0-9_-]*(\.[a-zA-Z0-9_-]+)*\.(go|js|ts|tsx|css)$`)
	privateName = regexp.MustCompile(`(?i)secret|credential|private|passwd|password|passphrase|id_rsa|id_ed25519|token|auth|cookie|session|config|settings|vault|key|cert|ssh|keystore|dotenv|(^|[/_.-])(env|seeds?|vendor|node_modules|build|dist|fixtures?|testdata|generated|pem)([/_.-]|$)`)
	// A conservative screen for common credential formats, not a substitute
	// for reviewing the complete text before disclosure.
	privateText = regexp.MustCompile(`(?i)-----BEGIN [^\n]*PRIVATE KEY|(?:password|passwd|secret|credential|token|api[_-]?key|access[_-]?key|private[_-]?key|authorization)["'\s]*[:=]|bearer\s+\S+|(?:sk-|gh[pousr]_|github_pat_|xox[baprs]-)[a-z0-9_-]{12,}|AKIA[A-Z0-9]{16}|[a-z]+://[^\s/]+:[^\s/]+@|eyJ[a-z0-9_-]{8,}\.eyJ`)
)

func eligible(path string) bool {
	return len(path) <= 240 && sourceName.MatchString(path) && !privateName.MatchString(path)
}

func sourceText(text string) bool {
	if len(text) > MaxSourceBytes || strings.TrimSpace(text) == "" || !utf8.ValidString(text) || privateText.MatchString(text) {
		return false
	}
	for _, r := range text {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)) {
			return false
		}
	}
	return true
}

// SelectSource never opens working-tree file contents, including staged edits.
func SelectSource(ctx context.Context, repo, path string) (Source, error) {
	if !eligible(path) {
		return Source{}, errSource
	}
	p, err := open(ctx, repo)
	if err != nil {
		return Source{}, err
	}
	defer os.RemoveAll(p.scratch)
	return p.selected(path)
}

func (p *project) selected(path string) (Source, error) {
	if !eligible(path) {
		return Source{}, errSource
	}
	head, err := p.git("", "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || !oid.MatchString(head) {
		return Source{}, errSource
	}
	file := p.dir
	target := filepath.Join(p.dir, path)
	for part := range strings.SplitSeq(path, "/") {
		file = filepath.Join(file, part)
		info, err := os.Lstat(file)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return Source{}, errSource
		}
		if file == target && (!info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1) {
			return Source{}, errSource
		}
	}
	return p.fromTree(head, path)
}

// Walk one component at a time to exclude links, submodules and ambiguous
// names, including case aliases when a checkout is later opened on a Mac.
func (p *project) fromTree(revision, path string) (Source, error) {
	tree := revision
	parts := strings.Split(path, "/")
	for i, name := range parts {
		entries, err := p.git("", "ls-tree", "-z", tree)
		if err != nil {
			return Source{}, errSource
		}
		mode := "040000 tree "
		if i == len(parts)-1 {
			mode = "100644 blob "
		}
		tree = ""
		for row := range strings.SplitSeq(entries, "\x00") {
			header, file, found := strings.Cut(row, "\t")
			if !found || !strings.EqualFold(file, name) {
				continue
			}
			hash, valid := strings.CutPrefix(header, mode)
			if tree != "" || file != name || !valid || !oid.MatchString(hash) {
				return Source{}, errSource
			}
			tree = hash
		}
		if tree == "" {
			return Source{}, errSource
		}
	}
	size, err := p.git("", "cat-file", "-s", tree)
	n, parseErr := strconv.Atoi(size)
	if err != nil || parseErr != nil || n <= 0 || n > MaxSourceBytes {
		return Source{}, errSource
	}
	content, err := p.git("", "cat-file", "blob", tree)
	// The Git helper strips one trailing newline from command output. Recover
	// it only when the actual blob size says it belonged to the source.
	if len(content)+1 == n {
		content += "\n"
	}
	if err != nil || len(content) != n || !sourceText(content) {
		return Source{}, errSource
	}
	return Source{Path: path, Base: revision, Blob: tree, Content: content, selection: filepath.Join(p.dir, path)}, nil
}
