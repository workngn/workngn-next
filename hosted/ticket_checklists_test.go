package hosteddb

import (
	"context"
	"errors"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/workngn/workngn-next/hosted/internal/runnerplan"
	"github.com/workngn/workngn-next/internal/hosted"
)

// Start at the already verified result boundary. TestRunnerChecklistScope
// covers the preceding offer, local confirmation and receipt verification.
func reviewFixture(t *testing.T, hub *RunnerHub, s Session, target hosted.Target) (*presence, map[string]string) {
	t.Helper()
	ctx := t.Context()
	rev, err := hub.store.Read(ctx, s, target)
	checkOutcome(t, err, nil)
	p := hub.start(ctx, target.WorkspaceID, "studio")
	if p == nil {
		t.Fatal("no available connection")
	}
	p.Checklists = true
	in := map[string]string{"workspaceID": p.Workspace, "reference": p.Reference, "project": p.Project}
	_, err = hub.control(ctx, s, "/api/runners/approve", in)
	checkOutcome(t, err, nil)
	task := runnerplan.Offer{ID: "fixture-request", Action: runnerplan.Action, Ticket: target.TicketID, Version: rev.Version, Body: rev.Body, Status: "review", Until: time.Now().Add(5 * time.Minute)}
	task.Result = task.Checklist()
	p.Task = &task
	in["ticketID"], in["version"], in["requestID"], in["result"], in["decision"] = task.Ticket, task.Version, task.ID, task.Result, "save-to-ticket"
	if _, err = hub.control(ctx, s, "/api/runners/save", in); !errors.Is(err, hosted.ErrDenied) {
		t.Fatal("unreviewed save")
	}
	in["decision"] = "reviewed"
	_, err = hub.control(ctx, s, "/api/runners/review", in)
	checkOutcome(t, err, nil)
	in["decision"] = "save-to-ticket"
	return p, in
}

func TestTicketChecklistHistory(t *testing.T) {
	ctx := t.Context()
	dir, _, db, runtime := stagingDB(t)
	issuer := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	owner, otherSession, reader, stranger := signedIn(t, issuer, "first"), signedIn(t, issuer, "first"), signedIn(t, issuer, "second"), signedIn(t, issuer, "third")
	store := Store{DB: runtime}
	hub := NewRunnerHub("stage.invalid", store)
	ticket := func(s Session) hosted.Target {
		w, err := store.CreateWorkspace(ctx, s, "Workshop")
		checkOutcome(t, err, nil)
		target := hosted.Target{WorkspaceID: w, TicketID: "UX-1"}
		checkOutcome(t, store.Create(ctx, s, target, "\t First \r\n\n\u00a0Next \u2003"), nil)
		return target
	}
	a, b := ticket(owner), ticket(stranger)
	access := Subject{"test.provider", "second"}
	invite, err := store.Invite(ctx, owner, a.WorkspaceID, access, hosted.Viewer)
	checkOutcome(t, err, nil)
	checkOutcome(t, store.AcceptInvite(ctx, reader, a.WorkspaceID, invite), nil)
	read := func(s Session, target hosted.Target, before int64) ChecklistPage {
		page, err := store.Checklists(ctx, s, target, before)
		checkOutcome(t, err, nil)
		return page
	}
	save := func(s Session, in map[string]string) error {
		_, err := hub.control(ctx, s, "/api/runners/save", in)
		return err
	}
	before, err := store.Read(ctx, owner, a)
	checkOutcome(t, err, nil)
	p, in := reviewFixture(t, hub, owner, a)
	if len(read(reader, a, 0).Entries) != 0 {
		t.Fatal("private review leaked")
	}
	for _, other := range []Session{otherSession, reader, stranger} {
		checkOutcome(t, save(other, in), hosted.ErrDenied)
	}
	for k := range in {
		bad := maps.Clone(in)
		bad[k] += "x"
		if save(owner, bad) == nil {
			t.Fatal("changed save field accepted", k)
		}
	}
	// Competing sessions and duplicate clicks must keep one immutable entry.
	_, second := reviewFixture(t, hub, otherSession, a)
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for i := range 8 {
		wg.Go(func() {
			if i%2 == 0 {
				results <- save(owner, in)
			} else {
				results <- save(otherSession, second)
			}
		})
	}
	wg.Wait()
	close(results)
	for err := range results {
		checkOutcome(t, err, nil)
	}
	first := read(reader, a, 0)
	if len(first.Entries) != 1 || first.Entries[0].Result != in["result"] || first.Entries[0].Version != before.Version || !validUUID.MatchString(first.Entries[0].MemberID) || first.Entries[0].At.IsZero() || p.reviewed != nil || p.Task.Status != "saved" {
		t.Fatal("missing receipt or duplicated result")
	}
	checkOutcome(t, save(owner, in), nil)
	if read(owner, a, 0).Entries[0] != first.Entries[0] {
		t.Fatal("retry overwrote audit")
	}
	mutated, err := store.Read(ctx, reader, a)
	if err != nil || mutated != before {
		t.Fatal("changed ticket")
	}
	if len(read(stranger, b, 0).Entries) != 0 {
		t.Fatal("cross-tenant disclosure")
	}
	_, err = store.Checklists(ctx, stranger, a, 0)
	checkOutcome(t, err, hosted.ErrDenied)
	// Even within an authorized tenant only an owner can save exact derived content.
	for _, s := range []Session{stranger, reader, owner} {
		err := store.withSession(ctx, s, func(ctx context.Context, tx pgx.Tx) error {
			var count int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM hosted.ticket_checklists").Scan(&count); err != nil {
				return err
			}
			if (s == stranger && count != 0) || (s != stranger && count != 1) {
				return hosted.ErrDenied
			}
			var ok bool
			result := in["result"]
			if s == owner {
				result += " forged"
			}
			err := tx.QueryRow(ctx, "SELECT hosted.save_checklist($1,$2,$3,$4)", a.WorkspaceID, a.TicketID, before.Version, result).Scan(&ok)
			if ok {
				return hosted.ErrDenied
			}
			return err
		})
		checkOutcome(t, err, nil)
	}
	checkOutcome(t, store.RemoveMember(ctx, owner, a.WorkspaceID, access), nil)
	_, err = store.Checklists(ctx, reader, a, 0)
	checkOutcome(t, err, hosted.ErrDenied)

	edit := func() {
		rev, err := store.Read(ctx, owner, a)
		checkOutcome(t, err, nil)
		_, err = store.Edit(ctx, owner, a, rev.Body+" updated", rev.Version)
		checkOutcome(t, err, nil)
	}
	edit()
	for _, scenario := range []string{"stale", "revoked", "expired", "closed"} {
		p, in := reviewFixture(t, hub, owner, a)
		switch scenario {
		case "stale":
			edit()
		case "revoked":
			_, err = hub.control(ctx, owner, "/api/runners/revoke", map[string]string{"workspaceID": p.Workspace, "project": p.Project, "reference": p.Reference})
			checkOutcome(t, err, nil)
		case "expired":
			p.reviewed.Until = time.Now()
		case "closed":
			ctx, cancel := context.WithCancel(ctx)
			p.ctx = ctx
			cancel()
		}
		if save(owner, in) == nil || len(read(owner, a, 0).Entries) != 1 {
			t.Fatal("unsafe save", scenario)
		}
	}
	for range 5 {
		edit()
		hub = NewRunnerHub("stage.invalid", store)
		_, in := reviewFixture(t, hub, owner, a)
		checkOutcome(t, save(owner, in), nil)
	}
	page := read(owner, a, 0)
	if len(page.Entries) != 5 || page.Entries[0].Version != page.Version {
		t.Fatal("wrong page order")
	}
	earliest := read(owner, a, 2)
	if len(earliest.Entries) != 1 || earliest.Entries[0] != first.Entries[0] || earliest.Version == before.Version {
		t.Fatal("historical entry lost")
	}
	edit()
	_, pending := reviewFixture(t, hub, owner, a)
	blocked(t, db, nil, "UPDATE hosted.memberships SET role='member' WHERE role='owner'", func() error { return save(owner, pending) })
	if read(owner, a, 0).Entries[0].Version == read(owner, a, 0).Version {
		t.Fatal("saved after role change")
	}
}
