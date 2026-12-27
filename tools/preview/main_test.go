package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTargets(t *testing.T) {
	for _, bad := range []string{"linux/386", "windows/amd64", "darwin", "linux/arm", "../amd64"} {
		if _, err := selectTargets(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	for _, want := range []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64"} {
		got, err := selectTargets(want)
		if err != nil || len(got) != 1 || got[0] != want {
			t.Fatalf("target %q: %v %v", want, got, err)
		}
	}
}

func TestArchive(t *testing.T) {
	dir := t.TempDir()
	write := func(mode os.FileMode) []byte {
		t.Helper()
		for _, name := range []string{"workngn-next", "workngn-handoff", "workngn-publish", "LICENSE", "QUICKSTART.md", "secret"} {
			path := filepath.Join(dir, name)
			if err := os.WriteFile(path, []byte(name), mode); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, time.Time{}, time.Unix(int64(mode), 0)); err != nil {
				t.Fatal(err)
			}
		}
		var buf bytes.Buffer
		if err := archive(&buf, dir, "preview"); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	first := write(0600)
	if !bytes.Equal(first, write(0700)) {
		t.Fatal("archive changed with filesystem metadata")
	}
	gz, err := gzip.NewReader(bytes.NewReader(first))
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for i, name := range []string{"workngn-next", "workngn-handoff", "workngn-publish", "LICENSE", "QUICKSTART.md"} {
		h, err := tr.Next()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		mode := int64(0755)
		if i >= 3 {
			mode = 0644
		}
		if err != nil || h.Name != "preview/"+name || string(data) != name || h.Mode != mode || h.ModTime.Unix() != 0 {
			t.Fatalf("%+v %q %v", h, data, err)
		}
	}
	if _, err := tr.Next(); err != io.EOF {
		t.Fatalf("unexpected entry or error: %v", err)
	}
}
