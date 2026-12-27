package publish

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/workngn/workngn-next/internal/runner"
)

func write(t *testing.T, path, value string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(value), 0700); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ALLOW_PROTOCOL=file"}
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err, string(b))
	}
	return strings.TrimSpace(string(b))
}

type fixture struct {
	Publisher
	a                      Accepted
	remote, config, marker string
}

func setup(t *testing.T) fixture {
	t.Helper()
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	repo := filepath.Join(dir, "source")
	remote := filepath.Join(dir, "remote")
	config := filepath.Join(dir, "private")
	if err := os.Mkdir(config, 0700); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "-b", "main", repo)
	write(t, filepath.Join(repo, "README"), "base")
	git(t, repo, "add", "README")
	git(t, repo, "commit", "-qm", "initial")
	git(t, dir, "clone", "-q", "--bare", "--no-local", repo, remote)
	result, err := runner.Run(t.Context(), repo, "WNG-7", "Private title", "private notes", "demo")
	if err != nil {
		t.Fatal(err)
	}
	a := Accepted{TicketID: "WNG-7", Base: result.Base, Commit: result.Commit, Patch: result.Patch}
	p := Publisher{Checkout: repo, Repository: "org/project", Base: "main", Git: filepath.Join(dir, "trusted git"), GH: filepath.Join(dir, "trusted gh"), GHConfigDir: config}
	actual, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	// Only the fixture transport can run. A destination typo cannot reach the network.
	write(t, p.Git, `#!/bin/sh
set -eu
[ -z "${GH_TOKEN:-}" ] || exit 7
export GIT_ALLOW_PROTOCOL=file
exec "`+actual+`" -c "url.file://`+remote+`.insteadOf=https://github.com/org/project.git" "$@"
`)
	write(t, p.GH, `#!/bin/sh
set -eu
[ -z "${GH_TOKEN:-}" ] && [ -z "${GITHUB_TOKEN:-}" ] || exit 7
[ "$1" = api ] && [ "$2" = --hostname ] && [ "$3" = github.com ] && [ "$4" = --method ] || exit 8
cd "$GH_CONFIG_DIR"
case "$5 $6" in
 "GET repos/org/project") cat metadata;;
 "GET repos/org/project/pulls?"*) cat pulls;;
 "POST repos/org/project/pulls")
  [ "$7" = --input ] && [ "$8" = - ] || exit 9
  cat > payload
  echo post >> count
  [ ! -e reject ] || { echo 'private fake failure' >&2; exit 1; }
  echo "[" > pulls
  cat draft >> pulls
  echo "]" >> pulls
  cat draft;;
 *) exit 10;;
esac
`)
	write(t, filepath.Join(config, "metadata"), `{"full_name":"org/project","visibility":"private","private":true,"permissions":{"push":true}}`)
	write(t, filepath.Join(config, "pulls"), "[]")
	write(t, filepath.Join(repo, "README"), "staged")
	git(t, repo, "add", "README")
	write(t, filepath.Join(repo, "README"), "dirty")
	git(t, repo, "remote", "add", "origin", "https://example.invalid/untrusted")
	marker := filepath.Join(dir, "marker")
	hooks := filepath.Join(repo, "hooks")
	if err := os.Mkdir(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pre-push", "reference-transaction"} {
		write(t, filepath.Join(hooks, name), "#!/bin/sh\ntouch '"+marker+"'\nexit 1\n")
	}
	git(t, repo, "config", "core.hooksPath", hooks)
	git(t, repo, "config", "url.https://example.invalid/.insteadOf", "https://github.com/")
	t.Setenv("GH_TOKEN", "synthetic-test")
	t.Setenv("GIT_DIR", "/not-the-repo")
	return fixture{p, a, remote, config, marker}
}

func (f fixture) draft(t *testing.T, p Preview) {
	pair := func(ref, sha string) map[string]any {
		return map[string]any{"ref": ref, "sha": sha, "repo": map[string]string{"full_name": p.Repository}}
	}
	b, _ := json.Marshal(map[string]any{"number": 42, "html_url": "https://github.com/org/project/pull/42", "state": "open", "draft": true, "head": pair(p.Head, p.Commit), "base": pair(p.Base, p.BaseSHA)})
	write(t, filepath.Join(f.config, "draft"), string(b))
}
func (f fixture) preview(t *testing.T) Preview {
	t.Helper()
	p, err := f.Preview(t.Context(), f.a)
	if err != nil {
		t.Fatal(err)
	}
	f.draft(t, p)
	return p
}

func TestApprovalAndRetry(t *testing.T) {
	f := setup(t)
	before := git(t, f.Checkout, "status", "--porcelain")
	p := f.preview(t)
	if !strings.HasSuffix(p.Patch, "\n") || !strings.Contains(p.Head, f.a.TicketID) || !strings.Contains(p.Title, f.a.TicketID) || !strings.Contains(p.Body, f.a.TicketID) {
		t.Fatal("missing exact patch newline or ticket disclosure")
	}
	if p.Patch != f.a.Patch || p.Commit != f.a.Commit || p.BaseSHA != f.a.Base || p.Visibility != "private" || p.ExistingURL != "" || p.Head == "" {
		t.Fatal("unexpected preview")
	}
	for _, a := range []Approval{{}, {Scope: p.Scope}, {Approved: true, Scope: "wrong"}} {
		if _, err := f.Publish(t.Context(), f.a, a); err == nil {
			t.Fatal("missing consent")
		}
	}
	if git(t, f.remote, "branch", "--list", "workngn/*") != "" {
		t.Fatal("wrote during preview")
	}
	for range 2 {
		url, err := f.Publish(t.Context(), f.a, Approval{Approved: true, Scope: p.Scope})
		if err != nil || url != "https://github.com/org/project/pull/42" {
			t.Fatal(url, err)
		}
	}
	if got := f.preview(t).ExistingURL; got == "" {
		t.Fatal("missing retry")
	}
	if tip := git(t, f.remote, "rev-parse", "refs/heads/"+p.Head); tip != p.Commit {
		t.Fatal(tip)
	}
	if git(t, f.remote, "rev-list", "--count", p.BaseSHA+".."+p.Commit) != "1" {
		t.Fatal("extra commits")
	}
	count, _ := os.ReadFile(filepath.Join(f.config, "count"))
	b, _ := os.ReadFile(filepath.Join(f.config, "payload"))
	var body struct {
		Base, Head, Title, Body string
		Draft                   bool
	}
	if json.Unmarshal(b, &body) != nil || body.Base != p.Base || body.Head != p.Head || !body.Draft || body.Title != p.Title || body.Body != p.Body || strings.Contains(strings.ToLower(string(b)), "private") || string(count) != "post\n" {
		t.Fatal("bad payload or repeated creation")
	}
	if _, err := os.Stat(f.marker); !os.IsNotExist(err) {
		t.Fatal("executed hook")
	}
	if git(t, f.Checkout, "status", "--porcelain") != before || git(t, f.Checkout, "rev-parse", "HEAD") != p.BaseSHA {
		t.Fatal("changed local checkout")
	}
}

func TestRejectChangedInputs(t *testing.T) {
	f := setup(t)
	p := f.preview(t)
	approval := Approval{Approved: true, Scope: p.Scope}
	for _, field := range []string{"bad destination", "base", "visibility", "patch", "ticket", "missing sha", "profile inside repo", "untrusted executable", "wrong repository"} {
		t.Run(field, func(t *testing.T) {
			publisher, a := f.Publisher, f.a
			metadata := filepath.Join(f.config, "metadata")
			original, err := os.ReadFile(metadata)
			if err != nil {
				t.Fatal(err)
			}
			defer write(t, metadata, string(original))
			switch field {
			case "bad destination":
				publisher.Repository = "https://example.invalid/a/b"
			case "base":
				publisher.Base = "../main"
			case "visibility":
				write(t, metadata, `{"full_name":"org/project","visibility":"public","private":false,"permissions":{"push":true}}`)
			case "patch":
				a.Patch += "\n"
			case "ticket":
				a.TicketID = "WNG-8"
			case "missing sha":
				a.Commit = "HEAD"
			case "profile inside repo":
				publisher.GHConfigDir = f.Checkout
			case "untrusted executable":
				publisher.GH = filepath.Join(f.Checkout, "README")
			case "wrong repository":
				write(t, metadata, strings.Replace(string(original), "org/project", "other/repo", 1))
			}
			if _, err := publisher.Publish(t.Context(), a, approval); err == nil {
				t.Fatal("published stale preview")
			}
		})
	}
	if got := git(t, f.remote, "branch", "--list", "workngn/*"); got != "" {
		t.Fatal("unexpected push")
	}
}

func TestOnlyOneReviewedChange(t *testing.T) {
	f := setup(t)
	git(t, f.Checkout, "commit", "-qm", "unrelated revision")
	other := git(t, f.Checkout, "rev-parse", "HEAD")
	// Same final tree and patch, different history.
	tree := git(t, f.Checkout, "rev-parse", f.a.Commit+"^{tree}")
	for _, args := range [][]string{{"-p", other}, {"-p", f.a.Base, "-p", other}} {
		a := f.a
		a.Commit = git(t, f.Checkout, append([]string{"commit-tree", tree, "-m", "other"}, args...)...)
		if _, err := f.Preview(t.Context(), a); err == nil {
			t.Fatal("accepted extra history")
		}
	}
	// One parent but another modified path in the very same commit.
	edit, err := runner.Run(t.Context(), f.Checkout, "WNG-7", "Private title", "private notes", "demo")
	if err != nil {
		t.Fatal(err)
	}
	f.a.Commit = git(t, f.Checkout, "commit-tree", edit.Commit+"^{tree}", "-p", f.a.Base, "-m", "two files")
	f.a.Patch = git(t, f.Checkout, "diff", "--full-index", f.a.Base, f.a.Commit) + "\n"
	if _, err := f.Preview(t.Context(), f.a); err == nil {
		t.Fatal("accepted extra files")
	}
}

func TestRemoteMoved(t *testing.T) {
	f := setup(t)
	p := f.preview(t)
	other := git(t, f.remote, "commit-tree", f.a.Base+"^{tree}", "-p", f.a.Base, "-m", "branch moved")
	git(t, f.remote, "update-ref", "refs/heads/main", other)
	if _, err := f.Publish(t.Context(), f.a, Approval{Approved: true, Scope: p.Scope}); err == nil {
		t.Fatal("accepted moved base")
	}
	git(t, f.remote, "update-ref", "refs/heads/main", f.a.Base)
	git(t, f.remote, "update-ref", "refs/heads/"+p.Head, f.a.Base)
	if _, err := f.Publish(t.Context(), f.a, Approval{Approved: true, Scope: p.Scope}); err == nil {
		t.Fatal("overwrote existing branch")
	}
	if git(t, f.remote, "rev-parse", p.Head) != f.a.Base {
		t.Fatal("advanced existing branch")
	}
}

func TestRecoverAfterCreateFailure(t *testing.T) {
	f := setup(t)
	p := f.preview(t)
	blocked := filepath.Join(f.config, "reject")
	write(t, blocked, "x")
	if _, err := f.Publish(t.Context(), f.a, Approval{Approved: true, Scope: p.Scope}); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal("did not handle failed draft safely")
	}
	if tip := git(t, f.remote, "rev-parse", p.Head); tip != f.a.Commit {
		t.Fatal("missing pushed tip")
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	again := f.preview(t)
	if p.Head != again.Head || again.ExistingURL != "" {
		t.Fatal("did not reuse matching branch")
	}
	if _, err := f.Publish(t.Context(), f.a, Approval{Approved: true, Scope: again.Scope}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(f.config, "pulls")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{{`"draft":true`, `"draft":false`}, {"https://github.com/", "https://example.invalid/"}, {"org/project", "another/project"}, {p.Commit, p.BaseSHA}, {"open", "closed"}} {
		altered := strings.ReplaceAll(string(raw), change[0], change[1])
		if altered == string(raw) {
			t.Fatal("fixture changed")
		}
		write(t, file, altered)
		if _, err := f.Preview(t.Context(), f.a); err == nil {
			t.Fatal("accepted conflicting draft")
		}
	}
}

// Reuse an accepted tree, parent and diff with unexpected private metadata.
func TestPublicationMetadata(t *testing.T) {
	f := setup(t)
	commit := git(t, f.Checkout, "cat-file", "commit", f.a.Commit) + "\n"
	file := filepath.Join(filepath.Dir(f.config), "raw")
	for _, change := range []string{
		strings.Replace(commit, "author Workngn Demo", "author Someone Else", 1),
		strings.Replace(commit, "committer Workngn Demo", "committer Someone Else", 1),
		strings.ReplaceAll(commit, "demo@workngn.invalid", "unrelated@example.invalid"),
		strings.Replace(commit, "\n\n", "\nextra private\n\n", 1),
		commit + "additional notes\n",
	} {
		if change == commit {
			t.Fatal("stale test fixture")
		}
		write(t, file, change)
		a := f.a
		a.Commit = git(t, f.Checkout, "hash-object", "-w", "-t", "commit", file)
		if _, err := f.Preview(t.Context(), a); err == nil {
			t.Fatal("unexpected commit metadata was publishable")
		}
	}
	// Simulate the corresponding Workngn Codex receipt for the same brief.
	codex := strings.ReplaceAll(commit, "Workngn Demo <demo@workngn.invalid>", "Workngn <workngn@workngn.invalid>") + "Source: Codex\n"
	write(t, file, codex)
	f.a.Commit = git(t, f.Checkout, "hash-object", "-w", "-t", "commit", file)
	f.preview(t)
}
