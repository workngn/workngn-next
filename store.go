package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/workngn/workngn-next/internal/runner"
)

type project struct {
	Name   string `json:"name"`
	Branch string `json:"branch"`
	Head   string `json:"head"`
}

func git(ctx context.Context, repo string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-replace-objects", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Dir = repo
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_TERMINAL_PROMPT=0"}
	out, err := cmd.Output()
	return strings.TrimSuffix(string(out), "\n"), err
}

func describe(ctx context.Context, repo string) (project, error) {
	info, err := os.Lstat(filepath.Join(repo, ".git"))
	if err != nil || !info.IsDir() {
		return project{}, errors.New("-repo must be a regular Git checkout with its own .git directory")
	}
	root, err := git(ctx, repo, "rev-parse", "--show-toplevel")
	if err != nil || root != repo {
		return project{}, errors.New("-repo must point to the top of the Git checkout")
	}
	head, err := git(ctx, repo, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return project{}, errors.New("the project must have a commit before Workngn can use it")
	}
	branch, err := git(ctx, repo, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return project{}, errors.New("cannot read the current branch")
	}
	return project{Name: filepath.Base(repo), Branch: branch, Head: head}, nil
}

type ticket struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Status      string `json:"status"`
	Provider    string `json:"provider"`
	Log         string `json:"log"`
	Patch       string `json:"patch"`
	Base        string `json:"base"`
	Commit      string `json:"commit"`
}

type history struct {
	Version int      `json:"version"`
	Repo    string   `json:"repo"`
	Tickets []ticket `json:"tickets"`
}

type app struct {
	repo    string
	dir     *os.File
	worker  sync.Mutex
	mu      sync.RWMutex
	tickets []ticket
}

func openApp(repo, data string) (*app, error) {
	if !filepath.IsAbs(repo) {
		return nil, errors.New("provide -repo with the absolute path of a Git checkout")
	}
	repo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		return nil, err
	}
	if _, err := describe(context.Background(), repo); err != nil {
		return nil, err
	}
	if data == "" {
		config, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		data = filepath.Join(config, "workngn-next", fmt.Sprintf("%x", sha256.Sum256([]byte(repo))))
	}
	data, err = filepath.Abs(data)
	if err != nil {
		return nil, err
	}
	if err := outsideCheckout(repo, data); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(data, 0700); err != nil {
		return nil, err
	}
	dir, err := os.Open(data)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		dir.Close()
		return nil, errors.New("cannot lock the data folder. Check whether Workngn is already running")
	}
	a := &app{repo: repo, dir: dir, tickets: []ticket{}}
	if err := a.load(); err != nil {
		a.close()
		return nil, err
	}
	return a, nil
}

// Check before creating any directories, including below a link into the checkout.
func outsideCheckout(repo, data string) error {
	root, err := os.Stat(repo)
	if err != nil {
		return err
	}
	for {
		parent, err := filepath.EvalSymlinks(data)
		if errors.Is(err, os.ErrNotExist) && data != filepath.Dir(data) {
			data = filepath.Dir(data)
			continue
		}
		if err != nil {
			return err
		}
		for {
			info, err := os.Stat(parent)
			if err != nil {
				return err
			}
			if os.SameFile(root, info) {
				return errors.New("-data must be outside the project checkout")
			}
			if parent == filepath.Dir(parent) {
				return nil
			}
			parent = filepath.Dir(parent)
		}
	}
}

func (a *app) close() { a.dir.Close() }

func (a *app) load() error {
	name := filepath.Join(a.dir.Name(), "state.json")
	info, err := os.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return a.save(a.tickets)
	}
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("the ticket history must be a regular file")
	}
	content, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	var h history
	if err := json.Unmarshal(content, &h); err != nil || h.Version != 1 || h.Tickets == nil {
		return errors.New("cannot read this ticket history. The original file is unchanged")
	}
	if h.Repo != a.repo {
		return errors.New("this data folder belongs to a different project")
	}
	changed := false
	for i := range h.Tickets {
		t := &h.Tickets[i]
		if t.ID != ticketID(i) || t.Provider != "demo" {
			return errors.New("invalid ticket in project history")
		}
		switch t.Status {
		case "review", "accepted":
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := runner.VerifyHistory(ctx, a.repo, t.ID, t.Base, t.Commit, t.Patch)
			cancel()
			if err != nil {
				return fmt.Errorf("cannot verify the saved diff for %s. Check its Git commit and data folder. The history is unchanged", t.ID)
			}
		case "backlog", "failed":
		case "running":
			t.Status = "failed"
			t.Log = "Workngn stopped during the run. Check the local Git branches before retrying."
			changed = true
		default:
			return errors.New("unknown ticket status in project history")
		}
	}
	if changed {
		return a.save(h.Tickets)
	}
	a.tickets = h.Tickets
	return nil
}

func ticketID(index int) string { return fmt.Sprintf("WNG-%d", index+1) }

// Publish each complete snapshot only after its replacement is durable on disk.
// Callers hold mu while changing an open project.
func (a *app) save(next []ticket) error {
	file, err := os.CreateTemp(a.dir.Name(), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(history{Version: 1, Repo: a.repo, Tickets: next})
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(a.dir.Name(), "state.json")); err != nil {
		return err
	}
	a.tickets = next
	return a.dir.Sync()
}

func (a *app) snapshot(p project) any {
	a.mu.RLock()
	tickets := slices.Clone(a.tickets)
	a.mu.RUnlock()
	return struct {
		Project   project           `json:"project"`
		Providers []runner.Provider `json:"providers"`
		Tickets   []ticket          `json:"tickets"`
	}{p, runner.Detect(), tickets}
}
