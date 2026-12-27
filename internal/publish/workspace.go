package publish

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

var (
	errConfig      = errors.New("choose a trusted Git and GitHub CLI, private GitHub configuration and a github.com owner/repository and base branch")
	errHistory     = errors.New("the remote base or the accepted change no longer matches the review")
	errDestination = errors.New("cannot verify the repository, branch or draft on github.com")
	errApproval    = errors.New("review and approve this exact destination and commit before publishing")
	errDelivery    = errors.New("could not confirm publication. Check the branch and draft before retrying")
	repository     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_.-]{1,100}$`)
	branch         = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._/-]{0,199}$`)
	ticket         = regexp.MustCompile(`^WNG-[1-9][0-9]{0,18}$`)
	sha            = regexp.MustCompile(`^[a-f0-9]{40}$`)
)

func inside(root, path string) bool {
	ancestor, err := os.Stat(root)
	if err != nil {
		return true
	}
	for {
		current, err := os.Stat(path)
		if err != nil || os.SameFile(current, ancestor) {
			return true
		}
		if filepath.Dir(path) == path {
			return false
		}
		path = filepath.Dir(path)
	}
}

func (p *Publisher) validate(a Accepted) error {
	_, name, _ := strings.Cut(p.Repository, "/")
	if !repository.MatchString(p.Repository) || name == "." || name == ".." || strings.HasSuffix(strings.ToLower(name), ".git") || !branch.MatchString(p.Base) || strings.Contains(p.Base, "..") || strings.Contains(p.Base, "//") {
		return errConfig
	}
	maxPatch := 128 << 10
	if a.manualFiles != nil {
		maxPatch = 2 << 20
	}
	if !ticket.MatchString(a.TicketID) || !sha.MatchString(a.Commit) || !sha.MatchString(a.Base) || a.Commit == a.Base || len(a.Patch) == 0 || len(a.Patch) > maxPatch {
		return errHistory
	}
	for _, path := range []*string{&p.Checkout, &p.Git, &p.GH, &p.GHConfigDir} {
		if !filepath.IsAbs(*path) {
			return errConfig
		}
		real, err := filepath.EvalSymlinks(*path)
		if err != nil {
			return errConfig
		}
		*path = real
	}
	info, err := os.Stat(p.GHConfigDir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() || inside(p.Checkout, p.GHConfigDir) || inside(p.GHConfigDir, p.Checkout) {
		return errConfig
	}
	for _, path := range []string{p.Git, p.GH} {
		file, err := os.Stat(path)
		if err != nil || !file.Mode().IsRegular() || file.Mode()&0111 == 0 || file.Mode()&0022 != 0 || inside(p.Checkout, path) {
			return errConfig
		}
	}
	for _, sub := range []string{".git", ".git/objects", ".git/objects/info"} {
		info, err := os.Lstat(filepath.Join(p.Checkout, sub))
		if err != nil || !info.IsDir() {
			return errConfig
		}
	}
	if _, err := os.Lstat(filepath.Join(p.Checkout, ".git/objects/info/alternates")); !os.IsNotExist(err) {
		return errConfig
	}
	if strings.ContainsAny(p.Checkout, ":\n\r") {
		return errConfig
	}
	return nil
}

type workspace struct {
	Publisher
	ctx context.Context
	dir string
}

type limited struct{ out bytes.Buffer }

func (w *limited) Write(b []byte) (int, error) {
	if len(b)+w.out.Len() > 2<<20 {
		return 0, errDestination
	}
	return w.out.Write(b)
}

// The CLIs never run in the selected checkout. Nothing is inherited from the
// agent environment. Only the owner's gh handles authentication.
func (w workspace) command(binary string, local bool, input string, args ...string) (string, error) {
	cmd := exec.CommandContext(w.ctx, binary, args...)
	cmd.Dir = w.dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + w.dir, "TMPDIR=" + w.dir, "LC_ALL=C",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_ALLOW_PROTOCOL=https", "GIT_TERMINAL_PROMPT=0",
		"GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_CEILING_DIRECTORIES=" + filepath.Dir(w.dir),
		"GH_HOST=github.com", "GH_CONFIG_DIR=" + w.GHConfigDir, "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "WORKNGN_GH=" + w.GH}
	if local {
		cmd.Env = append(cmd.Env, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+filepath.Join(w.Checkout, ".git/objects"))
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	var out limited
	cmd.Stdout = &out
	cmd.Stdin = strings.NewReader(input)
	if err := cmd.Run(); err != nil {
		if w.ctx.Err() != nil {
			return "", w.ctx.Err()
		}
		return "", errDestination
	}
	return out.out.String(), nil
}

func (w workspace) git(input string, args ...string) (string, error) {
	flags := []string{"--no-pager", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false", "-c", "http.followRedirects=false", "-c", "credential.helper=", "-c", `credential.helper=!exec "$WORKNGN_GH" auth git-credential`, "-c", "gc.auto=0", "-c", "maintenance.auto=false", "-c", "fetch.fsckObjects=true"}
	return w.command(w.Git, false, input, append(flags, args...)...)
}

func (w workspace) url() string { return "https://github.com/" + w.Repository + ".git" }

// Read only the objects we need. The repository config, checkout,
// references and any remotes it defines have no role in publication.
func (w workspace) read(kind, id string) (string, error) {
	return w.command(w.Git, true, "", "--no-pager", "-c", "core.hooksPath=/dev/null", "cat-file", kind, id)
}
