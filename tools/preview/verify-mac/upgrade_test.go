package main

import (
	"crypto/sha256"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const testPlist = `{
	"CFBundleIdentifier": "ai.workngn.next.preview",
	"CFBundlePackageType": "APPL",
	"CFBundleExecutable": "Workngn",
	"CFBundleShortVersionString": "0.1.0",
	"CFBundleVersion": "1",
	"LSMinimumSystemVersion": "13.0",
	"CFBundleName": "Workngn Next"
}`

func TestBundleInfo(t *testing.T) {
	for _, part := range []string{"ai.workngn.next.preview", "APPL", "Workngn", "0.1.0", "13.0", "CFBundleVersion"} {
		if _, err := parseBundle([]byte(strings.Replace(testPlist, part, "other", 1))); err == nil {
			t.Errorf("accepted invalid %s", part)
		}
	}
}

func TestUpgradeComparison(t *testing.T) {
	previous, err := parseBundle([]byte(testPlist))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		version, build, minimum, wantError string
	}{
		{"0.1.0", "1", "13.0", ""},
		{"0.1.0", "10", "13.10", ""},
		{"0.2", "1", "13.9", ""},
		{"0.0.9", "2", "13.0", "version"},
		{"0.1", "0", "13.0", "build"},
		{"0.1.0", "2", "13.10.1", "macOS"},
	} {
		data := strings.NewReplacer("0.1.0", tc.version, `"1"`, `"`+tc.build+`"`, "13.0", tc.minimum).Replace(testPlist)
		candidate, err := parseBundle([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		err = compareBundles(previous, candidate, "13.10")
		if tc.wantError == "" && err != nil || tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
			t.Errorf("%s/%s macOS %s: %v", tc.version, tc.build, tc.minimum, err)
		}
	}
	if compareBundles(previous, previous, "12.6") == nil || compareBundles(previous, previous, "") == nil {
		t.Fatal("accepted an unsupported or missing host version")
	}
}

func TestUpgradeRequiresTwoPinsAndRevisions(t *testing.T) {
	old := preview{reviewed, "previous", strings.Repeat("a", 64)}
	next := preview{strings.Repeat("b", 40), "candidate", strings.Repeat("c", 64)}
	for _, inputs := range [][2]preview{
		{old, old},
		{{old.commit, old.dir, ""}, next},
		{old, {next.commit, next.dir, ""}},
		{old, {next.commit, next.dir, "short"}},
	} {
		err := upgrade(inputs[0], inputs[1])
		if err == nil || (!strings.Contains(err.Error(), "distinct") && !strings.Contains(err.Error(), "SHA-256")) {
			t.Fatalf("expected an input error, got %v", err)
		}
	}
}

func TestChangedFiles(t *testing.T) {
	dir, digest := fixture(t, nil)
	old, err := unpack(reviewed, dir, digest, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	next, err := unpack(reviewed, dir, digest, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	next.hashes["manifest.json"] = sha256.Sum256([]byte("new revision"))
	if files := changedFiles(old, next); len(files) != 0 {
		t.Fatalf("unexpected changes %v", files)
	}
	want := []string{"workngn-next", contents + "Resources/Team.html"}
	for _, name := range want {
		if old.hashes[name] != sha256.Sum256([]byte(name)) {
			t.Fatalf("missing verified hash for %s", name)
		}
		next.hashes[name] = sha256.Sum256([]byte("updated payload"))
	}
	if files := changedFiles(old, next); !slices.Equal(files, want) {
		t.Fatalf("changed files %v, want %v", files, want)
	}
}

func TestUpgradeHistory(t *testing.T) {
	repo := t.TempDir()
	t.Chdir(repo)
	t.Setenv("GIT_DIR", filepath.Join(repo, ".git"))
	t.Setenv("GIT_WORK_TREE", repo)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=Example", "-c", "user.email=test@example.invalid"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s: %v", args, out, err)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "--template=")
	tree := git("mktree")
	first := git("commit-tree", tree, "-m", "first")
	second := git("commit-tree", tree, "-p", first, "-m", "second")
	other := git("commit-tree", tree, "-p", first, "-m", "other")
	if err := checkHistory(first, second); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{second, first}, {other, second}, {first, strings.Repeat("0", 40)}} {
		if checkHistory(pair[0], pair[1]) == nil {
			t.Fatal("accepted reverse, diverged or incomplete history")
		}
	}
}
