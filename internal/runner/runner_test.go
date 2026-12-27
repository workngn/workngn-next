package runner

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Test", "-c", "user.email=test@example.invalid"}, args...)...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ALLOW_PROTOCOL="}
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v %s", args, err, b)
	}
	return strings.TrimSpace(string(b))
}
func put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0700); err != nil {
		t.Fatal(err)
	}
}
func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	put(t, filepath.Join(dir, "README.md"), "initial\n")
	git(t, dir, "add", "README.md")
	git(t, dir, "commit", "-qm", "initial")
	return dir
}
func demo(t *testing.T, dir string) Result {
	t.Helper()
	r, err := Run(t.Context(), dir, "WNG-1", "Plan next steps", "Review this first.\n\nNo changes yet.", "demo")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestIsolatedReview(t *testing.T) {
	dir := fixture(t)
	put(t, filepath.Join(dir, "README.md"), "staged\n")
	git(t, dir, "add", "README.md")
	put(t, filepath.Join(dir, "README.md"), "unsaved\n")
	put(t, filepath.Join(dir, "local"), "only here")
	before := git(t, dir, "status", "--porcelain")
	index := git(t, dir, "write-tree")
	base := git(t, dir, "rev-parse", "HEAD")
	hooks := t.TempDir()
	marker := filepath.Join(hooks, "ran")
	for _, name := range []string{"pre-commit", "post-checkout", "reference-transaction", "post-commit"} {
		put(t, filepath.Join(hooks, name), "#!/bin/sh\ntouch '"+marker+"'\nexit 1\n")
	}
	git(t, dir, "config", "core.hooksPath", hooks)
	git(t, dir, "config", "diff.external", "false")
	t.Setenv("GIT_DIR", "/not-this-project")
	t.Setenv("GIT_INDEX_FILE", filepath.Join(hooks, "bad-index"))
	r := demo(t, dir)
	if r.Base != base || r.Commit == base || !strings.Contains(r.Patch, "+# Plan next steps") || !strings.Contains(r.Patch, "+Review this first.") || strings.Contains(r.Patch, "README.md") {
		t.Fatal(r)
	}
	if files := git(t, dir, "diff", "--name-only", base, r.Commit); files != "docs/tasks/WNG-1.md" {
		t.Fatal(files)
	}
	if err := Accept(t.Context(), dir, base, r.Commit); err != nil {
		t.Fatal(err)
	}
	second := demo(t, dir)
	if second.Commit == r.Commit {
		t.Fatal("reused commit")
	}
	if err := Accept(t.Context(), dir, base, r.Commit); err != nil {
		t.Fatal(err)
	}
	if git(t, dir, "rev-parse", "HEAD") != base || git(t, dir, "branch", "--show-current") != "main" || git(t, dir, "status", "--porcelain") != before || git(t, dir, "write-tree") != index {
		t.Fatal("checkout changed")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("executed a hook")
	}
	branch := regexp.MustCompile("workngn/WNG-1-[0-9a-f]{16}").FindString(r.Log)
	if branch == "" || git(t, dir, "rev-parse", branch) != r.Commit {
		t.Fatal(r.Log)
	}
	git(t, dir, "-c", "core.hooksPath=/dev/null", "branch", "-f", branch, base)
	if err := Accept(t.Context(), dir, base, r.Commit); err == nil {
		t.Fatal("accepted moved branch")
	}
}
func TestRejectUnsafeRequests(t *testing.T) {
	dir := fixture(t)
	for _, id := range []string{"", "../../x", "WNG-0", "WNG-01", "--exec", "WNG-1\n", "WNG-1/../../x"} {
		if _, err := Run(t.Context(), dir, id, "Title", "", "demo"); err == nil {
			t.Fatal(id)
		}
	}
	for _, provider := range []string{"codex", "claude", "", "other"} {
		if _, err := Run(t.Context(), dir, "WNG-1", "Title", "", provider); err == nil {
			t.Fatal(provider)
		}
	}
	for _, title := range []string{"  ", "Title\nLine", "text\x00", "\xff", strings.Repeat("z", 301)} {
		if _, err := Run(t.Context(), dir, "WNG-1", title, "", "demo"); err == nil {
			t.Fatal(title)
		}
	}
	if git(t, dir, "branch", "--list", "workngn/*") != "" {
		t.Fatal("unexpected branch")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Run(ctx, dir, "WNG-1", "Title", "", "demo"); err == nil {
		t.Fatal("ignored cancellation")
	}
}
func TestRejectLinksAndCollisions(t *testing.T) {
	for _, name := range []string{"docs", "docs/tasks", "docs/tasks/WNG-1.md", "Docs", "docs/tasks/wng-1.md"} {
		t.Run(name, func(t *testing.T) {
			dir := fixture(t)
			file := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(t.TempDir(), file); err != nil {
				t.Fatal(err)
			}
			git(t, dir, "add", name)
			git(t, dir, "commit", "-qm", "link")
			if _, err := Run(t.Context(), dir, "WNG-1", "Title", "", "demo"); err == nil {
				t.Fatal("accepted link")
			}
		})
	}
}
func TestAcceptChecksIdentity(t *testing.T) {
	dir := fixture(t)
	r := demo(t, dir)
	other := fixture(t)
	for _, input := range [][3]string{{dir, r.Base, r.Commit[:9]}, {dir, r.Base, "HEAD"}, {dir, r.Commit, r.Commit}, {dir, r.Base, r.Base}, {other, r.Base, r.Commit}} {
		if err := Accept(t.Context(), input[0], input[1], input[2]); err == nil {
			t.Fatal("accepted unrelated revision")
		}
	}
}
func TestDetectNeverRunsProvider(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"codex", "claude"} {
		put(t, filepath.Join(dir, name), "#!/bin/sh\n: > \"$0.called\"\nexit 42\n")
	}
	t.Setenv("PATH", dir)
	providers := Detect()
	if len(providers) != 3 {
		t.Fatal(providers)
	}
	for i, name := range []string{"demo", "codex", "claude"} {
		if providers[i].ID != name || !providers[i].Available || providers[i].Name == "" {
			t.Fatal(providers)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
		t.Fatal("executed provider")
	}
	t.Setenv("PATH", t.TempDir())
	if p := Detect(); p[1].Available || p[2].Available || !p[0].Available {
		t.Fatal(p)
	}
	b, _ := json.Marshal(providers)
	if !strings.Contains(string(b), "\"available\":true") {
		t.Fatal(string(b))
	}
}

func TestRejectRedirectedBranchDirectory(t *testing.T) {
	dir := fixture(t)
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(dir, ".git/refs/heads/workngn")); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(t.Context(), dir, "WNG-1", "Title", "", "demo"); err == nil {
		t.Error("followed branch directory link")
	}
	if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
		t.Fatal("wrote outside Git directory")
	}
}

func TestConcurrentRuns(t *testing.T) {
	dir := fixture(t)
	if err := os.MkdirAll(filepath.Join(dir, "docs/tasks"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "docs/tasks/old.md"), "other file")
	git(t, dir, "add", "docs/tasks/old.md")
	git(t, dir, "commit", "-qm", "prior docs")
	for range 3 {
		t.Run("run", func(t *testing.T) {
			t.Parallel()
			r := demo(t, dir)
			if err := Accept(t.Context(), dir, r.Base, r.Commit); err != nil {
				t.Fatal(err)
			}
			if git(t, dir, "show", r.Commit+":docs/tasks/old.md") != "other file" {
				t.Fatal("lost existing task")
			}
		})
	}
}

func TestRejectUnreviewedContent(t *testing.T) {
	dir := fixture(t)
	r := demo(t, dir)
	branch := regexp.MustCompile("workngn/WNG-1-[0-9a-f]{16}").FindString(r.Log)
	message := git(t, dir, "log", "-1", "--format=%B", r.Commit)
	replacement, err := Run(t.Context(), dir, "WNG-1", "Changed title", "", "demo")
	if err != nil {
		t.Fatal(err)
	}
	tree := git(t, dir, "rev-parse", replacement.Commit+"^{tree}")
	other := git(t, dir, "commit-tree", tree, "-p", r.Base, "-m", message)
	git(t, dir, "update-ref", "refs/heads/"+branch, other)
	if err := Accept(t.Context(), dir, r.Base, other); err == nil {
		t.Fatal("original receipt reused with a different patch")
	}
}

func TestVerifyReviewAndHistory(t *testing.T) {
	dir := fixture(t)
	r := demo(t, dir)
	for _, check := range []func(context.Context, string, string, string, string, string) error{Verify, VerifyHistory} {
		if err := check(t.Context(), dir, "WNG-1", r.Base, r.Commit, r.Patch); err != nil {
			t.Fatal(err)
		}
		for _, pair := range [][2]string{{"WNG-1", r.Patch + "x"}, {"WNG-1", ""}, {"WNG-2", r.Patch}, {"", r.Patch}} {
			if err := check(t.Context(), dir, pair[0], r.Base, r.Commit, pair[1]); err == nil {
				t.Fatal("accepted mismatched ticket or patch")
			}
		}
	}
	branch := regexp.MustCompile("workngn/WNG-1-[0-9a-f]{16}").FindString(r.Log)
	git(t, dir, "branch", "-D", branch)
	if err := Verify(t.Context(), dir, "WNG-1", r.Base, r.Commit, r.Patch); err == nil {
		t.Fatal("accepted deleted branch")
	}
	if err := VerifyHistory(t.Context(), dir, "WNG-1", r.Base, r.Commit, r.Patch); err != nil {
		t.Fatal(err)
	}
}

func TestPinnedDemoGuard(t *testing.T) {
	dir := fixture(t)
	base := git(t, dir, "rev-parse", "HEAD")
	if _, err := RunPinned(t.Context(), dir, "WNG-1", "First", "", base, func() bool { return false }); err != context.Canceled {
		t.Fatal("late cancellation was ignored")
	}
	git(t, dir, "commit", "--allow-empty", "-qm", "Advance checkout")
	if _, err := RunPinned(t.Context(), dir, "WNG-2", "Second", "", base, func() bool { return true }); err == nil {
		t.Fatal("accepted another base")
	}
	if git(t, dir, "branch", "--list", "workngn/*") != "" {
		t.Fatal("created an unapproved branch")
	}
}
