package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Even an unlocked owner with a working provider cannot route a Claude
// ticket to it. The disabled provider must never fall back to another runner.
func TestClaudeDisabledForUnlockedOwner(t *testing.T) {
	f := withFixture(t)
	f.start(t)
	bin := t.TempDir()
	cli := filepath.Join(bin, "claude")
	if err := os.WriteFile(cli, []byte("#!/bin/sh\n: > \"$0.called\"\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	load := func() []byte {
		b, err := f.app.root.ReadFile("state.json")
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before := load()
	req := f.request(t, f.owner, "tickets", `{"title":"Private example","provider":"claude"}`)
	res, err := f.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var problem struct{ Error string }
	if res.StatusCode != 400 || json.NewDecoder(res.Body).Decode(&problem) != nil || !strings.Contains(problem.Error, "Claude Code") {
		t.Fatal("expected an explicit Claude Code refusal")
	}
	f.call(t, f.owner, first+"run", `{"provider":"claude","approved":true}`, 400)
	if !bytes.Equal(before, load()) {
		t.Fatal("unsupported request changed saved tickets")
	}
	for _, marker := range []string{cli + ".called", filepath.Join(f.app.codex.cli.Home, "called")} {
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatal("executed a provider")
		}
	}
}

func TestClaudeHistoryCannotBecomeRunnable(t *testing.T) {
	repo, data := repository(t), t.TempDir()
	h := history{Version: 1, Repo: repo, Tickets: []ticket{{ID: "WNG-1", Status: "running", Provider: "claude"}}}
	b, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(data, "state.json")
	if err := os.WriteFile(name, b, 0600); err != nil {
		t.Fatal(err)
	}
	if a, err := openApp(repo, data); err == nil {
		a.close()
		t.Fatal("recovered unsupported provider into a retryable ticket")
	}
	if saved, err := os.ReadFile(name); err != nil || !bytes.Equal(saved, b) {
		t.Fatal("rewrote unsupported history")
	}
}
