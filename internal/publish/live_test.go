package publish

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func holdWorkspace(t *testing.T, o Owner) {
	t.Helper()
	dir, err := os.Open(o.Data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { dir.Close() })
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
}

func TestWhileOpenPreview(t *testing.T) {
	f, o, _ := multiFixture(t)
	holdWorkspace(t, o)
	path := filepath.Join(o.Data, "state.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := o.PreviewWhileOpen(t.Context())
	if err != nil || p.Commit != o.Commit || p.Scope != "" || len(p.Files) != 2 || p.ExistingURL != "" {
		t.Fatal("missing read-only multi-file preview", err)
	}
	if _, err = o.Preview(t.Context()); err == nil {
		t.Fatal("ordinary preview ignored lock")
	}
	if _, err = o.Draft(t.Context(), func(context.Context, Preview) bool { t.Fatal("unexpected approval request"); return false }); err == nil {
		t.Fatal("draft ignored lock")
	}
	if _, err = o.Refresh(t.Context()); err == nil {
		t.Fatal("refresh ignored lock")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) || git(t, f.remote, "branch", "--list", "workngn/*") != "" {
		t.Fatal("preview changed workspace or remote")
	}
	for _, path := range []string{filepath.Join(o.Data, receiptFile(o.Commit)), filepath.Join(f.config, "count")} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("preview side effect")
		}
	}
}

func TestWhileOpenStale(t *testing.T) {
	f, o := ownerFixture(t)
	holdWorkspace(t, o)
	script, err := os.ReadFile(f.GH)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an app save, an in-place rewrite of another ticket, and a
	// visibility change while a GitHub lookup is in flight.
	state := filepath.Join(o.Data, "state.json")
	write(t, filepath.Join(f.config, "target"), state)
	for name, action := range map[string]string{
		"replace":    `cp -p "$target" "$target.new"; mv "$target.new" "$target"`,
		"rewrite":    `sed 's/backlog/pending/' "$target" > scratch; cat scratch > "$target"`,
		"visibility": `printf '%s' '{"full_name":"org/project","visibility":"public","private":false,"permissions":{"push":true}}' > metadata`,
	} {
		t.Run(name, func(t *testing.T) {
			raw, _ := os.ReadFile(state)
			metadata, _ := os.ReadFile(filepath.Join(f.config, "metadata"))
			defer write(t, state, string(raw))
			defer write(t, filepath.Join(f.config, "metadata"), string(metadata))
			write(t, f.GH, strings.Replace(string(script), "cat pulls;;", `target=$(cat target); `+action+`; cat pulls;;`, 1))
			p, err := o.PreviewWhileOpen(t.Context())
			if err == nil || p.Metadata != "" || p.Patch != "" || p.Scope != "" {
				t.Fatal("preview leaked after change")
			}
		})
	}
}

// Two GitHub lookups can span two byte-identical atomic app saves. An
// unpinned inode can be reused on the second save. Exercise the pin itself
// so this test also covers filesystems that rarely recycle inode numbers.
func TestSnapshotPinsFirstState(t *testing.T) {
	_, o := ownerFixture(t)
	view, err := o.snapshot()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		pin := view.stateFile
		view.close()
		if pin != nil {
			if _, err := pin.Stat(); err == nil {
				t.Error("snapshot retained descriptor after close")
			}
		}
	}()
	if err := view.verify(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	pin := view.stateFile
	if pin == nil {
		t.Fatal("verified state file was released")
	}
	path := filepath.Join(o.Data, "state.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		write(t, path+".next", string(raw))
		if err = os.Chtimes(path+".next", view.state.ModTime(), view.state.ModTime()); err != nil {
			t.Fatal(err)
		}
		if err = os.Rename(path+".next", path); err != nil {
			t.Fatal(err)
		}
	}
	info, err := pin.Stat()
	if err != nil || !os.SameFile(info, view.state) || info.Sys().(*syscall.Stat_t).Nlink != 0 {
		t.Fatal("original unlinked state file was not held")
	}
	if err = view.verify(t.Context(), true); err == nil {
		t.Fatal("replacement accepted")
	}
}
