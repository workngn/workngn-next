package main

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/workngn/workngn-next/internal/providers"
)

func TestDesktopGitCodex(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	app := fileFixture(t)
	binary := filepath.Join(home, "workngn-next")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %s", out)
	}
	cli := providers.Codex{Binary: filepath.Join(home, "codex"), Home: filepath.Join(config, "workngn-next", "mac-codex")}
	script, err := os.ReadFile("internal/providers/testdata/codex.sh")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(cli.Binary, script, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(cli.Home), 0700); err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("a", 64)
	pair := fileKey + "\n" + key
	args := []string{"-desktop", "-desktop-handoff", "-desktop-git-codex", "-desktop-request-limit", "1", "-listen", "127.0.0.1:0", "-repo", app.repo, "-codex-bin", cli.Binary, "-codex-home", cli.Home}
	refuse := func(keys, want string, extra ...string) {
		t.Helper()
		h := startPrivateAt(t, home, binary, keys, append(args, extra...)...)
		line, err := h.output.ReadString('\n')
		if err != nil || line != want+"\n" {
			t.Fatal("expected", want)
		}
		h.finish(t)
	}
	refuse(pair, "unavailable", "-desktop-request-limit", "-1")
	refuse(pair, "unavailable", "-desktop-request-limit", "10000")
	refuse(pair, "login-required")
	if _, err = os.Stat(cli.Home); !os.IsNotExist(err) {
		t.Fatal("created profile")
	}
	if err = cli.Init(app.repo); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(cli.Home, "testcase"), []byte("edit"), 0600); err != nil {
		t.Fatal(err)
	}
	refuse(fileKey+"\n"+fileKey, "unavailable")
	refuse(fileKey+"\ninvalid", "unavailable")
	refuse(pair, "unavailable", "-desktop-handoff=false")
	refuse(pair, "unavailable", "-desktop-git-codex=false")
	refuse(pair, "unavailable", "-receipts")
	refuse(pair, "unavailable", "-data", t.TempDir())
	directory, err := os.Open(cli.Home)
	if err != nil {
		t.Fatal(err)
	}
	defer directory.Close()
	if err = syscall.Flock(int(directory.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	refuse(pair, "profile-busy")
	if err = syscall.Flock(int(directory.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	refuse(pair, "unavailable", "-codex-login")
	refuse(pair, "unavailable", "-codex-home", filepath.Join(home, "other"))
	h := startPrivateAt(t, home, binary, pair, args...)
	line, err := h.output.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "http://127.0.0.1:") {
		t.Fatal("missing origin")
	}
	h.url = strings.TrimSuffix(line, "/\n")
	owner := h.request(t, "state", "", key, 200)
	if owner.Codex.RequestLimit != 1 || owner.Codex.RemainingRequests == nil || *owner.Codex.RemainingRequests != 1 || !owner.Codex.Unlocked || !owner.Codex.Ready || owner.Codex.Account == "" || owner.Codex.Plan == "" || owner.Codex.Version == "" {
		t.Fatal("owner unavailable")
	}
	h.workspace = owner.WorkspaceID
	// The personal window cannot connect to this profile even between runs.
	personal := startNative(t, binary, t.TempDir(), cli, key, false)
	if line, err := personal.output.ReadString('\n'); err != nil || line != "profile-busy\n" {
		t.Fatal("shared a profile across windows")
	}
	personal.finish(t)
	mixed := h.prepare(t, "state", "", key)
	mixed.Header.Set("X-Workngn-Handoff", fileKey)
	res, err := http.DefaultClient.Do(mixed)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatal("accepted mixed capabilities")
	}
	const create = `{"provider":"codex","title":"Private ticket","path":"layout.css"}`
	h.request(t, "tickets", create, fileKey, 403)
	h.request(t, "tickets", `{"provider":"codex","title":"Brief"}`, key, 400)
	h.request(t, "tickets", create, key, 200)
	h.request(t, "codex/check", "{}", fileKey, 403)
	h.request(t, "codex/check", "{}", key, 200)
	const endpoint = "tickets/WNG-1/"
	h.request(t, endpoint+"preview", "{}", fileKey, 403)
	h.request(t, endpoint+"handoff", `{"action":"read"}`, key, 403)
	h.request(t, "codex/unlock", "{}", key, 404)
	preview := h.request(t, endpoint+"preview", "{}", key, 200)
	if preview.RequestLimit != 1 || preview.RemainingRequests == nil || *preview.RemainingRequests != 1 || preview.Source.Path != "layout.css" || preview.Source.Content != "body { color: red; }\n" || preview.Account != owner.Codex.Account || preview.Plan != owner.Codex.Plan || preview.Model == "" || preview.Approval == "" {
		t.Fatal("incomplete consent")
	}
	run := fmt.Sprintf(`{"approval":%q,"approved":true}`, preview.Approval)
	h.request(t, endpoint+"run", run, fileKey, 403)
	if _, err = os.Stat(filepath.Join(cli.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("started a request without approval")
	}
	result := h.request(t, endpoint+"run", run, key, 200)
	if result.Codex.RemainingRequests == nil || *result.Codex.RemainingRequests != 0 {
		t.Fatal("missing exhausted count")
	}
	reviewed := result.Tickets[0]
	if reviewed.Status != "review" || reviewed.Patch == "" {
		t.Fatal("missing review")
	}
	for _, observer := range []string{"", fileKey} {
		state := h.request(t, "state", "", observer, 200)
		if state.Codex.RequestLimit != 0 || state.Codex.RemainingRequests != nil || state.Codex.Unlocked || state.Codex.Ready || state.Codex.Account != "" || state.Codex.Version != "" || state.Codex.Plan != "" || state.Tickets[0] != (ticket{ID: "WNG-1", Status: "review", Edit: true}) {
			t.Fatal("observer disclosure")
		}
	}
	h.request(t, endpoint+"accept", fmt.Sprintf(`{"commit":%q,"patchDigest":%q}`, reviewed.Commit, patchHash(reviewed.Patch)), key, 200)
	h.finish(t)
	if strings.Contains(h.errors.String(), key) || strings.Contains(h.errors.String(), fileKey) {
		t.Fatal("leaked native key")
	}
	lock, err := cli.LockDesktop()
	if err != nil {
		t.Fatal("profile remained in use", err)
	}
	lock.Close()
}
