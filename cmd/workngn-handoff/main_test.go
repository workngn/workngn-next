package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Fail once, so an attempted approval hint after the error would be visible.
type partialOutput struct {
	output bytes.Buffer
	stopAt string
	failed bool
}

func (w *partialOutput) Write(p []byte) (int, error) {
	if i := bytes.Index(p, []byte(w.stopAt)); i >= 0 && !w.failed {
		w.failed = true
		n, _ := w.output.Write(p[:i+1])
		return n, io.ErrShortWrite
	}
	return w.output.Write(p)
}

func TestOwnerWorkflow(t *testing.T) {
	t.Run("single", func(t *testing.T) { ownerWorkflow(t, false) })
	t.Run("multiple", func(t *testing.T) { ownerWorkflow(t, true) })
}

func ownerWorkflow(t *testing.T, multiple bool) {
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
	const check = "expect(name).toBe('Two');"
	write(filepath.Join(repo, "name_test.ts"), "expect(name).toBe('One');", 0600)
	git("add", "name.ts", "name_test.ts")
	git("commit", "-qm", "Initial")
	args := []string{"-repo", repo, "-dir", dir, "-file", "name.ts", "-ticket", "WNG-1"}
	if multiple {
		args = append(args, "-file", "name_test.ts")
		write(filepath.Join(repo, "name.ts"), "// staged", 0600)
		git("add", "name.ts")
		write(filepath.Join(repo, "name.ts"), "// unstaged", 0600)
	}
	index, dirty := git("write-tree"), git("diff")
	var out bytes.Buffer
	call := func(action, task string, extra ...string) {
		t.Helper()
		out.Reset()
		if err := run(t.Context(), append(append([]string{action}, args...), extra...), strings.NewReader(task), &out); err != nil {
			t.Fatal(err)
		}
	}
	if multiple {
		for _, extra := range []string{"name.ts", "../name.ts", "config.ts", ""} {
			bad := append(append([]string{"prepare"}, args...), "-file", extra)
			if err := run(t.Context(), bad, strings.NewReader("Change the name."), io.Discard); err == nil {
				t.Fatal("accepted invalid selection")
			}
			if _, err := os.Lstat(dir); !os.IsNotExist(err) {
				t.Fatal("created partial copy")
			}
		}
	}
	if multiple {
		// An incomplete preparation message still leaves a usable copy.
		w := &partialOutput{stopAt: "Run review"}
		err := run(t.Context(), append([]string{"prepare"}, args...), strings.NewReader("Change the name."), w)
		if !w.failed || err == nil || !strings.Contains(err.Error(), "handoff prepared") {
			t.Fatal("missing preparation recovery")
		}
		out.Write(w.output.Bytes())
	} else {
		call("prepare", "Change the name.")
	}
	if multiple {
		if data, err := os.ReadFile(filepath.Join(dir, "files/name.ts")); err != nil || string(data) != "const name = 'One';\n" || !strings.Contains(out.String(), "name_test.ts") {
			t.Fatal("lost selected files or leaked dirty work")
		}
		write(filepath.Join(dir, "files/name_test.ts"), check, 0600)
	}
	const replacement = "const name = 'Two';"
	write(filepath.Join(dir, "files/name.ts"), replacement, 0600)
	t.Run("interrupt review", func(t *testing.T) {
		testInterruptedReview(t, repo, args)
	})
	checkPending := func() {
		t.Helper()
		if _, err := os.Lstat(filepath.Join(dir, "accepted")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("review must leave the handoff unaccepted")
		}
	}
	checkPending()
	if multiple {
		testClosedPipe(t, args)
		checkPending()
	}
	stops := []string{"Manual handoff", "diff --git"}
	if multiple {
		stops = append(stops, "diff --git a/name_test.ts")
	}
	for _, stopAt := range stops {
		w := &partialOutput{stopAt: stopAt}
		err := run(t.Context(), append([]string{"review"}, args...), strings.NewReader(""), w)
		if !w.failed || err == nil || !strings.Contains(err.Error(), "retry review") || strings.Contains(w.output.String(), "-commit") {
			t.Errorf("incomplete output at %q must stop before approval and explain how to retry", stopAt)
		}
		checkPending()
	}
	call("review", "")
	checkPending()
	if !strings.Contains(out.String(), "+"+replacement) || !strings.Contains(out.String(), "No newline at end of file") {
		t.Fatal("incomplete diff")
	}
	_, tail, ok := strings.Cut(out.String(), "-commit ")
	if !ok {
		t.Fatal("no reviewed SHA")
	}
	commit := strings.TrimSpace(tail)
	if multiple {
		if !strings.Contains(out.String(), "+"+check) || strings.Count(out.String(), "diff --git") != 2 {
			t.Fatal("missing second file in diff")
		}
		swapped := []string{"accept", "-repo", repo, "-dir", dir, "-ticket", "WNG-1", "-file", "name_test.ts", "-file", "name.ts", "-commit", commit}
		if err := run(t.Context(), swapped, strings.NewReader(""), io.Discard); err == nil {
			t.Fatal("reordered files accepted")
		}
		write(filepath.Join(dir, "files/name_test.ts"), "// changed", 0600)
		if err := run(t.Context(), append(append([]string{"accept"}, args...), "-commit", commit), strings.NewReader(""), io.Discard); err == nil {
			t.Fatal("unreviewed test accepted")
		}
		checkPending()
		write(filepath.Join(dir, "files/name_test.ts"), check, 0600)
		w := &partialOutput{stopAt: "Accepted manual"}
		err := run(t.Context(), append(append([]string{"accept"}, args...), "-commit", commit), strings.NewReader(""), w)
		if !w.failed || err == nil || !strings.Contains(err.Error(), "accepted locally") {
			t.Fatal("missing acceptance recovery")
		}
		if b, err := os.ReadFile(filepath.Join(dir, "accepted")); err != nil || string(b) != commit {
			t.Fatal("wrong local decision")
		}
	}
	call("accept", "", "-commit", commit)
	if multiple && git("show", commit+":name_test.ts") != check {
		t.Fatal("wrong test accepted")
	}
	if got := git("show", commit+":name.ts"); got != replacement {
		t.Fatal("wrong accepted file")
	}
	if git("write-tree") != index || git("diff") != dirty || git("ls-files", "--others") != "" {
		t.Fatal("checkout changed")
	}
	if files, err := os.ReadDir(bin); err != nil || len(files) != 2 {
		t.Fatal("provider was invoked")
	}
}

// Real stdout normally exits on SIGPIPE before Go can handle the write error.
func testClosedPipe(t *testing.T, args []string) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "workngn-handoff")
	if err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".").Run(); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	defer w.Close()
	cmd := exec.CommandContext(t.Context(), bin, append([]string{"review"}, args...)...)
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = w, &stderr
	if err := cmd.Run(); err == nil || !strings.Contains(stderr.String(), "retry review") {
		t.Fatalf("closed pipe missing retry message: %v", err)
	}
}

// Block Git on a fixture-only config include. A successful nonblocking open
// proves review is in progress and the CLI has installed its signal handler.
func testInterruptedReview(t *testing.T, repo string, args []string) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "workngn-handoff")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v: %s", err, out)
	}
	config := filepath.Join(repo, ".git", "config")
	original, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.WriteFile(config, original, 0600); err != nil {
			t.Fatal(err)
		}
	})
	gate := filepath.Join(repo, ".git", "review-pipe")
	if err := syscall.Mkfifo(gate, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, append(original, "\n[include]\n\tpath = review-pipe\n"...), 0600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, append([]string{"review"}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for {
		fd, err := syscall.Open(gate, syscall.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err == nil {
			defer syscall.Close(fd)
			break
		}
		if !errors.Is(err, syscall.ENXIO) {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			t.Fatalf("review exited before interruption: %v: %s", err, stderr.String())
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	var exit *exec.ExitError
	if err := <-done; !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("expected review to fail with exit code 1, got %v", err)
	}
	const message = "review interrupted. Check the local branch and retry review with the same inputs. No acceptance was recorded"
	if stdout.Len() != 0 || strings.TrimSpace(stderr.String()) != message {
		t.Fatalf("unexpected review output: stdout %q stderr %q", stdout.String(), stderr.String())
	}
}
