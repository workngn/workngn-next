package publish

import (
	"strings"
	"testing"
)

func TestTrustedBuildBoundary(t *testing.T) {
	if TrustedWorkspace() || DesktopSession(t.Context()) == nil {
		t.Fatal("unsigned build enabled publishing")
	}
	const root = "/Applications/Workngn Next.app/Contents/"
	const team = "SAMPLE1234"
	for _, publisher := range []bool{false, true} {
		exe := root + "Helpers/workngn"
		if publisher {
			exe += "-publish"
		}
		calls := 0
		check := func(pid int, path, req string) bool {
			calls++
			if !strings.Contains(req, team) || !strings.Contains(req, "anchor apple generic") || !strings.Contains(req, "100.6.1.13") {
				return false
			}
			if pid == 7 {
				if publisher {
					return path == root+"Helpers/workngn" && strings.HasSuffix(req, `.workspace"`)
				}
				return path == root+"MacOS/Workngn" && strings.HasSuffix(req, `.preview"`)
			}
			return pid == 8 && path == exe
		}
		if !checkPair(team, publisher, exe, 8, 7, check) || calls != 2 {
			t.Fatal("valid fixture rejected")
		}
		if checkPair("", publisher, exe, 8, 7, check) || checkPair(team, publisher, exe, 8, 1, check) || checkPair(team, publisher, "/tmp/helper", 8, 7, check) || checkPair(team, publisher, exe, 0, 7, check) {
			t.Fatal("invalid trust chain")
		}
	}
}
