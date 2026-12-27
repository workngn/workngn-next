//go:build teamsmoke

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestStageBrowser(t *testing.T) {
	dir := t.TempDir()
	pg, err := exec.LookPath("pg_ctl")
	if err != nil {
		t.Fatal("need PostgreSQL tools on PATH")
	}
	bin := filepath.Join(dir, "workngn-stage")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %s", out)
	}
	runner := filepath.Join(dir, "workngn-runner")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", runner, "../workngn-runner").CombinedOutput(); err != nil {
		t.Fatalf("runner build: %s", out)
	}
	if out, err := exec.CommandContext(t.Context(), "node", "testdata/stage.cjs", bin, filepath.Dir(pg), runner, dir).CombinedOutput(); err != nil {
		t.Fatalf("staging rehearsal: %s", out)
	}
}

func TestLocalStageBrowser(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Mac local mode")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	pg, err := exec.LookPath("pg_ctl")
	if err != nil {
		t.Fatal("need PostgreSQL 19 tools on PATH")
	}
	bin := filepath.Join(dir, "workngn-stage")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %s", out)
	}
	if out, err := exec.CommandContext(t.Context(), "node", "testdata/stage.cjs", bin, filepath.Dir(pg), "local", dir).CombinedOutput(); err != nil {
		t.Fatalf("restart rehearsal: %s", out)
	}
}
