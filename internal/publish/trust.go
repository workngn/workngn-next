package publish

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
)

// No approved release identity yet. Never set this from configuration,
// environment variables, command arguments or the selected checkout.
const draftSigningTeam = ""

func signedPair(publisher bool) bool {
	pid := os.Getppid()
	exe, err := os.Executable()
	if err != nil || pid <= 1 {
		return false
	}
	return checkPair(draftSigningTeam, publisher, exe, os.Getpid(), pid, signedProcess) && os.Getppid() == pid
}

func checkPair(team string, publisher bool, exe string, pid, parent int, verify func(int, string, string) bool) bool {
	if !regexp.MustCompile("^[A-Z0-9]{10}$").MatchString(team) {
		return false
	}
	rule := `anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] exists and certificate leaf[field.1.2.840.113635.100.6.1.13] exists and certificate leaf[subject.OU] = "` + team + `" and identifier "ai.workngn.next.preview`
	bundle := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	if !filepath.IsAbs(bundle) || filepath.Ext(bundle) != ".app" {
		return false
	}
	app := filepath.Join(bundle, "Contents/MacOS/Workngn")
	server := filepath.Join(bundle, "Contents/Helpers/workngn")
	child := server
	caller := app
	selfID, parentID := ".workspace", ""
	if publisher {
		child = server + "-publish"
		caller = server
		selfID, parentID = ".publisher", ".workspace"
	}
	return exe == child && verify(parent, caller, rule+parentID+`"`) && verify(pid, child, rule+selfID+`"`)
}

func TrustedWorkspace() bool { return signedPair(false) }

// DesktopSession is intentionally unavailable to ordinary command invocations.
// Require the signed workspace parent and its private inherited socket.
func DesktopSession(ctx context.Context) error {
	if !signedPair(true) {
		return errApproval
	}
	syscall.CloseOnExec(3)
	f := os.NewFile(3, "publisher")
	if f == nil {
		return errApproval
	}
	socket, err := net.FileConn(f)
	f.Close()
	if err != nil {
		return errApproval
	}
	if _, ok := socket.(*net.UnixConn); !ok {
		socket.Close()
		return errApproval
	}
	return serveSession(ctx, socket, trustedDesktop)
}
