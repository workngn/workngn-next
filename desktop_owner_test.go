package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/workngn/workngn-next/internal/providers"
)

type nativeHelper struct {
	cmd                   *exec.Cmd
	input                 io.WriteCloser
	output                *bufio.Reader
	errors                bytes.Buffer
	owner, workspace, url string
}

func startNative(t *testing.T, binary, data string, cli providers.Codex, owner string, login bool) *nativeHelper {
	t.Helper()
	args := []string{"-desktop", "-listen", "127.0.0.1:0", "-data", data, "-codex-bin", cli.Binary, "-codex-home", cli.Home}
	if login {
		args = append(args, "-codex-login")
	}
	return startPrivateHelper(t, binary, owner, args...)
}

func startPrivateHelper(t *testing.T, binary, owner string, args ...string) *nativeHelper {
	t.Helper()
	return startPrivateAt(t, t.TempDir(), binary, owner, args...)
}

func startPrivateAt(t *testing.T, home, binary, owner string, args ...string) *nativeHelper {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	helper := &nativeHelper{cmd: cmd, input: in, output: bufio.NewReader(out), owner: owner}
	cmd.Stderr = &helper.errors
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			in.Close()
			cmd.Wait()
		}
	})
	if _, err := io.WriteString(in, owner+"\n"); err != nil {
		t.Fatal("could not write native handoff")
	}
	return helper
}

func (h *nativeHelper) finish(t *testing.T) {
	t.Helper()
	h.input.Close()
	rest, err := io.ReadAll(h.output)
	if err != nil || len(rest) != 0 {
		t.Fatal("unexpected startup output")
	}
	err = h.cmd.Wait()
	if h.url != "" && err != nil {
		t.Fatal("desktop server failed to exit cleanly")
	}
	if bytes.Contains(h.errors.Bytes(), []byte(h.owner)) || strings.Contains(h.errors.String(), "connect=") || strings.Contains(h.errors.String(), "openai.com") {
		t.Fatal("sensitive output")
	}
}

func (h *nativeHelper) prepare(t *testing.T, path, body, key string) *http.Request {
	t.Helper()
	method := "GET"
	if body != "" {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(t.Context(), method, h.url+"/api/"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal("request setup failed")
	}
	req.Header.Set("Origin", h.url)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Workspace-ID", h.workspace)
	if key != "" {
		req.Header.Set("X-Workngn-Owner", key)
	}
	return req
}
func (h *nativeHelper) request(t *testing.T, path, body, key string, status int) response {
	t.Helper()
	res, err := http.DefaultClient.Do(h.prepare(t, path, body, key))
	if err != nil {
		t.Fatal("server request failed")
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status || bytes.Contains(raw, []byte(h.owner)) {
		t.Fatal("unexpected desktop response", res.StatusCode)
	}
	if path == "workspace" && !bytes.Contains(raw, []byte(`"desktop":true`)) {
		t.Fatal("missing desktop status")
	}
	var out response
	if status == 200 && json.Unmarshal(raw, &out) != nil {
		t.Fatal("expected JSON")
	}
	return out
}

func TestNativeOwner(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "workngn-next")
	if output, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build failed: %v %s", err, output)
	}
	root := t.TempDir()
	data := t.TempDir()
	cli := providers.Codex{Binary: filepath.Join(root, "codex"), Home: filepath.Join(root, "profile")}
	script, err := os.ReadFile("internal/providers/testdata/codex.sh")
	if err != nil {
		t.Fatal(err)
	}
	// The fixture never supplies a URL to the platform browser.
	script = bytes.Replace(script, []byte(`*'"account/login/start"'*)`), []byte(`*'"account/login/start"'*) touch "$CODEX_HOME/login-started"; sleep 30; exit 8;;`+"\n *'unused'*)"), 1)
	if !bytes.Contains(script, []byte("login-started")) {
		t.Fatal("fixture setup failed")
	}
	if err := os.WriteFile(cli.Binary, script, 0700); err != nil {
		t.Fatal(err)
	}
	if err := cli.Init(data); err != nil {
		t.Fatal(err)
	}
	mode := func(value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(cli.Home, "testcase"), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var material [32]byte
	rand.Read(material[:])
	key := hex.EncodeToString(material[:])
	failure := func(owner, expected string) {
		t.Helper()
		h := startNative(t, binary, data, cli, owner, false)
		line, err := h.output.ReadString('\n')
		if err != nil || line != expected+"\n" {
			t.Fatal("missing expected native status", expected)
		}
		h.finish(t)
	}
	failure(strings.Repeat("z", 64), "unavailable")
	mode("login")
	failure(key, "login-required")
	mode("api")
	failure(key, "unavailable")
	wait := func(name string) {
		t.Helper()
		until := time.Now().Add(5 * time.Second)
		for {
			if _, err := os.Stat(filepath.Join(cli.Home, name)); err == nil {
				return
			}
			if time.Now().After(until) {
				t.Fatal("did not reach expected CLI state", name)
			}
			time.Sleep(15 * time.Millisecond)
		}
	}
	mode("login")
	login := startNative(t, binary, data, cli, key, true)
	wait("login-started")
	login.input.Close()
	if line, _ := login.output.ReadString('\n'); line != "" && line != "unavailable\n" {
		t.Fatal("unexpected login output")
	}
	login.finish(t)

	mode("hang")
	h := startNative(t, binary, data, cli, key, false)
	line, err := h.output.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "http://127.0.0.1:") || !strings.HasSuffix(line, "/\n") || strings.ContainsAny(line, "?#@") {
		t.Fatal("expected public local URL")
	}
	h.url = strings.TrimSuffix(line, "/\n")
	anon := h.request(t, "workspace", "", "", 200)
	h.workspace = anon.WorkspaceID
	if !anon.Codex.Enabled || anon.Codex.Unlocked || anon.Codex.Ready || anon.WorkspaceID == "" {
		t.Fatal("anonymous owner access")
	}
	owner := h.request(t, "workspace", "", key, 200)
	if !owner.Codex.Unlocked || !owner.Codex.Ready || owner.Codex.Account != "" {
		t.Fatal("bad owner response")
	}
	h.request(t, "codex/unlock", `{"code":"anything"}`, key, 404)
	h.request(t, "codex/check", "{}", "", 403)
	h.request(t, "codex/check", "{}", key, 200)
	h.request(t, "workspace/projects", `{"name":"Event"}`, key, 200)
	h.request(t, "workspace/agents", `{"name":"Planner","role":"Editor","provider":"codex"}`, key, 200)
	h.request(t, "workspace/items", `{"projectID":"P-1","title":"Agenda","assigneeID":"A-1"}`, key, 200)
	if _, err := os.Stat(filepath.Join(cli.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("unexpected model turn")
	}
	preview := h.request(t, taskEndpoint, `{"action":"preview"}`, key, 200)
	h.request(t, taskEndpoint, approveTask(preview), "", 403)
	req := h.prepare(t, taskEndpoint, approveTask(preview), key)
	done := make(chan bool, 1)
	go func() {
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			done <- false
			return
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		done <- err == nil && res.StatusCode == 200 && !bytes.Contains(raw, []byte(key))
	}()
	wait("called")
	h.finish(t)
	if !<-done {
		t.Fatal("unexpected task cancellation response")
	}
	a, err := openApp("", data)
	if err != nil {
		// Distinguish a live lock from storage or validation errors without
		// printing the fixture path, profile, task text or native capability.
		var errno syscall.Errno
		switch {
		case errors.Is(err, errDataBusy):
			t.Fatal("workspace lock still held after EOF and clean helper exit")
		case errors.As(err, &errno):
			t.Fatalf("workspace reopen failed after EOF (filesystem errno %d)", errno)
		default:
			t.Fatal("workspace failed validation after EOF and clean helper exit")
		}
	}
	defer a.close()
	if len(a.workspace.data.TaskResults) != 1 || a.workspace.data.TaskResults[0].Status != "failed" {
		t.Fatal("task not stopped")
	}
	raw, err := a.root.ReadFile("personal.json")
	if err != nil || bytes.Contains(raw, []byte(key)) {
		t.Fatal("native key persisted")
	}
}

func TestNativeOwnerSignIn(t *testing.T) {
	input, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if _, err := desktopOwner(t.Context(), func() {}, input); err != errNativeUnavailable {
		t.Fatal("accepted non-pipe owner input")
	}
	a, err := openApp("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	script, err := os.ReadFile("internal/providers/testdata/codex.sh")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	cli := providers.Codex{Binary: filepath.Join(root, "codex"), Home: filepath.Join(root, "profile")}
	if err := os.WriteFile(cli.Binary, script, 0700); err != nil {
		t.Fatal(err)
	}
	if err := a.configure(cli); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cli.Home, "testcase"), []byte("login"), 0600); err != nil {
		t.Fatal(err)
	}
	var key [32]byte
	rand.Read(key[:])
	opens := 0
	browser := func(context.Context, string) error { opens++; return nil }
	if a.connectDesktop(t.Context(), key, false, browser) != errLoginRequired || opens != 0 || a.codex.owner != [32]byte{} {
		t.Fatal("profile check attempted sign-in or granted access")
	}
	if err := a.connectDesktop(t.Context(), key, true, browser); err != nil || opens != 1 || a.codex.owner != key || !a.codex.status.Ready {
		t.Fatal("explicit mocked sign-in failed")
	}
	if _, err := os.Stat(filepath.Join(cli.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("unexpected model turn")
	}
	if err := os.Rename(cli.Home, cli.Home+".prior"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cli.Home, 0700); err != nil {
		t.Fatal(err)
	}
	if a.connectDesktop(t.Context(), key, true, browser) != errNativeUnavailable || opens != 1 {
		t.Fatal("accepted replacement profile")
	}
}
