package hosteddb

import (
	"context"
	_ "embed"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/workngn/workngn-next/internal/hosted"
)

//go:embed service/subscriptions.sql
var subscriptionFixture string

const deliverEvent = "SELECT sandbox.deliver($1,$2,$3,$4,$5,$6)"

type fixtureEvent struct {
	space, event        string
	step                int64
	kind, invoice, plan string
}

func (e fixtureEvent) deliver(ctx context.Context, db *pgxpool.Pool) (string, error) {
	var got string
	err := db.QueryRow(ctx, deliverEvent, e.space, e.event, e.step, e.kind, e.invoice, e.plan).Scan(&got)
	return got, err
}

func (e fixtureEvent) expect(t *testing.T, db *pgxpool.Pool, want string) {
	t.Helper()
	got, err := e.deliver(t.Context(), db)
	if err != nil || got != want {
		t.Fatalf("delivery %s: got %q, want %q (%v)", e.event, got, want, err)
	}
}

func invoiceState(t *testing.T, db *pgxpool.Pool, space, invoice, plan, state string) {
	t.Helper()
	var gotPlan, gotState string
	err := db.QueryRow(t.Context(), "SELECT plan,kind FROM sandbox.invoices WHERE workspace_id=$1 AND invoice=$2", space, invoice).Scan(&gotPlan, &gotState)
	if err != nil || gotPlan != plan || gotState != state {
		t.Fatalf("invoice %s: %q %q (%v)", invoice, gotPlan, gotState, err)
	}
}

func TestSubscriptionSandbox(t *testing.T) {
	ctx := t.Context()
	dir, _, db, runtime := stagingDB(t)
	identity := pool(t, dir, "staging", "auth")
	issuer := Issuer{DB: identity, Verify: fixtureVerify}
	s := Store{DB: runtime}
	owner := signedIn(t, issuer, "first")
	member := signedIn(t, issuer, "second")
	applicant := signedIn(t, issuer, "third")
	a, err := s.CreateWorkspace(ctx, owner, "Design")
	checkOutcome(t, err, nil)
	b, err := s.CreateWorkspace(ctx, member, "Library")
	checkOutcome(t, err, nil)
	var absent bool
	if err := db.QueryRow(ctx, "SELECT to_regnamespace('sandbox') IS NULL").Scan(&absent); err != nil || !absent {
		t.Fatal("fixture present in normal deployment", err)
	}
	executeSQL(t, db, subscriptionFixture)
	first := fixtureEvent{a, "e1", 1, "paid", "i1", "Test 3"}
	for _, role := range []*pgxpool.Pool{runtime, identity} {
		if _, err := first.deliver(ctx, role); err == nil {
			t.Fatal("service login delivered an event")
		}
		for _, view := range []string{"sandbox.events", "sandbox.invoices"} {
			if _, err := role.Exec(ctx, "SELECT * FROM "+view); err == nil {
				t.Fatal("service login read", view)
			}
		}
	}
	for _, e := range []fixtureEvent{
		{a, "e0", 0, "paid", "i1", "Test 3"},
		{a, "e1", 1, "paid", "i1", "Live"},
		{a, "e1", 1, "unknown", "i1", "Test 3"},
		{a, "e1", 1, "cancelled", "", ""},
		{a, "e1", 1, "paid", "", "Test 3"},
		{"missing", "e1", 1, "paid", "i1", "Test 3"},
	} {
		e.expect(t, db, "rejected")
	}

	// Concurrent retries must deliver exactly once.
	results := make(chan string, 2)
	for range 2 {
		go func() {
			got, err := first.deliver(ctx, db)
			if err != nil {
				t.Error(err)
			}
			results <- got
		}()
	}
	x, y := <-results, <-results
	if !(x == "duplicate" && y == "applied" || x == "applied" && y == "duplicate") {
		t.Fatalf("concurrent replay %q %q", x, y)
	}
	expectUsage := func(space string, session Session, plan string, seats int, active int64) {
		t.Helper()
		u, err := s.Usage(ctx, session, space)
		if err != nil || u.Plan != plan || u.SeatLimit == nil || *u.SeatLimit != seats || u.ActiveSeats != active {
			t.Fatalf("unexpected entitlement %+v (%v)", u, err)
		}
	}
	expectUsage(a, owner, "Test 3", 3, 1)
	fixtureEvent{a, "e1", 1, "paid", "i1", "Test 8"}.expect(t, db, "rejected")
	fixtureEvent{b, "e1", 1, "paid", "i2", "Test 3"}.expect(t, db, "rejected")
	fixtureEvent{b, "e2", 1, "paid", "i1", "Test 3"}.expect(t, db, "rejected")
	fixtureEvent{b, "e3", 1, "paid", "i3", "Test 8"}.expect(t, db, "applied")
	_, err = s.Usage(ctx, member, a)
	checkOutcome(t, err, hosted.ErrDenied)
	inv, err := s.Invite(ctx, owner, a, Subject{"test.provider", "second"}, hosted.Member)
	checkOutcome(t, err, nil)
	checkOutcome(t, s.AcceptInvite(ctx, member, a, inv), nil)
	channel, err := s.CreateChannel(ctx, owner, a, "studio")
	checkOutcome(t, err, nil)
	_, err = s.PostMessage(ctx, member, a, channel.ID, "", "Keep this")
	checkOutcome(t, err, nil)

	recoverPayment := fixtureEvent{a, "e5", 3, "paid", "i4", "Test 8"}
	recoverPayment.expect(t, db, "rejected")
	failed := fixtureEvent{a, "e4", 2, "failed", "i4", "Test 8"}
	failed.expect(t, db, "applied")
	invoiceState(t, db, a, "i4", "Test 8", "failed")
	expectUsage(a, owner, "Test failed", 1, 2)
	invite, err := s.Invite(ctx, owner, a, Subject{"test.provider", "third"}, hosted.Viewer)
	checkOutcome(t, err, nil)
	join := func() error { return s.AcceptInvite(ctx, applicant, a, invite) }
	checkOutcome(t, join(), hosted.ErrDenied)
	fixtureEvent{a, "e5", 3, "paid", "i4", "Test 3"}.expect(t, db, "rejected")
	fixtureEvent{a, "e5", 3, "paid", "i3", "Test 8"}.expect(t, db, "rejected")
	recoverPayment.expect(t, db, "applied")
	failed.expect(t, db, "duplicate")
	invoiceState(t, db, a, "i4", "Test 8", "paid")
	expectUsage(a, owner, "Test 8", 8, 2)
	fixtureEvent{a, "e6", 4, "refunded", "i1", "Test 3"}.expect(t, db, "rejected")
	refund := fixtureEvent{a, "e6", 4, "refunded", "i4", "Test 8"}
	refund.expect(t, db, "applied")
	refund.expect(t, db, "duplicate")
	invoiceState(t, db, a, "i4", "Test 8", "refunded")
	expectUsage(a, owner, "Test refunded", 1, 2)
	checkOutcome(t, join(), hosted.ErrDenied)
	fixtureEvent{a, "e7", 5, "paid", "i7", "Test 3"}.expect(t, db, "applied")
	checkOutcome(t, join(), nil)
	fixtureEvent{a, "e8", 6, "cancelled", "", ""}.expect(t, db, "applied")
	first.expect(t, db, "duplicate")
	later := otherIssuerSession(t, issuer)
	wait, err := s.Invite(ctx, owner, a, Subject{"other.provider", "first"}, hosted.Member)
	checkOutcome(t, err, nil)
	checkOutcome(t, s.AcceptInvite(ctx, later, a, wait), hosted.ErrDenied)
	fixtureEvent{a, "e9", 5, "paid", "i9", "Test 8"}.expect(t, db, "rejected")
	expectUsage(a, owner, "Test cancelled", 1, 3)
	expectUsage(b, member, "Test 8", 8, 1)
	invoiceState(t, db, a, "i7", "Test 3", "paid")
	rows, err := s.Messages(ctx, member, a, channel.ID, "", 10)
	if err != nil || len(rows) != 1 || rows[0].Body != "Keep this" {
		t.Fatal("lost access after cancellation", err)
	}
	// The event and the seat change share one transaction. A rollback
	// must permit a retry with the same event and invoice identifiers.
	tx, err := db.Begin(ctx)
	checkOutcome(t, err, nil)
	var result string
	err = tx.QueryRow(ctx, deliverEvent, a, "e9", 7, "paid", "i9", "Test 8").Scan(&result)
	checkOutcome(t, tx.Rollback(ctx), nil)
	if err != nil || result != "applied" {
		t.Fatal("could not stage payment", err)
	}
	expectUsage(a, owner, "Test cancelled", 1, 3)
	fixtureEvent{a, "e9", 7, "paid", "i9", "Test 8"}.expect(t, db, "applied")
	checkOutcome(t, s.AcceptInvite(ctx, later, a, wait), nil)
	expectUsage(a, owner, "Test 8", 8, 4)
	fixtureEvent{a, "e10", 8, "paid", "i10", "Test 3"}.expect(t, db, "applied")
	expectUsage(a, owner, "Test 3", 3, 4)
	invoiceState(t, db, a, "i10", "Test 3", "paid")
}

func TestSubscriptionRecovery(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "sandbox.dump")
	var first fixtureEvent
	var sourceID string
	if !t.Run("source", func(t *testing.T) {
		dir, admin, db, runtime := stagingDB(t)
		sourceID = clusterIdentifier(t, admin)
		executeSQL(t, db, subscriptionFixture)
		issuer := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
		space, err := (Store{DB: runtime}).CreateWorkspace(t.Context(), signedIn(t, issuer, "first"), "Studio")
		checkOutcome(t, err, nil)
		first = fixtureEvent{space, "e1", 1, "paid", "i1", "Test 8"}
		first.expect(t, db, "applied")
		tool(t, "pg_dump", "-h", dir, "-U", "migrator", "-Fc", "--exclude-table-data=hosted.sessions", "--exclude-table-data=hosted.memberships", "--exclude-table-data=hosted.invitations", "--exclude-table-data=hosted.invite_requests", "--exclude-table-data=hosted.ownership_offers", "-f", archive, "staging")
	}) {
		return
	}
	dir, admin, db, runtime := emptyStagingDB(t)
	if clusterIdentifier(t, admin) == sourceID {
		t.Fatal("source cluster reused")
	}
	tool(t, "pg_restore", "-h", dir, "-U", "migrator", "--single-transaction", "--exit-on-error", "-d", "staging", archive)
	first.expect(t, db, "duplicate")
	invoiceState(t, db, first.space, "i1", "Test 8", "paid")
	cancel := fixtureEvent{first.space, "e2", 2, "cancelled", "", ""}
	if _, err := cancel.deliver(t.Context(), runtime); err == nil {
		t.Fatal("restored runtime can change seats")
	}
	cancel.expect(t, db, "applied")
	first.expect(t, db, "duplicate")
	checkOutcome(t, reconcileFixture(t.Context(), db, first.space, []recoveryGrant{{Subject{"test.provider", "first"}, hosted.Owner, ""}}), nil)
	issuer := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	u, err := (Store{DB: runtime}).Usage(t.Context(), signedIn(t, issuer, "first"), first.space)
	if err != nil || u.SeatLimit == nil || *u.SeatLimit != 1 || u.Plan != "Test cancelled" || u.Simulation == nil || u.Simulation.Status != "cancelled" || len(u.Simulation.Invoices) != 1 || u.Simulation.Invoices[0].Status != "paid" {
		t.Fatal("lost cancellation after restore", err)
	}
}
