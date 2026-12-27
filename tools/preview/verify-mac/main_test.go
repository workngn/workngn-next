package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	reviewed = "0123456789abcdef0123456789abcdef01234567"
	folder   = "workngn-next-0123456789ab-darwin-arm64-mac"
	manifest = `{"target":"darwin\/arm64","applicationCommit":"` + reviewed + `","signing":"local ad hoc","notarized":false,"goVersion":"go1.27.4","macOSSDK":"27.3","swiftVersion":"Apple Swift version 6.4.4 (swiftlang-6.4.4.3.6 clang-2100.5.3.3)\nTarget: arm64-apple-macosx27.3.0"}`
)

func TestManifest(t *testing.T) {
	if _, err := parseManifest([]byte(manifest), reviewed); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ old, replacement string }{
		{reviewed, reviewed[:39] + "8"},
		{`darwin\/arm64`, "linux/arm64"},
		{"local ad hoc", "Developer ID"},
		{`"notarized":false,`, ""},
		{"false", "true"},
		{"false", "null"},
		{"false", `"false"`},
		{"false", `true,"notarized":false`},
		{"signing", "Signing"},
		{"false", `false,"extra":1`},
		{"go1.27.4", ""},
		{"27.3", "unknown"},
		{"Apple Swift version", " "},
		{"arm64-apple", "x86_64-apple"},
		{"}", "}{}"},
	} {
		data := strings.Replace(manifest, tc.old, tc.replacement, 1)
		if _, err := parseManifest([]byte(data), reviewed); err == nil {
			t.Errorf("accepted %s", data)
		}
	}
}

type member struct {
	name string
	mode os.FileMode
	data string
}

// Recompute the outer hashes even for malformed ZIPs. A matching SHA256SUMS
// alone must never make a broken payload pass.
func fixture(t *testing.T, change func([]member) []member) (string, string) {
	t.Helper()
	var files []member
	var sums strings.Builder
	for _, file := range payload {
		data := file.name
		if file.name == "manifest.json" {
			data = manifest
		}
		files = append(files, member{folder + "/" + file.name, file.mode, data})
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256([]byte(data)), file.name)
	}
	files = append(files, member{folder + "/SHA256SUMS", 0600, sums.String()})
	if change != nil {
		files = change(files)
	}
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, f := range files {
		h := &zip.FileHeader{Name: f.name}
		h.SetMode(f.mode)
		entry, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(f.data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	digest := fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
	outer := fmt.Sprintf("%s  %s.zip\n%x  manifest.json\n", digest, folder, sha256.Sum256([]byte(manifest)))
	for name, data := range map[string][]byte{
		folder + ".zip": buf.Bytes(), "manifest.json": []byte(manifest), "SHA256SUMS": []byte(outer),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir, digest
}

func TestPreview(t *testing.T) {
	dir, digest := fixture(t, nil)
	for _, pin := range []string{"", digest} {
		dest := t.TempDir()
		got, err := unpack(reviewed, dir, pin, dest)
		if err != nil || got.digest != digest || got.goVersion != "go1.27.4" {
			t.Fatalf("unpack: %+v, %v", got, err)
		}
		info, err := os.Stat(filepath.Join(dest, "Workngn Next.app/Contents/Helpers/workngn-team-bridge"))
		if err != nil || info.Mode() != 0700 {
			t.Fatalf("team bridge: %v, %v", info, err)
		}
	}
	for _, rev := range []string{reviewed[:12], reviewed[:39] + "8", reviewed[:39] + "z"} {
		if _, err := unpack(rev, dir, digest, t.TempDir()); err == nil {
			t.Errorf("accepted commit %q", rev)
		}
	}
	if _, err := unpack(reviewed, dir, strings.Repeat("0", 64), t.TempDir()); err == nil {
		t.Fatal("accepted a different ZIP digest")
	}
}

func TestOuterFiles(t *testing.T) {
	for _, name := range []string{"extra.zip", "SHA256SUMS", "manifest.json", folder + ".zip", "symlink"} {
		t.Run(name, func(t *testing.T) {
			dir, _ := fixture(t, nil)
			if name == "symlink" {
				path := filepath.Join(dir, "manifest.json")
				other := filepath.Join(t.TempDir(), "manifest.json")
				if err := os.Rename(path, other); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(other, path); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(filepath.Join(dir, name), []byte("changed"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := unpack(reviewed, dir, "", t.TempDir()); err == nil {
				t.Fatal("accepted invalid output directory")
			}
		})
	}
}

func TestZIP(t *testing.T) {
	for name, change := range map[string]func([]member) []member{
		"wrong root":       func(f []member) []member { f[0].name = "wrong/workngn-next"; return f },
		"parent":           func(f []member) []member { f[0].name = folder + "/../other"; return f },
		"extra":            func(f []member) []member { return append(f, member{folder + "/extra", 0600, "extra"}) },
		"missing":          func(f []member) []member { return f[1:] },
		"duplicate":        func(f []member) []member { f[1] = f[0]; return f },
		"symlink":          func(f []member) []member { f[0].mode |= os.ModeSymlink; return f },
		"lost execute bit": func(f []member) []member { f[0].mode = 0600; return f },
		"changed binary":   func(f []member) []member { f[0].data += "!"; return f },
		"incomplete sums": func(f []member) []member {
			_, f[len(f)-1].data, _ = strings.Cut(f[len(f)-1].data, "\n")
			return f
		},
		"different inner manifest with matching hashes": func(f []member) []member {
			i := len(f) - 2
			f[i].data += "\n"
			f[i+1].data = strings.Replace(f[i+1].data, fmt.Sprintf("%x", sha256.Sum256([]byte(manifest))),
				fmt.Sprintf("%x", sha256.Sum256([]byte(f[i].data))), 1)
			return f
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir, digest := fixture(t, change)
			if _, err := unpack(reviewed, dir, digest, t.TempDir()); err == nil {
				t.Fatal("accepted invalid ZIP")
			}
		})
	}
}
