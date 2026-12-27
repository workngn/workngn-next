package providers

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

var ticket = Brief{"WNG-42", "Draft the checklist", "Review pending changes."}

func fixture(t *testing.T) Codex {
	t.Helper()
	base, _ := filepath.EvalSymlinks(t.TempDir())
	repo := filepath.Join(base, "checkout")
	if err := os.Mkdir(repo, 0700); err != nil {
		t.Fatal(err)
	}
	c := Codex{Binary: filepath.Join(base, "fake"), Home: filepath.Join(base, "profile")}
	if err := c.Init(repo); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.Binary, []byte(simulator), 0700); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestReviewConsent(t *testing.T) {
	c := fixture(t)
	t.Setenv("OPENAI_API_KEY", "not-a-real-key")
	ctx := t.Context()
	p, err := c.Prepare(ctx, ticket)
	if err != nil || !p.Ready || !strings.Contains(p.Prompt, ticket.Description) || strings.Contains(p.Account, "private") {
		t.Fatal(p, err)
	}
	sent := 0
	ok := Consent{Scope: p.Scope, Approved: true, OnDispatch: func() { sent++ }}
	expired := ok
	expired.ExpiresAt = time.Now().Add(-time.Second)
	if _, err := c.Generate(ctx, ticket, expired); !errors.Is(err, errConsent) {
		t.Fatal("expired request sent")
	}
	for _, consent := range []Consent{{}, {Approved: true}, {Scope: p.Scope}} {
		if _, err := c.Generate(ctx, ticket, consent); err == nil {
			t.Fatal("consent missing")
		}
	}
	changed := ticket
	changed.TicketID = "WNG-43"
	if _, err := c.Generate(ctx, changed, ok); err == nil {
		t.Fatal("wrong ticket")
	}
	if _, err := os.Stat(filepath.Join(c.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("sent prompt early")
	}
	got, err := c.Generate(ctx, ticket, ok)
	if got != "Brief text." || err != nil || sent != 1 {
		t.Fatal(got, err)
	}
}

func TestOfflineInstalledCLI(t *testing.T) {
	binary := os.Getenv("WORKNGN_OFFLINE_CLI")
	if binary == "" {
		t.Skip("requires a network-blocked CLI wrapper and an empty test profile")
	}
	c := fixture(t)
	c.Binary = binary
	status, err := c.Check(t.Context())
	if err != nil || status.Ready || status.Version == "" {
		t.Fatal(status, err)
	}
}

// Each invocation starts from synthetic inputs. The script receives no host config.
//
//go:embed testdata/codex.sh
var simulator string

func testcase(t *testing.T, c Codex, mode string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(c.Home, "testcase"), []byte(mode), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestTurnSafety(t *testing.T) {
	for _, mode := range []string{"changed", "api", "changedafter", "tool", "switch", "over", "bad", "private"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			c := fixture(t)
			p, err := c.Prepare(t.Context(), ticket)
			if err != nil {
				t.Fatal(err)
			}
			testcase(t, c, mode)
			answer, err := c.Generate(t.Context(), ticket, Consent{Scope: p.Scope, Approved: true})
			if err == nil || strings.Contains(err.Error(), "private") || answer != "" {
				t.Fatal("unexpected response", err)
			}
			if mode == "changed" || mode == "api" {
				if _, err := os.Stat(filepath.Join(c.Home, "called")); !os.IsNotExist(err) {
					t.Fatal("sent prompt after account change")
				}
			}
		})
	}
}

func TestCancellationAndLock(t *testing.T) {
	c := fixture(t)
	p, err := c.Prepare(t.Context(), ticket)
	if err != nil {
		t.Fatal(err)
	}
	testcase(t, c, "hang")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := c.Generate(ctx, ticket, Consent{Scope: p.Scope, Approved: true}); done <- err }()
	for i := 0; ; i++ {
		if _, err := os.Stat(filepath.Join(c.Home, "called")); err == nil {
			break
		}
		if i > 500 {
			t.Fatal("turn never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := c.Check(t.Context()); err == nil {
		t.Fatal("concurrent use of profile")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("did not cancel")
	}
	if _, err := c.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestLocalLogin(t *testing.T) {
	c := fixture(t)
	testcase(t, c, "login")
	if status, err := c.Check(t.Context()); err != nil || status.Ready {
		t.Fatal(status, err)
	}
	opened := 0
	status, err := c.Login(t.Context(), func(link string) error {
		opened++
		if link != "https://auth.openai.com/oauth/authorize?test=1" {
			t.Fatal("wrong origin")
		}
		return nil
	})
	if err != nil || !status.Ready || opened != 1 {
		t.Fatal(status, err)
	}
}

func TestRejectUnsafeCLI(t *testing.T) {
	for old, replacement := range map[string]string{
		`"mcp_servers":{}`:                 `"mcp_servers":{"foreign":{}}`,
		`"plugins":{}`:                     `"plugins":{"foreign":{}}`,
		`"hooks":false`:                    `"hooks":true`,
		`"type":"user"`:                    `"type":"project"`,
		"https://chatgpt.com/backend-api/": "https://example.invalid/",
		"userId":                           "missingIdentity",
		"networkAccess":                    "missingNetwork",

		"0.180.0-alpha.5.1":             "0.170.0",
		"auth.openai.com":               "not-openai.invalid",
		"allowLocal":                    "ignored",
		"workngn/":                      "unknown/",
		"cli_auth_credentials_store":    "missing",
		"isolatedDynamicTools\\\":true": "isolatedDynamicTools\\\":false",
		"networkAccess\\\":false":       "networkAccess\\\":true",
		"modelProvider\\\":\\\"openai":  "modelProvider\\\":\\\"other",
	} {
		t.Run(old, func(t *testing.T) {
			c := fixture(t)
			if !strings.Contains(simulator, old) {
				t.Fatal("stale fixture")
			}
			if err := os.WriteFile(c.Binary, []byte(strings.ReplaceAll(simulator, old, replacement)), 0700); err != nil {
				t.Fatal(err)
			}
			if old == "auth.openai.com" {
				testcase(t, c, "login")
				if _, err := c.Login(t.Context(), func(string) error { t.Fatal("unsafe browser URL"); return nil }); err == nil {
					t.Fatal("permitted")
				}
			} else if _, err := c.Prepare(t.Context(), ticket); err == nil {
				t.Fatal("permitted")
			}
		})
	}
}

func TestProfileSafety(t *testing.T) {
	c := fixture(t)
	repo := filepath.Join(filepath.Dir(c.Home), "checkout")
	if err := c.Init(repo); err != nil {
		t.Fatal(err)
	}
	for _, home := range []string{repo, filepath.Join(repo, "bad"), t.TempDir()} {
		if err := (Codex{Home: home}).Init(repo); err == nil {
			t.Fatal("adopted unrelated profile")
		}
	}
	if err := os.Symlink("nowhere", filepath.Join(c.Home, "auth.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Check(t.Context()); err == nil {
		t.Fatal("accepted linked authentication")
	}
}

func TestProfileIdentity(t *testing.T) {
	c := fixture(t)
	base := filepath.Dir(c.Home)
	repo := filepath.Join(base, "checkout")
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(repo, alias); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{alias, filepath.Join(base, "CHECKOUT")} {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		if err := (Codex{Home: filepath.Join(path, "private")}).Init(repo); err == nil {
			t.Fatal("profile created in checkout")
		}
		if _, err := os.Stat(filepath.Join(repo, "private")); !os.IsNotExist(err) {
			t.Fatal("created a directory")
		}
	}
	if err := os.WriteFile(filepath.Join(c.Home, marker), []byte("Workngn Codex profile v2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := c.Init(repo); err == nil {
		t.Fatal("adopted different profile version")
	}
}

func TestEditScope(t *testing.T) {
	c := fixture(t)
	ctx := t.Context()
	input := Edit{Brief: ticket, Path: "web/layout.css", Base: strings.Repeat("a", 40), Blob: strings.Repeat("b", 40), Content: ".ticket { min-width: 480px; }\n"}
	p, err := c.PrepareEdit(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	approval := Consent{Scope: p.Scope, Approved: true}
	if _, err := c.Generate(ctx, ticket, approval); err == nil {
		t.Fatal("used edit consent for a brief")
	}
	for _, change := range []func(*Edit){
		func(e *Edit) { e.Path = "web/other.css" },
		func(e *Edit) { e.Base = e.Blob },
		func(e *Edit) { e.Blob = e.Base },
		func(e *Edit) { e.Content += "\n" },
		func(e *Edit) { e.Description = "new task" },
	} {
		altered := input
		change(&altered)
		if _, err := c.GenerateEdit(ctx, altered, approval); err == nil {
			t.Fatal("used consent after changing the edit")
		}
	}
	if _, err := os.Stat(filepath.Join(c.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("sent source before consent")
	}
	expected, _ := json.Marshal(p.Prompt)
	if err := os.WriteFile(filepath.Join(c.Home, "expected"), expected, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.Home, "testcase"), []byte("edit"), 0600); err != nil {
		t.Fatal(err)
	}
	text, err := c.GenerateEdit(ctx, input, approval)
	if err != nil || text != ".ticket { min-width: 0; overflow-wrap: anywhere; }\n" {
		t.Fatal("prompt or replacement changed", err)
	}
}

// Keep a duplicate writer as if a descendant still held the CLI's stdout.
// Waiting for EOF before Wait would block until that descendant exited.
func TestCancelWithInheritedStdout(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dir := t.TempDir()
	s := session{ctx: ctx, dir: dir, home: dir, binary: "/bin/sh"}
	cmd := s.command("-c", "sleep 30 & printf x; wait")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	extra, err := syscall.Dup(int(cmd.Stdout.(*os.File).Fd()))
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(extra)
	if err = startCLI(cmd, out); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cmd.Wait()
		deadline := time.Now().Add(time.Second)
		for syscall.Kill(-cmd.Process.Pid, 0) != syscall.ESRCH {
			if time.Now().After(deadline) {
				t.Fatal("cancelled CLI left a child running")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	var ready [1]byte
	if _, err := io.ReadFull(out, ready[:]); err != nil {
		cancel()
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _, _ = io.ReadAll(out); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("cancellation waited on inherited stdout")
	}
}
