package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/workngn/workngn-next/internal/publish"
)

func TestDesktopDraftReservation(t *testing.T) {
	repo, data := repository(t), t.TempDir()
	a, err := openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	if post(a, "/api/tickets", createBody).Code != 200 || post(a, "/api/tickets/WNG-1/run", "{}").Code != 200 {
		t.Fatal("run failed")
	}
	sha := a.tickets[0].Commit
	if post(a, "/api/tickets/WNG-1/accept", `{"commit":"`+sha+`"}`).Code != 200 {
		t.Fatal("accept failed")
	}
	key := strings.Repeat("b", 64)
	a.handoffKey = sha256.Sum256([]byte(key))
	selection := draftSelection{workspaceID: a.workspaceID, ticketID: "WNG-1", commit: sha}
	fail := func(publish.Owner, os.FileInfo) (publish.Receipt, error) {
		t.Fatal("unexpected callback")
		return publish.Receipt{}, nil
	}
	denied := func(key string, s draftSelection) {
		t.Helper()
		if _, err := a.reserveDraft(key, s, fail); !errors.Is(err, errDraftContext) {
			t.Fatal("expected owner refusal", err)
		}
	}
	denied(key, selection)
	a.desktop = true
	denied(strings.Repeat("a", 64), selection)
	stale := selection
	stale.commit = a.tickets[0].Base
	denied(key, stale)
	stale = selection
	stale.workspaceID = "old"
	denied(key, stale)
	if w := post(a, "/api/tickets/WNG-1/draft", "{}"); w.Code != 404 && w.Code != 405 {
		t.Fatal("draft exposed over HTTP", w.Code)
	}
	_, err = a.reserveDraft(key, selection, func(o publish.Owner, state os.FileInfo) (publish.Receipt, error) {
		if o.Checkout != a.repo || o.Data != a.root.Name() || o.Commit != sha || !os.SameFile(state, a.last) {
			t.Fatal("wrong capture")
		}
		if _, err := a.reserveDraft(key, selection, fail); !errors.Is(err, errPublishing) {
			t.Fatal("second session started")
		}
		if w := post(a, "/api/tickets", createBody); w.Code != 409 || !strings.Contains(w.Body.String(), errPublishing.Error()) {
			t.Fatal("concurrent save", w.Code, w.Body)
		}
		if w := post(a, "/api/tickets/WNG-1/run", "{}"); w.Code != 409 {
			t.Fatal("concurrent operation")
		}
		if len(a.tickets) != 1 || !a.sameSnapshot("state.json", state) {
			t.Fatal("ticket changed")
		}
		return publish.Receipt{}, context.Canceled
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if !a.worker.TryLock() {
		t.Fatal("worker held")
	}
	a.worker.Unlock()
	if post(a, "/api/tickets", createBody).Code != 200 {
		t.Fatal("save blocked after cancellation")
	}
}

func TestDesktopDraftOrphanBlocksOpen(t *testing.T) {
	repo, data := repository(t), t.TempDir()
	a, err := openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(data, ".publisher-lock"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	a.close()
	if other, err := openApp(repo, data); !errors.Is(err, publish.ErrPublisherBusy) {
		if other != nil {
			other.close()
		}
		t.Fatal("overlapping publisher", err)
	}
	f.Close()
	other, err := openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	other.close()
}
