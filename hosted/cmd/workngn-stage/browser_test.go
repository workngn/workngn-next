//go:build teamsmoke

package main

import (
	"os/exec"
	"path/filepath"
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
	if out, err := exec.CommandContext(t.Context(), "node", "testdata/stage.cjs", bin, filepath.Dir(pg)).CombinedOutput(); err != nil {
		t.Fatalf("staging rehearsal: %s", out)
	}
}
