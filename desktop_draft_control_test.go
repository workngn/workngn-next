package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/workngn/workngn-next/internal/publish"
)

func TestNativeDraftControl(t *testing.T) {
	for _, scenario := range []string{"untrusted", "changed", "expired", "cancel", "wrong digest", "wrong challenge", "approved", "disconnect", "coordinated"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
			defer stop()
			server, client := net.Pipe()
			defer client.Close()
			client.SetDeadline(time.Now().Add(5 * time.Second))
			start := draftStart{Inspect: true, WorkspaceID: "workspace", Key: strings.Repeat("x", 64), TicketID: "WNG-1", Commit: strings.Repeat("a", 40), Repository: "org/repo", Base: "main"}
			inspect := func(key string, s draftSelection) bool {
				return key == start.Key && s.workspaceID == "workspace" && s.ticketID == "WNG-1"
			}
			const addr = "https://github.com/org/repo/pull/1"
			delivered := make(chan bool, 1)
			invoke := func(ctx context.Context, key string, s draftSelection, confirm func(context.Context, publish.Preview) bool) (publish.Receipt, error) {
				if !inspect(key, s) {
					return publish.Receipt{}, errors.New("forbidden")
				}
				p := publish.Preview{Repository: s.repository, Base: s.base, Commit: s.commit, Visibility: "private", Content: "positive fixture\n", Patch: "exact patch\n", Metadata: "commit", Coordinated: scenario == "coordinated"}
				if scenario == "changed" {
					p.Repository = "other/repo"
				}
				review, cancel := context.WithTimeout(ctx, 3*time.Second)
				defer cancel()
				if scenario == "expired" {
					cancel()
				}
				approved := confirm(review, p)
				delivered <- approved
				if !approved {
					return publish.Receipt{}, context.Canceled
				}
				return publish.Receipt{URL: addr}, nil
			}
			go draftControl(ctx, server, func() bool { return scenario != "untrusted" }, inspect, invoke)
			reader := bufio.NewReader(client)
			line, err := reader.ReadString('\n')
			if scenario == "untrusted" {
				if line != "offline\n" {
					t.Fatal("untrusted channel accepted")
				}
				return
			}
			if err != nil || line != "owner\n" {
				t.Fatal("missing handshake")
			}
			send := json.NewEncoder(client).Encode
			receive := func() draftResponse {
				raw, err := reader.ReadBytes('\n')
				var response draftResponse
				if err != nil || json.Unmarshal(raw, &response) != nil || strings.Contains(string(raw), start.Key) {
					t.Fatal("malformed reply", err)
				}
				return response
			}
			if send(start) != nil || !receive().Eligible {
				t.Fatal("inspection")
			}
			start.Inspect = false
			if send(start) != nil {
				t.Fatal("start")
			}
			reply := receive()
			if scenario == "changed" || scenario == "coordinated" || scenario == "expired" {
				if reply.Challenge != "" || reply.URL != "" {
					t.Fatal("unexpected approval")
				}
				return
			}
			if reply.Challenge == "" || !strings.Contains(reply.Disclosure, "positive fixture\n") || !strings.Contains(reply.Disclosure, "exact patch\n") {
				t.Fatal("incomplete review")
			}
			answer := draftAnswer{Challenge: reply.Challenge, Approved: true, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(reply.Disclosure)))}
			switch scenario {
			case "wrong digest":
				answer.Digest = "wrong"
			case "wrong challenge":
				answer.Challenge = "wrong"
			case "cancel":
				answer.Approved = false
			}
			if scenario == "disconnect" {
				client.Close()
			} else {
				if send(answer) != nil {
					t.Fatal("answer")
				}
				if (receive().URL == addr) != (scenario == "approved") {
					t.Fatal("unexpected publication result")
				}
			}
			select {
			case sent := <-delivered:
				if sent != (scenario == "approved") {
					t.Fatal("approval bypass")
				}
			case <-ctx.Done():
				t.Fatal("did not release review")
			}
		})
	}
}

func TestDraftSocketAdHoc(t *testing.T) {
	parent, child := net.Pipe()
	defer parent.Close()
	go draftControl(t.Context(), child, publish.TrustedWorkspace, nil, nil)
	b, err := io.ReadAll(parent)
	if err != nil || string(b) != "offline\n" {
		t.Fatal("unsigned channel available")
	}
}

// Exercise the installed helper's real launch transport without opening a GUI.
func TestDesktopDraftLaunch(t *testing.T) {
	binary := *desktopHelper
	if binary == "" {
		t.Skip("requires the Mac headless test bundle")
	}
	repo, err := filepath.EvalSymlinks(repository(t))
	if err != nil {
		t.Fatal(err)
	}
	fd, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	syscall.CloseOnExec(fd[0])
	syscall.CloseOnExec(fd[1])
	parent, child := os.NewFile(uintptr(fd[0]), "owner"), os.NewFile(uintptr(fd[1]), "checkout")
	defer parent.Close()
	defer child.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	home := t.TempDir()
	cmd := exec.CommandContext(ctx, binary, "-desktop", "-desktop-handoff", "-repo", repo, "-listen", "127.0.0.1:0")
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	cmd.Stdout = child
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	child.Close()
	if _, err = io.WriteString(input, strings.Repeat("b", 64)+"\n"); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(parent)
	line, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "http://127.0.0.1:") {
		t.Fatal("missing URL")
	}
	if mode, err := reader.ReadString('\n'); err != nil || mode != "offline\n" {
		t.Fatal("unsigned checkout requested publication")
	}
	input.Close()
	if cmd.Wait() != nil {
		t.Fatal("could not close checkout")
	}
	attempt := exec.CommandContext(ctx, filepath.Join(filepath.Dir(binary), "workngn-publish"), "desktop-session")
	attempt.Dir = home
	attempt.Env = cmd.Env
	if raw, err := attempt.Output(); err == nil || len(raw) != 0 {
		t.Fatal("standalone session accepted")
	}
}
