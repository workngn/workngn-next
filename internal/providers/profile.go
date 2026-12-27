// Package providers runs the owner's Codex CLI with a dedicated profile.
// It never receives a Git checkout as a model workspace.
package providers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// Binary and Home are trusted startup settings, never request parameters.
type Codex struct{ Binary, Home string }

var (
	errProfile  = errors.New("choose a private Workngn Codex profile outside the checkout")
	errCLI      = errors.New("use a supported Codex CLI with standard ChatGPT settings")
	errProtocol = errors.New("Codex stopped or returned an unexpected response")
	errConsent  = errors.New("review this ticket and approve this Codex account and model again")
	errAccount  = errors.New("sign in with ChatGPT in the dedicated Workngn profile")
)

var ErrProfileBusy = errors.New("Workngn is already using this Codex profile")

// LockDesktop reserves an existing profile for the lifetime of a native
// window. Each CLI operation still takes the exclusive directory lock.
func (c Codex) LockDesktop() (*os.File, error) {
	home, err := c.profile()
	if err != nil {
		return nil, err
	}
	markerFile, err := os.OpenFile(filepath.Join(home, marker), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errProfile
	}
	if syscall.Flock(int(markerFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		markerFile.Close()
		return nil, ErrProfileBusy
	}
	return markerFile, nil
}

const marker = ".workngn-codex"
const markerText = "Workngn Codex profile v1\n"

// Init creates a new private profile or checks an existing Workngn profile.
// The parent directory must already exist. Never adopt an existing CLI home.
func (c Codex) Init(repo string) error { return c.prepareProfile(repo, true) }

// Existing validates a dedicated profile without creating one or signing in.
func (c Codex) Existing(repo string) error { return c.prepareProfile(repo, false) }

func (c Codex) prepareProfile(repo string, create bool) error {
	if !filepath.IsAbs(repo) || !filepath.IsAbs(c.Home) || filepath.Clean(c.Home) != c.Home {
		return errProfile
	}
	root, err := filepath.EvalSymlinks(repo)
	if err != nil {
		return errProfile
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(c.Home))
	if err != nil {
		return errProfile
	}
	home := filepath.Join(parent, filepath.Base(c.Home))
	if contains(root, parent) || contains(home, root) {
		return errProfile
	}
	if create {
		if err = os.Mkdir(home, 0700); err == nil {
			if err = os.WriteFile(filepath.Join(home, marker), []byte(markerText), 0600); err != nil {
				return errProfile
			}
		} else if !os.IsExist(err) {
			return errProfile
		}
	}
	verified, err := c.profile()
	if err != nil {
		return err
	}
	if contains(root, verified) || contains(verified, root) {
		return errProfile
	}
	return nil
}

// Use filesystem identities to catch case aliases on macOS.
func contains(ancestor, dir string) bool {
	top, err := os.Stat(ancestor)
	if os.IsNotExist(err) {
		return false
	}
	if err != nil {
		return true
	}
	for {
		info, err := os.Stat(dir)
		if err != nil || os.SameFile(top, info) {
			return true
		}
		if dir == filepath.Dir(dir) {
			return false
		}
		dir = filepath.Dir(dir)
	}
}

func (c Codex) profile() (string, error) {
	if !filepath.IsAbs(c.Home) {
		return "", errProfile
	}
	info, err := os.Lstat(c.Home)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return "", errProfile
	}
	home, err := filepath.EvalSymlinks(c.Home)
	if err != nil {
		return "", errProfile
	}
	for _, name := range []string{marker, "auth.json"} {
		file, err := os.Lstat(filepath.Join(home, name))
		if name == "auth.json" && os.IsNotExist(err) {
			continue
		}
		if err != nil || !file.Mode().IsRegular() || file.Mode().Perm()&0077 != 0 || file.Sys().(*syscall.Stat_t).Nlink != 1 || int(file.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() || (name == marker && file.Size() != int64(len(markerText))) {
			return "", errProfile
		}
	}
	if text, err := os.ReadFile(filepath.Join(home, marker)); err != nil || string(text) != markerText {
		return "", errProfile
	}
	// No user-provided providers, plugins, hooks or custom API endpoints.
	for _, name := range []string{"config.toml", "hooks.json", "AGENTS.md", "AGENTS.override.md", ".codex", ".env"} {
		if _, err := os.Lstat(filepath.Join(home, name)); !os.IsNotExist(err) {
			return "", errProfile
		}
	}
	for _, path := range []string{"/etc/codex/config.toml", "/etc/codex/requirements.toml"} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return "", errCLI
		}
	}
	return home, nil
}

type session struct {
	ctx               context.Context
	cancel            context.CancelFunc
	home, dir, binary string
	lock              *os.File
	rpc               *rpc
	status            Status
}

func (c Codex) open(ctx context.Context, timeout time.Duration) (*session, error) {
	home, err := c.profile()
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(c.Binary) {
		return nil, errCLI
	}
	binary, err := filepath.EvalSymlinks(c.Binary)
	if err != nil {
		return nil, errCLI
	}
	info, err := os.Stat(binary)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Mode()&0111 == 0 {
		return nil, errCLI
	}
	lock, err := os.Open(home)
	if err != nil {
		return nil, errProfile
	}
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		lock.Close()
		return nil, ErrProfileBusy
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	s := &session{ctx: ctx, cancel: cancel, home: home, binary: binary, lock: lock}
	s.dir, err = os.MkdirTemp(home, "workngn-brief-")
	if err == nil {
		s.dir, err = filepath.EvalSymlinks(s.dir)
	}
	if err == nil {
		err = s.start()
	}
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		s.close()
		return nil, err
	}
	return s, nil
}

func (s *session) close() {
	s.cancel()
	if s.rpc != nil {
		s.rpc.in.Close()
		s.rpc.cmd.Wait()
	}
	os.RemoveAll(s.dir)
	s.lock.Close()
}

func (s *session) command(args ...string) *exec.Cmd {
	cmd := exec.CommandContext(s.ctx, s.binary, args...)
	cmd.Dir = s.dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + s.dir, "CODEX_HOME=" + s.home, "TMPDIR=" + s.dir, "LANG=en_US.UTF-8"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second
	return cmd
}

// Readers consume CLI output before Wait. Even after killing the process
// group a descendant can hold a pipe open, so WaitDelay alone cannot
// interrupt a blocked RPC read, write or startup capture.
func startCLI(cmd *exec.Cmd, pipes ...io.Closer) error {
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		for _, p := range pipes {
			p.Close()
		}
		return err
	}
	return cmd.Start()
}

func (s *session) capture(args ...string) ([]byte, error) {
	cmd := s.command(args...)
	out, err := cmd.StdoutPipe()
	if err != nil || startCLI(cmd, out) != nil {
		return nil, errCLI
	}
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(out, limit+1))
	if err != nil || len(data) > limit {
		cmd.Cancel()
		cmd.Wait()
		return nil, errCLI
	}
	if cmd.Wait() != nil {
		return nil, errCLI
	}
	return data, nil
}

func fingerprint(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", errCLI
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", errCLI
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
