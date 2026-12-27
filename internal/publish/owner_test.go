package publish

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func ownerFixture(t *testing.T) (fixture, Owner) {
	t.Helper()
	f := setup(t)
	data := filepath.Join(filepath.Dir(f.config), "data")
	if err := os.Mkdir(data, 0700); err != nil {
		t.Fatal(err)
	}
	o := Owner{Publisher: f.Publisher, Data: data, TicketID: f.a.TicketID, Commit: f.a.Commit}
	records := []map[string]string{}
	for _, id := range []string{"WNG-1", "WNG-2", "WNG-3", "WNG-4", "WNG-5", "WNG-6"} {
		records = append(records, map[string]string{"id": id, "provider": "demo", "status": "backlog"})
	}
	records = append(records, map[string]string{"id": o.TicketID, "provider": "demo", "status": "accepted", "base": f.a.Base, "commit": o.Commit, "patch": f.a.Patch})
	raw, _ := json.Marshal(map[string]any{"version": 1, "repo": f.Checkout, "tickets": records})
	write(t, filepath.Join(data, "state.json"), string(raw))
	return f, o
}

func TestOwnerGuard(t *testing.T) {
	f, o := ownerFixture(t)
	state := filepath.Join(o.Data, "state.json")
	original, _ := os.ReadFile(state)
	folder, err := os.Open(o.Data)
	if err != nil {
		t.Fatal(err)
	}
	if err = syscall.Flock(int(folder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Preview(t.Context()); err == nil {
		t.Fatal("bypassed active workspace lock")
	}
	folder.Close()
	for _, value := range []string{"review", "failed", "backlog"} {
		write(t, state, strings.Replace(string(original), "accepted", value, 1))
		if _, err := o.Preview(t.Context()); err == nil {
			t.Fatal("not accepted")
		}
	}
	write(t, state, string(original))
	if _, err := o.Draft(t.Context(), func(context.Context, Preview) bool { return false }); err == nil {
		t.Fatal("refusal ignored")
	}
	if _, err := o.Draft(t.Context(), func(_ context.Context, p Preview) bool {
		write(t, state, strings.Replace(string(original), "accepted", "review", 1))
		return true
	}); err == nil {
		t.Fatal("changed acceptance ignored")
	}
	write(t, state, string(original))
	if _, err := o.Draft(t.Context(), func(_ context.Context, p Preview) bool {
		branch := git(t, f.Checkout, "branch", "--list", "--format=%(refname)", "workngn/*")
		git(t, f.Checkout, "update-ref", branch, f.a.Base)
		return true
	}); err == nil {
		t.Fatal("moved branch")
	}
	if got := git(t, f.remote, "branch", "--list", "workngn/*"); got != "" {
		t.Fatal("unexpected push")
	}
}

func addStatusAPI(t *testing.T, f fixture) {
	t.Helper()
	script, err := os.ReadFile(f.GH)
	if err != nil {
		t.Fatal(err)
	}
	routes := `
 "GET repos/org/project/pulls/42") cat current;;
 "GET repos/org/project/commits/` + f.a.Commit + `/check-runs?filter=latest&per_page=20&page=1") cat first;;
 "GET repos/org/project/commits/` + f.a.Commit + `/check-runs?filter=latest&per_page=20&page=2") cat second;;
 "GET repos/org/project/commits/` + f.a.Commit + `/status?per_page=20&page=1") cat statuses;;
`
	write(t, f.GH, strings.Replace(string(script), " *) exit 10;;", routes+" *) exit 10;;", 1))
}

func TestReceiptRefresh(t *testing.T) {
	f, o := ownerFixture(t)
	addStatusAPI(t, f)
	p := f.preview(t)
	history, _ := os.ReadFile(filepath.Join(o.Data, "state.json"))
	confirm := func(_ context.Context, v Preview) bool { return p.Scope == v.Scope }
	r, err := o.Draft(t.Context(), confirm)
	if err != nil || r.State != "draft" || r.Checks.Known || r.Commit != o.Commit {
		t.Fatal(r, err)
	}
	path := filepath.Join(o.Data, receiptFile(o.Commit))
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("receipt not private")
	}
	saved, err := o.Status(t.Context())
	if err != nil || saved.URL != r.URL {
		t.Fatal(err)
	}
	draft, _ := os.ReadFile(filepath.Join(f.config, "draft"))
	current := filepath.Join(f.config, "current")
	live := strings.Replace(string(draft), `"draft":true`, `"draft":false,"merged":false`, 1)
	write(t, current, live)
	var checks []map[string]any
	for i := 1; i <= 21; i++ {
		checks = append(checks, map[string]any{"id": i, "head_sha": o.Commit, "status": "completed", "conclusion": "success"})
	}
	page := func(rows []map[string]any) string {
		raw, _ := json.Marshal(map[string]any{"total_count": 21, "check_runs": rows})
		return string(raw)
	}
	write(t, filepath.Join(f.config, "first"), page(checks[:20]))
	second := filepath.Join(f.config, "second")
	write(t, second, page(checks[20:]))
	statuses := filepath.Join(f.config, "statuses")
	write(t, statuses, `{"sha":"`+o.Commit+`","total_count":2,"statuses":[{"id":1,"state":"pending"},{"id":2,"state":"failure"}]}`)
	r, err = o.Draft(t.Context(), func(context.Context, Preview) bool { t.Fatal("duplicate approval"); return false })
	if err != nil || r.State != "open" || r.Checks != (Checks{Known: true, Passed: 21, Pending: 1, Failed: 1}) {
		t.Fatal(r, err)
	}
	count, _ := os.ReadFile(filepath.Join(f.config, "count"))
	if string(count) != "post\n" {
		t.Fatal("republished")
	}
	// A mismatched source or changed GitHub destination must leave prior evidence intact.
	for _, wrong := range []string{strings.ReplaceAll(live, o.Commit, f.a.Base), strings.ReplaceAll(live, "org/project", "different/project")} {
		write(t, current, wrong)
		if _, err := o.Refresh(t.Context()); err == nil {
			t.Fatal("accepted unrelated PR")
		}
		if stored, err := o.Status(t.Context()); err != nil || stored.Checks != r.Checks {
			t.Fatal("lost last valid receipt")
		}
	}
	write(t, current, live)
	for _, bad := range []string{"{}", page(checks[:1]), strings.ReplaceAll(page(checks[20:]), o.Commit, f.a.Base)} {
		write(t, second, bad)
		r, err = o.Refresh(t.Context())
		if err != nil || r.Checks.Known || r.Checks.Passed != 0 {
			t.Fatal("partial or stale checks shown as valid")
		}
	}
	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}
	r, err = o.Refresh(t.Context())
	if err != nil || r.Checks.Known {
		t.Fatal("missing page")
	}
	write(t, second, page(checks[20:]))
	write(t, statuses, `{"sha":"`+f.a.Base+`","total_count":0,"statuses":[]}`)
	r, err = o.Refresh(t.Context())
	if err != nil || r.Checks.Known {
		t.Fatal("stale status sha")
	}
	merged := strings.Replace(live, `"merged":false`, `"merged":true,"merge_commit_sha":"`+o.Commit+`"`, 1)
	write(t, current, strings.Replace(merged, `"state":"open"`, `"state":"closed"`, 1))
	r, err = o.Refresh(t.Context())
	if err != nil || r.State != "merged" || r.MergeCommit != o.Commit {
		t.Fatal("missed merge", err)
	}
	final, _ := os.ReadFile(filepath.Join(o.Data, "state.json"))
	if string(final) != string(history) {
		t.Fatal("ticket history modified")
	}
	polluted, _ := os.ReadFile(path)
	if strings.Contains(string(polluted), "Private title") {
		t.Fatal("ticket leaked to receipt")
	}
	write(t, path, strings.ReplaceAll(string(polluted), "https://github.com/", "https://example.invalid/"))
	if _, err := o.Status(t.Context()); err == nil {
		t.Fatal("accepted an unrelated URL")
	}
}

func TestWrongRepoAndLinks(t *testing.T) {
	f, o := ownerFixture(t)
	data := filepath.Join(o.Data, "state.json")
	before, _ := os.ReadFile(data)
	write(t, data, strings.Replace(string(before), f.Checkout, "/other/project", 1))
	if _, err := o.Preview(t.Context()); err == nil {
		t.Fatal("wrong project")
	}
	write(t, data, string(before))
	if err := os.Symlink(data, filepath.Join(o.Data, receiptFile(o.Commit))); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Status(t.Context()); err == nil {
		t.Fatal("linked receipt")
	}
	if _, err := o.Draft(t.Context(), func(context.Context, Preview) bool { t.Fatal("linked receipt"); return true }); err == nil {
		t.Fatal("unsafe receipt accepted")
	}
}
