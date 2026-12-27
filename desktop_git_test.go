package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDesktopGit(t *testing.T) {
	binary := *desktopHelper
	if binary == "" {
		binary = filepath.Join(t.TempDir(), "workngn-next")
		if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
			t.Fatalf("build failed: %v %s", err, out)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	repo, err := filepath.EvalSymlinks(repository(t))
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	personal, err := openApp("", "")
	if err != nil {
		t.Fatal(err)
	}
	defer personal.close()
	workspaceRequest(t, personal, "/projects", `{"name":"Private journal"}`, 200)
	path := os.Getenv("PATH")
	helper := func(dir string, extra ...string) *exec.Cmd {
		args := []string{"-desktop", "-repo", dir, "-listen", "127.0.0.1:0"}
		cmd := exec.CommandContext(ctx, binary, append(args, extra...)...)
		cmd.Env = []string{"HOME=" + home, "PATH=" + path}
		cmd.Dir = home
		return cmd
	}
	denied := func(cmd *exec.Cmd, want string) {
		t.Helper()
		if out, err := cmd.Output(); err == nil || string(out) != want+"\n" {
			t.Fatalf("wanted %s launch refusal, got %q", want, out)
		}
	}
	denied(helper(t.TempDir()), "invalid-repo")
	denied(helper("relative"), "invalid-repo")
	denied(helper(""), "invalid-repo")
	alias := filepath.Join(home, "alias")
	if err := os.Symlink(repo, alias); err != nil {
		t.Fatal(err)
	}
	denied(helper(alias), "invalid-repo")
	missing := helper(repo)
	missing.Env = []string{"HOME=" + home, "PATH=" + t.TempDir()}
	denied(missing, "git-missing")
	for _, args := range [][]string{
		{"-data", home}, {"-listen", "127.0.0.1:8787"}, {"-listen", "0.0.0.0:0"}, {"-local-jobs", "3"},
		{"-receipts"}, {"-codex-login"}, {"-codex-bin", "/unused", "-codex-home", home}, {"unexpected"},
	} {
		denied(helper(repo, args...), "unavailable")
	}
	launch := func(args ...string) (string, func()) {
		t.Helper()
		cmd := helper(repo, args...)
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		line, err := bufio.NewReader(out).ReadString('\n')
		if err != nil || !strings.HasPrefix(line, "http://127.0.0.1:") || !strings.HasSuffix(line, "/\n") {
			t.Fatal("desktop Git launch failed", line)
		}
		return strings.TrimSpace(line), func() {
			in.Close()
			if err := cmd.Wait(); err != nil {
				t.Fatal("desktop Git did not stop on EOF", err)
			}
		}
	}
	url, stop := launch("-local-jobs", "2")
	denied(helper(repo), "busy")
	var state struct {
		Desktop         bool
		LocalJobLimit   int
		WorkspaceID     string
		Codex           readiness
		Providers       []struct{ ID string }
		Tickets         []ticket
		Projects        []localProject
		ReviewAvailable bool
	}
	call := func(path, body string, status int) {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req, err := http.NewRequestWithContext(ctx, method, url+"api/"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Workspace-ID", state.WorkspaceID)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != status {
			t.Fatalf("%s expected %d got %d", path, status, res.StatusCode)
		}
		if status == 200 {
			if err := json.NewDecoder(res.Body).Decode(&state); err != nil {
				t.Fatal(err)
			}
		} else {
			io.Copy(io.Discard, res.Body)
		}
	}
	call("state", "", 200)
	if !state.Desktop || state.LocalJobLimit != 2 || state.WorkspaceID == "" || state.Codex.Enabled || len(state.Providers) != 1 || state.Providers[0].ID != "demo" {
		t.Fatal("expected offline Git only")
	}
	call("workspace", "", 200)
	if !state.ReviewAvailable || len(state.Projects) != 0 {
		t.Fatal("Git helper exposed personal data")
	}
	call("workspace/projects", `{"name":"Release plan"}`, 200)
	call("codex/unlock", "{}", 404)
	call("codex/check", "{}", 404)
	call("tickets", newCodex, 400)
	call("tickets", createBody, 200)
	call("tickets/WNG-1/run", "{}", 200)
	if len(state.Tickets) != 1 || state.Tickets[0].Status != "review" {
		t.Fatal("missing proposal")
	}
	commit := state.Tickets[0].Commit
	call("tickets/WNG-1/accept", `{"commit":"`+commit+`"}`, 200)
	old := state.WorkspaceID
	stop()
	url, stop = launch()
	call("tickets", createBody, 409)
	call("state", "", 200)
	if !state.Desktop || state.LocalJobLimit != 1 || state.WorkspaceID == old || len(state.Tickets) != 1 || state.Tickets[0].Commit != commit || state.Tickets[0].Status != "accepted" {
		t.Fatal("restart lost local acceptance")
	}
	stop()
	if len(personal.workspace.data.Projects) != 1 || personal.workspace.data.Projects[0].Name != "Private journal" {
		t.Fatal("personal workspace changed")
	}
	cli, err := openApp(repo, "")
	if err != nil {
		t.Fatal(err)
	}
	defer cli.close()
	if len(cli.tickets) != 1 || cli.tickets[0].Commit != commit || len(cli.workspace.data.Projects) != 1 || cli.workspace.data.Projects[0].Name != "Release plan" {
		t.Fatal("desktop and terminal histories diverged")
	}
}
