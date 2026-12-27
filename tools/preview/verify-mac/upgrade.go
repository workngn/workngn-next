package main

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type comparison struct {
	previous, candidate string
	old, next           verification
	host                string
}

// Preview builds can share the same marketing version and build number.
// Use the reviewed commits to establish direction, never the ZIP names.
func preflight(previous, candidate preview) (comparison, error) {
	if previous.commit == candidate.commit {
		return comparison{}, fmt.Errorf("an upgrade requires two distinct reviewed commits")
	}
	pin := regexp.MustCompile(`^[0-9a-f]{64}$`)
	if !pin.MatchString(previous.pin) || !pin.MatchString(candidate.pin) {
		return comparison{}, fmt.Errorf("both archives require a separately recorded lowercase ZIP SHA-256")
	}
	old, err := verify(previous, true)
	if err != nil {
		return comparison{}, fmt.Errorf("previous preview: %w", err)
	}
	next, err := verify(candidate, true)
	if err != nil {
		return comparison{}, fmt.Errorf("candidate preview: %w", err)
	}
	if err := checkHistory(previous.commit, candidate.commit); err != nil {
		return comparison{}, err
	}
	out, err := exec.Command("/usr/bin/sw_vers", "-productVersion").Output()
	if err != nil {
		return comparison{}, fmt.Errorf("read macOS version: %w", err)
	}
	host := strings.TrimSpace(string(out))
	if err := compareBundles(old.bundle, next.bundle, host); err != nil {
		return comparison{}, err
	}
	return comparison{previous.commit, candidate.commit, old, next, host}, nil
}

func upgrade(previous, candidate preview) error {
	pair, err := preflight(previous, candidate)
	if err != nil {
		return err
	}
	old, next := pair.old, pair.next
	fmt.Println("Mac archive preflight passed. The candidate descends from the previous commit.")
	fmt.Printf("Apple silicon, macOS %s. Both manifests declare local ad hoc signing and no notarization.\n", pair.host)
	fmt.Println("Previous", previous.commit)
	fmt.Printf("  %s, %s\n  ZIP SHA-256 %s\n", old.bundle, old.goVersion, old.digest)
	fmt.Println("Candidate", candidate.commit)
	fmt.Printf("  %s, %s\n  ZIP SHA-256 %s\n", next.bundle, next.goVersion, next.digest)
	changed := changedFiles(old, next)
	fmt.Printf("%d payload files changed (excluding manifest and checksums)\n", len(changed))
	for _, name := range changed {
		fmt.Println(" ", name)
	}
	fmt.Println("Workspace compatibility and recovery are untested. No app was installed or launched.")
	fmt.Println("For rollback, keep the previous ZIP and use a separate copy of its pre-upgrade backup. Preserve updated data separately.")
	return nil
}

func changedFiles(old, next verification) []string {
	var changed []string
	for _, file := range payload {
		if file.name != "manifest.json" && old.hashes[file.name] != next.hashes[file.name] {
			changed = append(changed, file.name)
		}
	}
	return changed
}

func checkHistory(previous, candidate string) error {
	// An incomplete local history must fail offline, even in a partial clone.
	cmd := exec.Command("git", "--no-replace-objects", "merge-base", "--is-ancestor", previous, candidate)
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_TERMINAL_PROMPT=0")
	if err := cmd.Run(); err != nil {
		if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() == 1 {
			return fmt.Errorf("candidate does not descend from the previous commit in local history")
		}
		return fmt.Errorf("check ancestry in a trusted local Git checkout containing both revisions: %w", err)
	}
	return nil
}

type bundleInfo struct {
	ID         string `json:"CFBundleIdentifier"`
	Kind       string `json:"CFBundlePackageType"`
	Executable string `json:"CFBundleExecutable"`
	Version    string `json:"CFBundleShortVersionString"`
	Build      string `json:"CFBundleVersion"`
	Minimum    string `json:"LSMinimumSystemVersion"`
}

func (b bundleInfo) String() string {
	return fmt.Sprintf("app %s (build %s), requires macOS %s", b.Version, b.Build, b.Minimum)
}

func parseBundle(data []byte) (bundleInfo, error) {
	var b bundleInfo
	if err := json.Unmarshal(data, &b); err != nil {
		return b, fmt.Errorf("Info.plist: %w", err)
	}
	if b.ID != "ai.workngn.next.preview" || b.Kind != "APPL" || b.Executable != "Workngn" {
		return b, fmt.Errorf("unexpected Workngn preview bundle identity or executable")
	}
	if !dotted.MatchString(b.Version) || !dotted.MatchString(b.Build) || !dotted.MatchString(b.Minimum) {
		return b, fmt.Errorf("invalid app version, build or minimum macOS in Info.plist")
	}
	return b, nil
}

var dotted = regexp.MustCompile(`^[0-9]{1,9}(\.[0-9]{1,9}){0,2}$`)

// Dotted versions are numeric. For example, 13.10 follows 13.9 and 13 equals 13.0.
func compareVersion(a, b string) int {
	parts := func(v string) []int {
		n := make([]int, 3)
		for i, part := range strings.Split(v, ".") {
			n[i], _ = strconv.Atoi(part) // Inputs match dotted.
		}
		return n
	}
	return slices.Compare(parts(a), parts(b))
}

func compareBundles(old, next bundleInfo, host string) error {
	if !dotted.MatchString(host) || compareVersion(host, old.Minimum) < 0 || compareVersion(host, next.Minimum) < 0 {
		return fmt.Errorf("macOS %q must meet both declared minimums (%s and %s)", host, old.Minimum, next.Minimum)
	}
	version := compareVersion(next.Version, old.Version)
	if version < 0 {
		return fmt.Errorf("candidate app version decreased from %s to %s", old.Version, next.Version)
	}
	if version == 0 && compareVersion(next.Build, old.Build) < 0 {
		return fmt.Errorf("candidate build decreased from %s to %s for app version %s", old.Build, next.Build, next.Version)
	}
	return nil
}
