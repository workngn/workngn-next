package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLocalApprovalNeedsRegisteredAlias(t *testing.T) {
	p := newPairing(io.Discard)
	p.accounts = map[string]string{"alice": "stable-id"}
	a, ok := p.reserve("ref")
	if !ok || p.decide("ref", "anonymous") || !p.decide("ref", "alice") {
		t.Fatal("operator roster bypassed")
	}
	proof, ok := p.issue("ref", a)
	who, err := p.verify(context.Background(), proof)
	if !ok || err != nil || who.Issuer != localIssuer || who.ID != "stable-id" {
		t.Fatal("alias confused with subject")
	}
}

func TestLocalDirectoryProtection(t *testing.T) {
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(d, 0700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(d, "trial")
	if _, err := lockLocal(dir, false); err == nil {
		t.Fatal("opened a missing folder")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created a missing folder")
	}
	lock, err := lockLocal(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if _, err := lockLocal(dir, true); err == nil {
		t.Fatal("overwrote existing directory")
	}
	if _, err := lockLocal(dir, false); err == nil {
		t.Fatal("concurrent open")
	}
	if err := os.Symlink(dir, filepath.Join(d, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := lockLocal(filepath.Join(d, "link"), false); err == nil {
		t.Fatal("opened symlink")
	}
	if err := os.Symlink(d, filepath.Join(dir, "wal")); err != nil {
		t.Fatal(err)
	}
	if err := privateTree(dir); err == nil {
		t.Fatal("accepted linked WAL")
	}
}

// Only start PostgreSQL inside a private synthetic directory. Never use
// an inherited server, service definition or login profile.
func TestLocalStorageGates(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Mac local mode")
	}
	pg, e := exec.LookPath("pg_ctl")
	if e != nil {
		t.Skip("requires PostgreSQL 19")
	}
	pg = filepath.Dir(pg)
	if out, e := exec.Command(filepath.Join(pg, "postgres"), "-V").Output(); e != nil || !strings.Contains(string(out), " 19.") {
		t.Skip("requires PostgreSQL 19")
	}
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(root, "stage")
	if err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".").Run(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "local team")
	data := filepath.Join(dir, "data")
	run := func(name string, args ...string) error {
		cmd := exec.CommandContext(t.Context(), name, args...)
		cmd.Dir = root
		cmd.Env = []string{"LC_ALL=C", "HOME=" + root, "PATH=/usr/bin:/bin", "PGHOST=blocked.invalid"}
		return cmd.Run()
	}
	stage := func(ok bool, mode string, args ...string) {
		t.Helper()
		err := run(bin, append([]string{"-pg-bin", pg, "-local", mode, "-dir", dir}, args...)...)
		if (err == nil) != ok {
			t.Fatalf("unexpected %s result: %v", mode, err)
		}
	}
	stage(false, "open")
	stage(false, "init", "-accounts", "alice,alice")
	stage(true, "init", "-accounts", "alice,bob")
	stage(false, "init", "-accounts", "alice,bob")
	stage(true, "open")
	stage(false, "enable", "-accounts", "unknown")
	stage(true, "disable", "-accounts", "alice")
	stage(true, "enable", "-accounts", "alice")
	stale := func(p string) {
		if err := writeNew(p, "fixture"); err != nil {
			t.Fatal(err)
		}
		stage(false, "open")
		if b, err := os.ReadFile(p); err != nil || string(b) != "fixture" {
			t.Fatal("overwrote stale guard")
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	stale(filepath.Join(dir, "in-use"))
	stale(filepath.Join(data, "postmaster.pid"))
	wal := filepath.Join(data, "pg_wal")
	if err := os.Chmod(wal, 0755); err != nil {
		t.Fatal(err)
	}
	stage(false, "open")
	if err := os.Chmod(wal, 0700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(data, "postgresql.conf")
	prior, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(cfg, append(prior, []byte("\n# changed\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	stage(false, "open")
	if err = os.WriteFile(cfg, prior, 0600); err != nil {
		t.Fatal(err)
	}
	copyDir := filepath.Join(root, "copy")
	stage(true, "backup", "-archive", copyDir)
	stage(false, "backup", "-archive", copyDir)
	if err := verifyArchive(copyDir); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(copyDir, "00.bin"), []byte("damage"), 0600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "restore")
	if err = run(bin, "-pg-bin", pg, "-local", "restore", "-dir", target, "-archive", copyDir, "-closed", "-", "-grants", "none"); err == nil {
		t.Fatal("corrupt archive accepted")
	}
	if _, e := os.Stat(target); !os.IsNotExist(e) {
		t.Fatal("created destination for corrupt backup")
	}
	modify := func(sql string) {
		t.Helper()
		socket, err := os.MkdirTemp("/tmp", "workngn-gate-")
		if err != nil {
			t.Fatal(err)
		}
		defer os.Remove(socket)
		ctl := filepath.Join(pg, "pg_ctl")
		if err = run(ctl, "-D", data, "-l", filepath.Join(root, "fixture.log"), "-o", "-h '' -k "+socket, "-w", "start"); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := run(ctl, "-D", data, "-m", "fast", "-w", "stop"); err != nil {
				t.Fatal(err)
			}
		}()
		if err = run(filepath.Join(pg, "psql"), "-X", "-w", "-h", socket, "-U", "bootstrap", "-d", "staging", "-v", "ON_ERROR_STOP=1", "-c", sql); err != nil {
			t.Fatal(err)
		}
	}
	// Leave a synthetic active session in the private cluster.
	// Reopening should disable it before any new sign-in.
	modify("SELECT hosted.issue('operator.local.v1',(SELECT subject::text FROM operator.accounts WHERE alias='alice'),'fixture-only')")
	stage(true, "open")
	modify("DO $$ BEGIN IF EXISTS (SELECT FROM hosted.sessions WHERE active) THEN RAISE EXCEPTION 'active'; END IF; END $$; GRANT workngn_identity TO app")
	stage(false, "open")
	modify("REVOKE workngn_identity FROM app; INSERT INTO hosted.schema_version VALUES(19)")
	stage(false, "open")
	modify("DELETE FROM hosted.schema_version WHERE version=19")
	stage(true, "open")
}
