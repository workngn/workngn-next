package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestOwnerWorkflow(t *testing.T) {
	repo, bin := t.TempDir(), t.TempDir()
	dir := filepath.Join(t.TempDir(), "my handoff")
	write := func(path, text string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"codex", "claude"} {
		write(filepath.Join(bin, name), "#!/bin/sh\n: > \"$0.called\"\nexit 1\n", 0700)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "user.name=Test", "-c", "user.email=test@example.invalid"}, args...)...)
		cmd.Dir = repo
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + repo, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ALLOW_PROTOCOL="}
		text, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	git("init", "-q", "-b", "main")
	write(filepath.Join(repo, "name.ts"), "const name = 'One';\n", 0600)
	git("add", "name.ts")
	git("commit", "-qm", "Initial")
	args := []string{"-repo", repo, "-dir", dir, "-file", "name.ts", "-ticket", "WNG-1"}
	var out bytes.Buffer
	call := func(action, task string, extra ...string) {
		t.Helper()
		out.Reset()
		if err := run(t.Context(), append(append([]string{action}, args...), extra...), strings.NewReader(task), &out); err != nil {
			t.Fatal(err)
		}
	}
	call("prepare", "Change the name.")
	const replacement = "const name = 'Two';"
	write(filepath.Join(dir, "files/name.ts"), replacement, 0600)
	call("review", "")
	if !strings.Contains(out.String(), "+"+replacement) || !strings.Contains(out.String(), "No newline at end of file") {
		t.Fatal("incomplete diff")
	}
	_, tail, ok := strings.Cut(out.String(), "-commit ")
	if !ok {
		t.Fatal("no reviewed SHA")
	}
	commit := strings.TrimSpace(tail)
	call("accept", "", "-commit", commit)
	if got := git("show", commit+":name.ts"); got != replacement {
		t.Fatal("wrong accepted file")
	}
	if got := git("status", "--porcelain"); got != "" {
		t.Fatal("checkout changed")
	}
	if files, err := os.ReadDir(bin); err != nil || len(files) != 2 {
		t.Fatal("provider was invoked")
	}
}
