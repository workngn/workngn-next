package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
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
	a.runBriefs(w, r, i, t, nil)
}

type briefRun struct {
	ctx         context.Context
	cancel      context.CancelFunc
	ticket      ticket
	slot, index int
	job         *activeRun
}

func (a *app) runBriefs(w http.ResponseWriter, r *http.Request, i int, t ticket, goal *goalDispatch) {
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

	runs, err := a.admitBriefs(ctx, base, i, t, r.PathValue("id"), goal)
	if err != nil {
		problem(w, 500, "Cannot record the local job. Check the data folder before restarting Workngn.")
		return
	}
	if len(runs) == 0 {
		problem(w, 409, "The ticket or available slots changed. Nothing was queued. Refresh before starting a local job.")
		return
	}
	var wg sync.WaitGroup
	errs := make([]error, len(runs))
	for j, run := range runs {
		wg.Go(func() { errs[j] = a.finishBrief(run) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			problem(w, 500, "Cannot save the result. Check the data folder and local Git branches before restarting Workngn.")
			return
		}
	}
	if goal != nil {
		a.workspaceState(w, r)
	} else {
		a.state(w, r)
	}
}

func (a *app) admitBriefs(ctx context.Context, base string, i int, t ticket, parent string, goal *goalDispatch) ([]briefRun, error) {
	if goal != nil {
		a.workspace.mu.Lock()
		defer a.workspace.mu.Unlock()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.codex.stopping || ctx.Err() != nil {
		return nil, nil
	}
	var next []ticket
	var selected []int
	if goal != nil {
		next, selected = a.goalSelection(parent, *goal)
	} else if a.tickets[i] == t {
		next, selected = slices.Clone(a.tickets), []int{i}
	}
	if len(selected) == 0 {
		return nil, nil
	}
	slots := []int{}
	for i, job := range a.localJobs[:a.localJobLimit] {
		if job == nil {
			slots = append(slots, i)
		}
	}
	if len(slots) < len(selected) {
		return nil, nil
	}
	for n, i := range selected {
		t := &next[i]
		t.AgentID, t.LocalRunID, t.Base = fmt.Sprintf("local-%d", slots[n]+1), rand.Text(), base
		t.Status, t.Log = "running", "Preparing a brief with the built-in offline demo."
	}
	if err := a.save(next); err != nil {
		return nil, err
	}
	runs := make([]briefRun, len(selected))
	for n, i := range selected {
		child, stop := context.WithCancel(ctx)
		job := &activeRun{next[i].ID, next[i].LocalRunID, stop}
		a.localJobs[slots[n]] = job
		runs[n] = briefRun{child, stop, next[i], slots[n], i, job}
	}
	return runs, nil
}

func (a *app) finishBrief(run briefRun) error {
	defer run.cancel()
	t, ctx, job := run.ticket, run.ctx, run.job
	result, err := runner.RunPinned(ctx, a.repo, t.ID, t.Title, t.Description, t.Base, func() bool {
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
	defer a.mu.Unlock()
	a.localJobs[run.slot] = nil
	return a.replaceLocked(run.index, t)
}
