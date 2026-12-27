package hosteddb

import (
	"strconv"
	"testing"

	"github.com/workngn/workngn-next/internal/hosted"
)

func TestSubscriptionOperator(t *testing.T) {
	ctx := t.Context()
	socket, _, db, runtime := stagingDB(t)
	identity := Issuer{DB: pool(t, socket, "staging", "auth"), Verify: fixtureVerify}
	a, b := signedIn(t, identity, "first"), signedIn(t, identity, "second")
	store := Store{DB: runtime}
	w, err := store.CreateWorkspace(ctx, a, "Studio")
	checkOutcome(t, err, nil)
	other, err := store.CreateWorkspace(ctx, b, "Studio")
	checkOutcome(t, err, nil)
	checkUsage := func(space string, actor Session, want string, count int) {
		t.Helper()
		u, err := store.Usage(ctx, actor, space)
		checkOutcome(t, err, nil)
		if want == "" {
			if u.Simulation != nil {
				t.Fatal("unexpected invoice state")
			}
			return
		}
		if u.Simulation == nil || u.Simulation.Status != want || len(u.Simulation.Invoices) != count {
			t.Fatal("wrong invoice state")
		}
	}
	checkUsage(w, a, "", 0)
	install := []string{"-X", "-w", "-h", socket, "-U", "migrator", "-d", "staging", "-v", "ON_ERROR_STOP=1"}
	tool(t, "psql", append(install, "--single-transaction", "-f", "service/subscriptions.sql")...)
	checkUsage(w, a, "", 0)
	run := func() {
		tool(t, "psql", append(install, "-v", "workspace="+w, "-v", "event=e1", "-v", "step=1", "-v", "action=paid", "-v", "invoice=i1", "-v", "tier=Test 3", "-f", "service/record-event.sql")...)
	}
	run()
	run()
	checkUsage(w, a, "paid", 1)
	id, err := store.Invite(ctx, a, w, Subject{"test.provider", "second"}, hosted.Member)
	checkOutcome(t, err, nil)
	checkOutcome(t, store.AcceptInvite(ctx, b, w, id), nil)
	_, err = store.Usage(ctx, b, w)
	checkOutcome(t, err, hosted.ErrDenied)
	checkOutcome(t, store.ChangeRole(ctx, a, w, Subject{"test.provider", "second"}, hosted.Owner), nil)
	checkUsage(w, b, "paid", 1)
	checkOutcome(t, store.ChangeRole(ctx, a, w, Subject{"test.provider", "second"}, hosted.Viewer), nil)
	_, err = store.Usage(ctx, b, w)
	checkOutcome(t, err, hosted.ErrDenied)
	checkUsage(other, b, "", 0)
	configurePlan(t, db, other, "Example", 5)
	fixtureEvent{other, "e8", 1, "paid", "i8", "Test 3"}.expect(t, db, "rejected")
	for step := 2; step <= 7; step++ {
		key := strconv.Itoa(step)
		fixtureEvent{w, "e" + key, int64(step), "paid", "i" + key, "Test 8"}.expect(t, db, "applied")
	}
	checkUsage(w, a, "paid", 5)
	fixtureEvent{w, "e8", 8, "failed", "i8", "Test 8"}.expect(t, db, "applied")
	checkUsage(w, a, "failed", 5)
	fixtureEvent{w, "e9", 9, "cancelled", "", ""}.expect(t, db, "applied")
	checkUsage(w, a, "cancelled", 5)
	u, err := store.Usage(ctx, a, w)
	if err != nil || u.Simulation.Invoices[0].ID != "i8" || u.Simulation.Invoices[0].Status != "failed" || u.Simulation.Invoices[4].ID != "i4" {
		t.Fatal("wrong invoice history")
	}
	_, err = store.Usage(ctx, b, w)
	checkOutcome(t, err, hosted.ErrDenied)
	if _, err = db.Exec(ctx, "UPDATE hosted.workspaces SET seat_limit=99 WHERE id=$1", w); err == nil {
		t.Fatal("seat drift")
	}
}
