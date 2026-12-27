package publish

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

const guardName = ".publisher-lock"

var ErrPublisherBusy = errors.New("another draft publisher is still active or its private lock is unavailable")

// The app and standalone publisher call this only after acquiring their usual
// exclusive directory lock. The extra locks protect against a surviving child
// if the app crashes. Neither is the directory descriptor owned by the app.
func CheckPublisher(root *os.Root) error {
	for _, name := range []string{guardName, "state.json"} {
		info, err := root.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || !private(info) || info.Sys().(*syscall.Stat_t).Nlink != 1 {
			return ErrPublisherBusy
		}
		f, err := root.Open(name)
		if err != nil {
			return ErrPublisherBusy
		}
		defer f.Close()
		opened, err := f.Stat()
		if err != nil || !os.SameFile(info, opened) || exclusive(f) != nil {
			return ErrPublisherBusy
		}
	}
	return nil
}

func exclusive(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}

type capture struct {
	*snapshot
	guard *os.File
	stamp [32]byte
}

func (c *capture) close() {
	if c.guard != nil {
		c.guard.Close()
	}
	c.snapshot.close()
}

func (o Owner) capture(ctx context.Context, child bool) (*capture, error) {
	view, err := o.snapshot()
	if err != nil {
		return nil, err
	}
	c := &capture{snapshot: view}
	ok := false
	defer func() {
		if !ok {
			c.close()
		}
	}()
	// The directory is held by a distinct file description throughout.
	if !errors.Is(exclusive(view.dir), syscall.EWOULDBLOCK) {
		return nil, errStore
	}
	if err := view.verify(ctx, true); err != nil {
		return nil, err
	}
	if view.accepted.codexFiles != nil {
		return nil, errCoordinated
	}
	if err := view.Publisher.validate(view.accepted); err != nil {
		return nil, err
	}
	if !child {
		f, err := view.root.OpenFile(guardName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			f.Close()
		} else if !errors.Is(err, os.ErrExist) {
			return nil, ErrPublisherBusy
		}
	}
	_, _, c.guard, err = readPinned(view.root, guardName, 0)
	if err != nil || child && (exclusive(c.guard) != nil || exclusive(view.stateFile) != nil) {
		return nil, ErrPublisherBusy
	}
	c.stamp, err = c.identity()
	if err != nil {
		return nil, err
	}
	ok = true
	return c, nil
}

// Pin all identities across processes, including the profile directory and
// tools. Never open files inside the GitHub configuration directory.
func (c *capture) identity() ([32]byte, error) {
	var zero [32]byte
	guard, err := c.guard.Stat()
	if err != nil || !same(filepath.Join(c.Data, guardName), guard) || !private(guard) || guard.Sys().(*syscall.Stat_t).Nlink != 1 {
		return zero, ErrPublisherBusy
	}
	dir, err := c.dir.Stat()
	if err != nil || !same(c.Data, dir) || !private(dir) || !same(c.Checkout, c.repo) || !same(c.Checkout+"/.git", c.git) {
		return zero, errStore
	}
	raw, info, err := readPrivate(c.root, "state.json", 64<<20)
	if err != nil || !os.SameFile(c.state, info) || sha256.Sum256(raw) != c.digest {
		return zero, errStore
	}
	h := sha256.New()
	h.Write(c.digest[:])
	for _, file := range []os.FileInfo{guard, dir, c.repo, c.git, c.state} {
		st := file.Sys().(*syscall.Stat_t)
		fmt.Fprintf(h, " %d:%d", st.Dev, st.Ino)
	}
	for _, path := range []string{c.Git, c.GH, c.GHConfigDir} {
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return zero, errConfig
		}
		st := info.Sys().(*syscall.Stat_t)
		fmt.Fprintf(h, " %d:%d:%d:%d", st.Dev, st.Ino, st.Uid, info.Mode())
		if !info.IsDir() {
			fmt.Fprintf(h, ":%d:%d", info.Size(), info.ModTime().UnixNano())
		}
	}
	if _, err := ReadReceipt(c.root, c.TicketID, c.Commit); !errors.Is(err, os.ErrNotExist) {
		return zero, errReceipt
	}
	return [32]byte(h.Sum(nil)), nil
}

func (c *capture) recheck(ctx context.Context) error {
	if err := c.verify(ctx, true); err != nil {
		return err
	}
	if stamp, err := c.identity(); err != nil || stamp != c.stamp {
		return errStore
	}
	return ctx.Err()
}
