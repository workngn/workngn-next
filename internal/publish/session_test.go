package publish

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Only this fixture exposes the private child entry point. Its commands are
// isolated shell fixtures for a file-only Git remote and simulated GitHub API.
func TestDesktopPublisherChild(t *testing.T) {
	if os.Args[len(os.Args)-1] != "session-child" {
		t.Skip("requires private socket")
	}
	if os.Getenv("GIT_DIR") != "" || os.Getenv("GH_TOKEN") != "" {
		t.Fatal("inherited environment")
	}
	f := os.NewFile(3, "test")
	socket, err := net.FileConn(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err = serveSession(t.Context(), socket, func(o Owner) bool {
		return filepath.Base(o.Git) == "trusted git" && filepath.Base(o.GH) == "trusted gh"
	}); err != nil {
		t.Fatal(err)
	}
}

func childCommand(t *testing.T) *exec.Cmd {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exec.Command(exe, "-test.run=^TestDesktopPublisherChild$", "--", "session-child")
}

func hold(t *testing.T, o Owner) (*os.File, os.FileInfo) {
	t.Helper()
	dir, err := os.Open(o.Data)
	if err != nil || exclusive(dir) != nil {
		t.Fatal("could not hold data")
	}
	t.Cleanup(func() { dir.Close() })
	state, err := os.Stat(filepath.Join(o.Data, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return dir, state
}

func TestDesktopSession(t *testing.T) {
	f, o := ownerFixture(t)
	dir, state := hold(t, o)
	path := filepath.Join(o.Data, "state.json")
	before, _ := os.ReadFile(path)
	session := func(confirm func(context.Context, Preview) bool) (Receipt, error) {
		return o.session(t.Context(), dir, state, confirm, childCommand(t))
	}
	if _, err := session(func(context.Context, Preview) bool { return false }); !errors.Is(err, errApproval) {
		t.Fatal("refusal", err)
	}
	if got := git(t, f.remote, "branch", "--list", "workngn/*"); got != "" {
		t.Fatal("unexpected push")
	}
	f.draft(t, Preview{Repository: o.Repository, Head: "workngn/" + o.TicketID + "-" + o.Commit, Commit: o.Commit, Base: o.Base, BaseSHA: f.a.Base})
	// Simulate a remote write followed by a lost response, before receipt import.
	raw, _ := os.ReadFile(o.GH)
	write(t, o.GH, strings.Replace(string(raw), "  cat draft;;", "  exit 1;;", 1))
	yes := func(_ context.Context, p Preview) bool {
		return p.Commit == o.Commit && p.Patch == f.a.Patch && p.Metadata != "" && p.Content != "" && p.Scope == "" && p.Visibility == "private"
	}
	if _, err := session(yes); !errors.Is(err, errDelivery) {
		t.Fatal("expected interrupted delivery", err)
	}
	if _, err := os.Stat(filepath.Join(o.Data, receiptFile(o.Commit))); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("premature receipt")
	}
	r, err := session(func(ctx context.Context, p Preview) bool {
		return p.ExistingURL == "https://github.com/org/project/pull/42" && yes(ctx, p)
	})
	if err != nil {
		t.Fatal("retry", err)
	}
	if got, _ := os.ReadFile(filepath.Join(f.config, "count")); string(got) != "post\n" {
		t.Fatal("duplicate post")
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("session changed state")
	}
	if _, err := o.Status(t.Context()); err == nil {
		t.Fatal("child released app lock")
	}
	if _, err := session(yes); !errors.Is(err, errReceipt) {
		t.Fatal("unexpected second approval", err)
	}
	dir.Close()
	if saved, err := o.Status(t.Context()); err != nil || saved != r {
		t.Fatal("missing durable receipt", err)
	}
}

func TestDesktopStale(t *testing.T) {
	for _, name := range []string{"guard", "state.json", "approval", "crash", "cancel"} {
		t.Run(name, func(t *testing.T) {
			f, o := ownerFixture(t)
			dir, state := hold(t, o)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			cmd := childCommand(t)
			entered := make(chan error, 1)
			_, err := o.session(ctx, dir, state, func(ctx context.Context, p Preview) bool {
				switch name {
				case "guard", "state.json":
					file := name
					if name == "guard" {
						file = guardName
					}
					path := filepath.Join(o.Data, file)
					b, err := os.ReadFile(path)
					if err == nil {
						err = os.Rename(path, path+".old")
					}
					if err == nil {
						err = os.WriteFile(path, b, 0600)
					}
					entered <- err
				case "approval":
					entered <- os.WriteFile(filepath.Join(f.config, "metadata"), []byte(`{"full_name":"org/project","visibility":"public","private":false,"permissions":{"push":true}}`), 0600)
				case "crash":
					entered <- cmd.Process.Kill()
				case "cancel":
					cancel()
					entered <- nil
					<-ctx.Done()
				}
				return true
			}, cmd)
			if err == nil {
				t.Fatal("unexpected success")
			}
			select {
			case e := <-entered:
				if e != nil {
					t.Fatal(e)
				}
			case <-time.After(time.Second):
				t.Fatal("no callback", err)
			}
			if got := git(t, f.remote, "branch", "--list", "workngn/*"); got != "" {
				t.Fatal("unexpected push")
			}
			if _, err := o.Status(t.Context()); err == nil {
				t.Fatal("app lock lost")
			}
			if cmd.ProcessState == nil {
				t.Fatal("child not reaped")
			}
		})
	}
}

func TestDesktopOrphan(t *testing.T) {
	for _, target := range []string{guardName, "state.json"} {
		t.Run(target, func(t *testing.T) {
			_, o := ownerFixture(t)
			dir, _ := hold(t, o)
			parent, err := o.capture(t.Context(), false)
			if err != nil {
				t.Fatal(err)
			}
			child, err := o.capture(t.Context(), true)
			if err != nil {
				t.Fatal(err)
			}
			parent.close()
			dir.Close()
			path := filepath.Join(o.Data, target)
			data, err := os.ReadFile(path)
			if err != nil || os.Rename(path, path+".old") != nil {
				t.Fatal("replace")
			}
			write(t, path, string(data))
			if _, err = o.Status(t.Context()); !errors.Is(err, ErrPublisherBusy) {
				t.Fatal("entered orphaned workspace", err)
			}
			if child.recheck(t.Context()) == nil {
				t.Fatal("replacement ignored")
			}
			child.close()
			if _, err = o.Status(t.Context()); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("orphan did not release locks", err)
			}
		})
	}
}

// Even with approval for exactly the same bytes and destination, only the
// live child's challenge can authorize that attempt.
func TestDesktopReplay(t *testing.T) {
	f, o := ownerFixture(t)
	dir, _ := hold(t, o)
	parent, err := o.capture(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.close()
	var prior decision
	for i := 0; i < 2; i++ {
		app, child := net.Pipe()
		done := make(chan error, 1)
		go func() { done <- serveSession(t.Context(), child, func(start Owner) bool { return start == o }) }()
		if err := send(app, sessionStart{o, parent.stamp}); err != nil {
			t.Fatal(err)
		}
		var offer offer
		if receive(app, 16<<20, &offer) != nil {
			t.Fatal("missing offer")
		}
		if i == 0 {
			prior = decision{true, offer.digest()}
			app.Close()
		} else {
			if offer.digest() == prior.Digest {
				t.Fatal("challenge reused")
			}
			if send(app, prior) != nil {
				t.Fatal("unable to replay")
			}
		}
		if err := <-done; !errors.Is(err, errApproval) {
			t.Fatal("expected refusal", err)
		}
		app.Close()
	}
	if got := git(t, f.remote, "branch", "--list", "workngn/*"); got != "" {
		t.Fatal("unexpected push")
	}
	if err := exclusive(dir); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopDestinationGuard(t *testing.T) {
	for _, path := range []string{"/tmp/gh", "/opt/homebrew/bin/gh", "/usr/local/Cellar/gh/2.0.1/bin/gh.sh", "/opt/homebrew/Cellar/gh/2.0.1/../bin/gh"} {
		if macGH.MatchString(path) {
			t.Fatal("unsafe path accepted")
		}
	}
	for _, path := range []string{"/opt/homebrew/Cellar/gh/2.70.0/bin/gh", "/usr/local/Cellar/gh/2.79.1_1/bin/gh"} {
		if !macGH.MatchString(path) {
			t.Fatal("expected resolved path")
		}
	}
	if printable(Preview{Files: []PublishedFile{{Content: "unsafe\u202E"}}}) {
		t.Fatal("unsafe disclosure")
	}
}
