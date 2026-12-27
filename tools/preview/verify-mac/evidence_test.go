package main

import (
	"bytes"
	"crypto/sha256"
	"strings"
	"testing"
)

func TestEvidenceReport(t *testing.T) {
	old := verification{digest: strings.Repeat("a", 64), bundle: bundleInfo{Version: "0.1.0", Build: "1", Minimum: "13.0"}}
	next := old
	next.digest = strings.Repeat("b", 64)
	next.hashes = map[string][sha256.Size]byte{contents + "Resources/Team.html": sha256.Sum256([]byte("new"))}
	pair := comparison{reviewed, strings.Repeat("c", 40), old, next, "15.1"}
	var out bytes.Buffer
	if err := pair.writeEvidence(&out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{reviewed, pair.candidate, old.digest, next.digest, "macOS 15.1", "Changed files | 1", "BLOCKED", "Developer ID", "Notarization", "Live account", "Manual", "rollback"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(out.String(), "/") {
		t.Error("unexpected path in report")
	}
}

func TestEvidenceFailsClosed(t *testing.T) {
	old := preview{reviewed, "/private/previous", strings.Repeat("a", 64)}
	next := preview{strings.Repeat("b", 40), "/private/candidate", strings.Repeat("c", 64)}
	for _, pair := range [][2]preview{{old, next}, {old, old}, {old, {next.commit, next.dir, ""}}} {
		var out bytes.Buffer
		err := evidence(&out, pair[0], pair[1])
		if err == nil || out.Len() != 0 || strings.Contains(err.Error(), "/") {
			t.Fatalf("unexpected report or diagnostic: %q %v", out.String(), err)
		}
	}
}
