package publish

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func trackingFixture(t *testing.T) (fixture, Owner, string) {
	t.Helper()
	f, o := ownerFixture(t)
	holdWorkspace(t, o)
	addStatusAPI(t, f)
	p := Preview{Repository: o.Repository, Head: "workngn/" + o.TicketID + "-" + o.Commit, Commit: o.Commit, Base: o.Base, BaseSHA: f.a.Base}
	f.draft(t, p)
	r := Receipt{Version: 1, TicketID: o.TicketID, Commit: o.Commit, Repository: o.Repository, Base: o.Base, Head: p.Head, URL: "https://github.com/org/project/pull/42", State: "draft", UpdatedAt: time.Now().UTC()}
	raw, _ := json.Marshal(r)
	write(t, filepath.Join(o.Data, receiptFile(o.Commit)), string(raw))
	draft, err := os.ReadFile(filepath.Join(f.config, "draft"))
	if err != nil {
		t.Fatal(err)
	}
	live := strings.Replace(string(draft), `"draft":true`, `"draft":false,"merged":false`, 1)
	write(t, filepath.Join(f.config, "current"), live)
	write(t, filepath.Join(f.config, "first"), `{"total_count":1,"check_runs":[{"id":7,"head_sha":"`+o.Commit+`","status":"completed","conclusion":"success"}]}`)
	write(t, filepath.Join(f.config, "statuses"), `{"total_count":2,"sha":"`+o.Commit+`","statuses":[{"id":2,"state":"pending"},{"id":3,"state":"failure"}]}`)
	return f, o, live
}

func TestReadOnlyTracking(t *testing.T) {
	f, o, live := trackingFixture(t)
	saved, err := o.StatusWhileOpen(t.Context())
	if err != nil || saved.Receipt.State != "draft" || !sha256Hex(saved.Snapshot) {
		t.Fatal("saved receipt", err)
	}
	offline := o
	offline.Commit, offline.Repository, offline.Base, offline.Git, offline.GH, offline.GHConfigDir = "", "", "", "", "", ""
	if resolved, err := offline.StatusWhileOpen(t.Context()); err != nil || resolved != saved {
		t.Fatal("ticket-only lookup", err)
	}
	if _, err := offline.RefreshWhileOpen(t.Context(), saved.Snapshot); err == nil {
		t.Fatal("missing SHA")
	}
	r, err := o.RefreshWhileOpen(t.Context(), saved.Snapshot)
	if err != nil || r.State != "open" || r.Checks != (Checks{Known: true, Passed: 1, Pending: 1, Failed: 1}) {
		t.Fatal("open", err)
	}
	for want, raw := range map[string]string{
		"draft":  strings.Replace(live, `"draft":false`, `"draft":true`, 1),
		"closed": strings.Replace(live, `"state":"open"`, `"state":"closed"`, 1),
	} {
		write(t, filepath.Join(f.config, "current"), raw)
		if got, err := o.RefreshWhileOpen(t.Context(), saved.Snapshot); err != nil || got.State != want || got.MergeCommit != "" {
			t.Fatal(want, err)
		}
	}
	merged := strings.Replace(live, `"merged":false`, `"merged":true,"merge_commit_sha":"`+o.Commit+`"`, 1)
	write(t, filepath.Join(f.config, "current"), strings.Replace(merged, `"state":"open"`, `"state":"closed"`, 1))
	r, err = o.RefreshWhileOpen(t.Context(), saved.Snapshot)
	if err != nil || r.State != "merged" || r.MergeCommit != o.Commit {
		t.Fatal("merged", err)
	}
	write(t, filepath.Join(f.config, "first"), `{"total_count":1,"check_runs":[]}`)
	if r, err = o.RefreshWhileOpen(t.Context(), saved.Snapshot); err != nil || r.Checks != (Checks{}) {
		t.Fatal("partial checks", err)
	}
	write(t, filepath.Join(f.config, "first"), `{"total_count":1,"check_runs":[{"id":7,"head_sha":"`+o.Commit+`","status":"in_progress","conclusion":"success"}]}`)
	if r, err = o.RefreshWhileOpen(t.Context(), saved.Snapshot); err != nil || r.Checks != (Checks{}) {
		t.Fatal("invalid check", err)
	}
	if after, err := o.StatusWhileOpen(t.Context()); err != nil || after != saved {
		t.Fatal("mutated workspace", err)
	}
	if _, err := os.Stat(filepath.Join(f.config, "count")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected post")
	}
}

func TestTrackingRefusesChanges(t *testing.T) {
	f, o, live := trackingFixture(t)
	script, _ := os.ReadFile(f.GH)
	pull := filepath.Join(f.config, "current")
	receipt := filepath.Join(o.Data, receiptFile(o.Commit))
	for name, action := range map[string]string{
		"replace receipt": `cp -p "$target" "$target.new"; mv "$target.new" "$target"`,
		"rewrite receipt": `echo " " >> "$target"`,
		"replace state":   `cp -p "$target" "$target.new"; mv "$target.new" "$target"`,
		"transition":      `sed 's/"draft":false/"draft":true/' current > temp; mv temp current`,
		"changed head":    `sed 's/` + o.Commit + `/` + f.a.Base + `/g' current > temp; mv temp current`,
	} {
		t.Run(name, func(t *testing.T) {
			target := receipt
			if name == "replace state" {
				target = filepath.Join(o.Data, "state.json")
			}
			write(t, pull, live)
			write(t, filepath.Join(f.config, "target"), target)
			write(t, f.GH, strings.Replace(string(script), "cat first;;", "target=$(cat target); "+action+"; cat first;;", 1))
			saved, err := o.StatusWhileOpen(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if got, err := o.RefreshWhileOpen(t.Context(), saved.Snapshot); err == nil || got != (Receipt{}) {
				t.Fatal("returned stale receipt")
			}
		})
	}
	write(t, f.GH, strings.Replace(string(script), "cat current;;", "touch contacted; cat current;;", 1))
	saved, err := o.StatusWhileOpen(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	prior, _ := os.ReadFile(receipt)
	write(t, receipt+".other", string(prior))
	if err := os.Rename(receipt+".other", receipt); err != nil {
		t.Fatal(err)
	}
	if r, err := o.RefreshWhileOpen(t.Context(), saved.Snapshot); err == nil || r != (Receipt{}) {
		t.Fatal("stale confirmation")
	}
	o.Repository = "example/other"
	saved, err = o.StatusWhileOpen(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if r, err := o.RefreshWhileOpen(t.Context(), saved.Snapshot); err == nil || r != (Receipt{}) {
		t.Fatal("wrong repository")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := o.StatusWhileOpen(ctx); err == nil {
		t.Fatal("cancelled")
	}
	if _, err := os.Stat(filepath.Join(f.config, "contacted")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected network request")
	}
}
