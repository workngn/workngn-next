package runner

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const oldStyle = ".ticket { min-width: 480px; }\n"
const narrowStyle = ".ticket { min-width: 0; overflow-wrap: anywhere; }\n"

func editFixture(t *testing.T) string {
	t.Helper()
	dir := fixture(t)
	if err := os.Mkdir(filepath.Join(dir, "web"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"app.css": oldStyle, "other.css": oldStyle, "label.ts": "export const name = '決定';", "empty.go": "\n", "raw.js": "a\x00b", "unsafe.go": "var password = demo",
		"huge.ts": strings.Repeat("x", MaxSourceBytes+1), "bad.js": "\xff", "direction.ts": "a\u202eb",
	} {
		if err := os.WriteFile(filepath.Join(dir, "web", name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(t, filepath.Join(dir, "web", "executable.js"), "test")
	if err := os.Symlink("app.css", filepath.Join(dir, "web", "link.css")); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "web")
	git(t, dir, "commit", "-qm", "Add layout")
	return dir
}

func TestProposeMobileLayout(t *testing.T) {
	dir := editFixture(t)
	ctx := t.Context()
	const path = "web/app.css"
	local := filepath.Join(dir, path)
	put(t, local, "staged")
	git(t, dir, "add", path)
	put(t, local, "not saved yet")
	before := git(t, dir, "write-tree")
	status := git(t, dir, "status", "--porcelain")
	hooks := t.TempDir()
	marker := filepath.Join(hooks, "called")
	for _, hook := range []string{"post-checkout", "reference-transaction", "post-index-change", "pre-commit"} {
		put(t, filepath.Join(hooks, hook), "#!/bin/sh\ntouch '"+marker+"'\nexit 1\n")
	}
	git(t, dir, "config", "core.hooksPath", hooks)
	git(t, dir, "config", "diff.external", "false")
	source, err := SelectSource(ctx, dir, path)
	if err != nil || source.Content != oldStyle || source.Path != path || source.Blob != git(t, dir, "rev-parse", "HEAD:"+path) {
		t.Fatal("wrong input", err)
	}
	result, err := RecordEdit(ctx, dir, "WNG-5", source, narrowStyle)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Patch, "-"+oldStyle+"+"+narrowStyle) || result.Base != source.Base {
		t.Fatal("wrong diff")
	}
	if err := VerifyEdit(ctx, dir, "WNG-5", path, result.Base, result.Commit, result.Patch, true); err != nil {
		t.Fatal(err)
	}
	if VerifyEdit(ctx, dir, "WNG-5", path, result.Base, result.Commit, result.Patch+" ", true) == nil {
		t.Fatal("accepted altered review")
	}
	for _, change := range [][2]string{{"WNG-6", path}, {"WNG-5", "web/other.css"}} {
		if _, err := EditPatch(ctx, dir, change[0], change[1], result.Base, result.Commit, false); err == nil {
			t.Fatal("wrong ticket or file accepted")
		}
	}
	// The inspection commands below may refresh the owner's index themselves.
	git(t, dir, "config", "--unset", "core.hooksPath")
	if git(t, dir, "rev-parse", "HEAD") != source.Base || git(t, dir, "write-tree") != before || git(t, dir, "status", "--porcelain") != status {
		t.Fatal("checkout or index changed")
	}
	if content, err := os.ReadFile(local); err != nil || string(content) != "not saved yet" {
		t.Fatal("changed local file")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("ran a hook")
	}
	if files := git(t, dir, "diff-tree", "--no-commit-id", "--name-only", "-r", result.Base, result.Commit); files != path {
		t.Fatal(files)
	}

	branch := git(t, dir, "branch", "--list", "workngn/*")
	git(t, dir, "branch", "-D", branch)
	if _, err := EditPatch(ctx, dir, "WNG-5", path, result.Base, result.Commit, true); err == nil {
		t.Fatal("accepted after losing the branch")
	}
	if patch, err := EditPatch(ctx, dir, "WNG-5", path, result.Base, result.Commit, false); err != nil || patch != result.Patch {
		t.Fatal("lost historical diff", err)
	}
}

func TestRejectSource(t *testing.T) {
	dir := editFixture(t)
	for _, path := range []string{".git/config", ".github/main.js", "web/.hidden.js", "web/../read.go", "web/**.go", "-foo.ts", "file:part.go", "web/a.txt", "auth.ts", "credentials.go", "key.js", "web/env.ts", "web/SECRETS.js", "private/ready.ts", "env.local.js", "node_modules/tool.ts", "web/keystore.ts"} {
		if eligible(path) {
			t.Errorf("allowed %s", path)
		}
	}
	for _, file := range []string{"raw.js", "bad.js", "direction.ts", "empty.go", "unsafe.go", "huge.ts", "link.css", "executable.js", "absent.js", "APP.css"} {
		if _, err := SelectSource(t.Context(), dir, "web/"+file); err == nil {
			t.Errorf("accepted %s", file)
		}
	}
	file := filepath.Join(dir, "web", "app.css")
	link := filepath.Join(dir, "alias.css")
	if err := os.Link(file, link); err != nil {
		t.Fatal(err)
	}
	if _, err := SelectSource(t.Context(), dir, "web/app.css"); err == nil {
		t.Fatal("ignored hard link")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other.css", file); err != nil {
		t.Fatal(err)
	}
	if _, err := SelectSource(t.Context(), dir, "web/app.css"); err == nil {
		t.Fatal("ignored checkout link")
	}
}

func TestRejectChangedEdit(t *testing.T) {
	dir := editFixture(t)
	ctx := t.Context()
	source, err := SelectSource(ctx, dir, "web/app.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"", oldStyle, "\xff", "\u200b", "binary\x00", "const api_key = demo", strings.Repeat("a", MaxSourceBytes+1)} {
		if _, err := RecordEdit(ctx, dir, "WNG-1", source, s); err == nil {
			t.Fatal("accepted invalid output")
		}
	}
	for _, change := range []func(*Source){
		func(s *Source) { s.Path = "web/other.css" }, // even a second file with identical bytes
		func(s *Source) { s.Base = "HEAD" },
		func(s *Source) { s.Content += "\n" },
		func(s *Source) { s.Blob = "" },
	} {
		copy := source
		change(&copy)
		if _, err := RecordEdit(ctx, dir, "WNG-1", copy, narrowStyle); err == nil {
			t.Fatal("accepted changed selection")
		}
	}
	git(t, dir, "commit", "--allow-empty", "-qm", "advance")
	if _, err := RecordEdit(ctx, dir, "WNG-1", source, narrowStyle); err == nil {
		t.Fatal("accepted stale revision")
	}
	if git(t, dir, "branch", "--list", "workngn/*") != "" {
		t.Fatal("published an invalid change")
	}
}

func TestExactSourceText(t *testing.T) {
	dir := editFixture(t)
	source, err := SelectSource(t.Context(), dir, "web/label.ts")
	if err != nil || source.Content != "export const name = '決定';" {
		t.Fatal("added newline", err)
	}
	replacement := source.Content + "\n\n"
	result, err := RecordEdit(t.Context(), dir, "WNG-1", source, replacement)
	if err != nil {
		t.Fatal(err)
	}
	if size := git(t, dir, "cat-file", "-s", result.Commit+":"+source.Path); size != strconv.Itoa(len(replacement)) {
		t.Fatal("lost final newlines")
	}
}
