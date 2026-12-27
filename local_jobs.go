package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/workngn/workngn-next/internal/runner"
)

// The shutdown gate and slot admission share mu. No new offline job can
// register after the shutdown sweep, even if it is still resolving HEAD.
func (a *app) stopRuns(native bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.codex.stopping = true
	if native {
		a.codex.owner = [32]byte{}
	}
	if a.codex.active != nil {
		a.codex.active.cancel()
	}
	for _, job := range a.localJobs {
		if job != nil && job.cancel != nil {
			job.cancel()
		}
	}
}

func (a *app) runLocal(w http.ResponseWriter, r *http.Request, i int, t ticket) {
	if !a.worker.TryRLock() {
		problem(w, 409, "Another Git operation is in progress. Try again when it finishes.")
		return
	}
	defer a.worker.RUnlock()
	// Reloading the page must not cancel a recorded local run.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
	defer cancel()
	base, err := git(ctx, a.repo, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		problem(w, 409, "Cannot read the current Git commit. Check the checkout.")
		return
	}

	a.mu.Lock()
	slot := 0
	for slot < a.localJobLimit && a.localJobs[slot] != nil {
		slot++
	}
	if a.codex.stopping || a.tickets[i] != t || slot == a.localJobLimit {
		a.mu.Unlock()
		problem(w, 409, "The ticket or available slots changed. Nothing was queued. Refresh before starting a local job.")
		return
	}
	t.AgentID, t.LocalRunID, t.Base = fmt.Sprintf("local-%d", slot+1), rand.Text(), base
	t.Status, t.Log = "running", "Preparing a brief with the built-in offline demo."
	job := &activeRun{t.ID, t.LocalRunID, cancel}
	err = a.replaceLocked(i, t)
	if err == nil {
		a.localJobs[slot] = job
	}
	a.mu.Unlock()
	if err != nil {
		problem(w, 500, "Cannot record the local job. Check the data folder before restarting Workngn.")
		return
	}

	result, err := runner.RunPinned(ctx, a.repo, t.ID, t.Title, t.Description, base, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		if ctx.Err() != nil || a.codex.stopping {
			return false
		}
		job.cancel = nil
		return true
	})
	if err != nil {
		t.Status, t.Log = "failed", err.Error()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			t.Log = "The local run timed out. Check the Git branches before retrying."
		} else if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
			t.Log = "The built-in local job was stopped."
		}
	} else {
		t.Status, t.Log = "review", result.Log
		t.Commit, t.Patch = result.Commit, result.Patch
	}
	a.mu.Lock()
	a.localJobs[slot] = nil
	err = a.replaceLocked(i, t)
	a.mu.Unlock()
	if err != nil {
		problem(w, 500, "Cannot save the result. Check the data folder and local Git branches before restarting Workngn.")
		return
	}
	a.state(w, r)
}
