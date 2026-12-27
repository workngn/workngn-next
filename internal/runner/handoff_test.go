package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func handoffFixture(t *testing.T) Handoff {
	t.Helper()
	return Handoff{Repo: editFixture(t), Dir: filepath.Join(t.TempDir(), "review"), TicketID: "WNG-42", Path: "web/app.css"}
}

const manualTask = "Make the layout fit narrow screens.\nDo not change the text.\n"

func TestManualRoundTrip(t *testing.T) {
	h := handoffFixture(t)
	local := filepath.Join(h.Repo, h.Path)
	put(t, local, "staged")
	git(t, h.Repo, "add", h.Path)
	put(t, local, "still editing")
	before := git(t, h.Repo, "write-tree")
	head := git(t, h.Repo, "rev-parse", "HEAD")
	if err := h.Prepare(t.Context(), manualTask); err != nil {
		t.Fatal(err)
	}
	check := func(path, want string) {
		t.Helper()
		if b, err := os.ReadFile(path); err != nil || string(b) != want {
			t.Fatal("unexpected contents", path, err)
		}
	}
	work := filepath.Join(h.Dir, "files")
	copy := filepath.Join(work, h.Path)
	check(copy, oldStyle)
	check(filepath.Join(work, "TASK.txt"), manualTask)
	if entries, err := os.ReadDir(work); err != nil || len(entries) != 2 {
		t.Fatal("extra files")
	}
	if _, err := h.Review(t.Context()); err == nil {
		t.Fatal("unchanged file")
	}
	if err := os.WriteFile(copy, []byte(narrowStyle), 0600); err != nil {
		t.Fatal(err)
	}
	if err := h.Prepare(t.Context(), manualTask); err == nil {
		t.Fatal("overwrote work")
	}
	review, err := h.Review(t.Context())
	if err != nil || !strings.Contains(review.Patch, "+"+narrowStyle) || review.Base != head {
		t.Fatal(err)
	}
	again, err := h.Review(t.Context())
	if err != nil || again.Commit != review.Commit {
		t.Fatal("failed to resume", err)
	}
	message := git(t, h.Repo, "log", "-1", "--format=%B", review.Commit)
	if !strings.Contains(message, "Source: Manual") || strings.Contains(message, "Codex") {
		t.Fatal("incorrect attribution")
	}
	if _, err := EditPatch(t.Context(), h.Repo, h.TicketID, h.Path, head, review.Commit, true); err == nil {
		t.Fatal("manual work passed Codex verification")
	}
	if err := h.Accept(t.Context(), head); err == nil {
		t.Fatal("accepted unrelated commit")
	}
	if err := h.Accept(t.Context(), review.Commit); err != nil {
		t.Fatal(err)
	}
	check(copy, narrowStyle)
	check(local, "still editing")
	if git(t, h.Repo, "write-tree") != before || git(t, h.Repo, "rev-parse", "HEAD") != head {
		t.Fatal("changed working tree")
	}
}

func TestManualRejectUnsafeWorkspace(t *testing.T) {
	h := handoffFixture(t)
	ctx := t.Context()
	nested := h
	nested.Dir = filepath.Join(h.Repo, "new")
	if err := nested.Prepare(ctx, manualTask); err == nil {
		t.Fatal("handoff in checkout")
	}
	if err := h.Prepare(ctx, manualTask); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(h.Dir, "files")
	task := filepath.Join(work, "TASK.txt")
	copy := filepath.Join(work, h.Path)
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	reject := func() {
		t.Helper()
		if _, err := h.Review(ctx); err == nil {
			t.Fatal("unsafe proposal")
		}
	}
	write(copy, narrowStyle)
	write(task, "other task")
	reject()
	write(task, manualTask)
	for _, name := range []string{".hidden", "web/other.css", ".git"} {
		extra := filepath.Join(work, name)
		write(extra, "user work")
		reject()
		if err := os.Remove(extra); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range []string{"var secret = 'test'", strings.Repeat("a", MaxSourceBytes+1), "\x00", "\u202e"} {
		write(copy, v)
		reject()
	}
	if err := os.Remove(copy); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "target")
	write(target, narrowStyle)
	for _, link := range []func(string, string) error{os.Symlink, os.Link} {
		if err := link(target, copy); err != nil {
			t.Fatal(err)
		}
		reject()
		if err := os.Remove(copy); err != nil {
			t.Fatal(err)
		}
	}
	if git(t, h.Repo, "branch", "--list", "workngn/*") != "" {
		t.Fatal("invalid result was imported")
	}
}

func TestManualRecheck(t *testing.T) {
	h := handoffFixture(t)
	ctx := t.Context()
	if err := h.Prepare(ctx, manualTask); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(h.Dir, "files", h.Path)
	if err := os.WriteFile(file, []byte(narrowStyle), 0600); err != nil {
		t.Fatal(err)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := h.Review(stopped); err == nil {
		t.Fatal("ignored interruption")
	}
	r, err := h.Review(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("changed again"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := h.Accept(ctx, r.Commit); err == nil {
		t.Fatal("accepted changed result")
	}
	if err := os.WriteFile(file, []byte(narrowStyle), 0600); err != nil {
		t.Fatal(err)
	}
	branch := git(t, h.Repo, "branch", "--list", "workngn/*")
	git(t, h.Repo, "branch", "-f", branch, r.Base)
	if err := h.Accept(ctx, r.Commit); err == nil {
		t.Fatal("accepted moved branch")
	}
	git(t, h.Repo, "branch", "-f", branch, r.Commit)
	git(t, h.Repo, "commit", "--allow-empty", "-qm", "new base")
	if err := h.Accept(ctx, r.Commit); err == nil {
		t.Fatal("accepted stale base")
	}
	if _, err := os.Stat(filepath.Join(h.Dir, "accepted")); !os.IsNotExist(err) {
		t.Fatal("persisted invalid receipt")
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != narrowStyle {
		t.Fatal("lost proposed file")
	}
}
