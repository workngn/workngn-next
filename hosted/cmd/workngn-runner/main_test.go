package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func localOptions() options {
	return options{"https://stage-" + strings.Repeat("a", 26) + ".localhost:1234/team/", strings.Repeat("0", 64), "12345678-1234-1234-1234-123456789abc", "sample"}
}

func TestLoopbackOnly(t *testing.T) {
	base := localOptions()
	if !base.valid() {
		t.Fatal("stage rejected")
	}
	for _, endpoint := range []string{"https://localhost:1234/team/", base.url + "?query", strings.Replace(base.url, "https", "http", 1),
		strings.Replace(base.url, ".localhost", ".invalid", 1), strings.Replace(base.url, "stage-", "user@stage-", 1)} {
		other := base
		other.url = endpoint
		if other.valid() {
			t.Fatal("unexpected endpoint")
		}
	}
	for _, slug := range []string{"/private", "../repository", "design/kit", "", "a\n"} {
		other := base
		other.project = slug
		if other.valid() {
			t.Fatal("invalid project accepted")
		}
	}
}

func TestCheckoutAndLocalConsent(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := inspect(dir); ok {
		t.Fatal("plain directory accepted")
	}
	for _, part := range []string{"refs", "objects"} {
		if err := os.MkdirAll(filepath.Join(dir, ".git", part), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	c, ok := inspect(dir)
	if !ok || !c.current() {
		t.Fatal("synthetic root rejected")
	}
	t.Chdir(dir)
	var out bytes.Buffer
	if run(localOptions(), strings.NewReader("enroll another\n"), &out) == nil || strings.Contains(out.String(), dir) || strings.Contains(out.String(), "Comparison reference") {
		t.Fatal("failed consent")
	}
	if err := os.Rename(".git", "old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("old", ".git"); err != nil {
		t.Fatal(err)
	}
	if c.current() {
		t.Fatal("symlinked metadata accepted")
	}
}
