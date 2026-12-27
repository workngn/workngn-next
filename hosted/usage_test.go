package hosteddb

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/workngn/workngn-next/internal/hosted"
)

// Deliberately available only in the fixture, never from the HTTP runtime.
func configurePlan(t *testing.T, db *pgxpool.Pool, space, label string, seats int) {
	t.Helper()
	tag, err := db.Exec(t.Context(), "UPDATE hosted.workspaces SET plan_name=$2,seat_limit=$3 WHERE id=$1", space, label, seats)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("could not configure fixture", err)
	}
}

func TestUsageAdmission(t *testing.T) {
	ctx := t.Context()
	dir, _, db, runtime := stagingDB(t)
	issuer := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	s := Store{DB: runtime}
	owner := signedIn(t, issuer, "first")
	a, err := s.CreateWorkspace(ctx, owner, "Club")
	checkOutcome(t, err, nil)
	initial, err := s.Usage(ctx, owner, a)
	if err != nil || initial != (Usage{ActiveSeats: 1}) {
		t.Fatal("unexpected default plan", err)
	}
	second := signedIn(t, issuer, "second")
	other := otherIssuerSession(t, issuer)
	members := []Session{second, other}
	subjects := []Subject{{"test.provider", "second"}, {"other.provider", "first"}}
	invites := make([]string, 2)
	configurePlan(t, db, a, "Example", 2)
	for i, subject := range subjects {
		invites[i], err = s.Invite(ctx, owner, a, subject, hosted.Member)
		checkOutcome(t, err, nil)
	}
	accept := func(i int) error { return s.AcceptInvite(ctx, members[i], a, invites[i]) }
	exactlyOne(t, func() error { return accept(0) }, func() error { return accept(1) })
	winner := 0
	spaces, err := s.Workspaces(ctx, second)
	checkOutcome(t, err, nil)
	if len(spaces) == 0 {
		winner = 1
	}
	loser := 1 - winner
	u, err := s.Usage(ctx, owner, a)
	if err != nil || u.ActiveSeats != 2 || u.Plan != "Example" || u.SeatLimit == nil || *u.SeatLimit != 2 {
		t.Fatal("incorrect seat total", err)
	}
	for _, session := range members {
		if got, err := s.Usage(ctx, session, a); err != hosted.ErrDenied || got != (Usage{}) {
			t.Fatal("member or invitee saw usage")
		}
	}
	// Existing teammates keep their access after a downgrade. Changing a role
	// does not consume or free a seat, including a viewer.
	configurePlan(t, db, a, "Reduced", 1)
	checkOutcome(t, s.ChangeRole(ctx, owner, a, subjects[winner], hosted.Viewer), nil)
	checkOutcome(t, accept(loser), hosted.ErrDenied)
	u, err = s.Usage(ctx, owner, a)
	if err != nil || u.ActiveSeats != 2 || u.Plan != "Reduced" || *u.SeatLimit != 1 {
		t.Fatal("downgrade changed membership", err)
	}
	checkOutcome(t, s.RemoveMember(ctx, owner, a, subjects[winner]), nil)
	checkOutcome(t, accept(loser), hosted.ErrDenied)
	_, err = s.PreviewInvite(ctx, members[loser], a, invites[loser])
	checkOutcome(t, err, nil)
	configurePlan(t, db, a, "Expanded", 2)
	checkOutcome(t, accept(loser), nil)
	checkOutcome(t, accept(loser), hosted.ErrDenied)
	invites[winner], err = s.Invite(ctx, owner, a, subjects[winner], hosted.Viewer)
	checkOutcome(t, err, nil)
	checkOutcome(t, accept(winner), hosted.ErrDenied)
	checkOutcome(t, s.RemoveMember(ctx, owner, a, subjects[loser]), nil)
	checkOutcome(t, accept(winner), nil)
	checkOutcome(t, s.ChangeRole(ctx, owner, a, subjects[winner], hosted.Owner), nil)
	_, err = s.Usage(ctx, members[winner], a)
	checkOutcome(t, err, nil)
	checkOutcome(t, s.ChangeRole(ctx, owner, a, subjects[winner], hosted.Viewer), nil)
	_, err = s.Usage(ctx, members[winner], a)
	checkOutcome(t, err, hosted.ErrDenied)
	if _, err := runtime.Exec(ctx, "UPDATE hosted.workspaces SET seat_limit=99"); err == nil {
		t.Fatal("runtime could change plan")
	}
	if _, err := db.Exec(ctx, "UPDATE hosted.workspaces SET seat_limit=0"); err == nil {
		t.Fatal("invalid plan accepted")
	}
}

func TestUsageRollback(t *testing.T) {
	ctx := t.Context()
	dir, _, db, runtime := stagingDB(t)
	issuer := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	s := Store{DB: runtime}
	owner := signedIn(t, issuer, "first")
	second := signedIn(t, issuer, "second")
	space, err := s.CreateWorkspace(ctx, owner, "Club")
	checkOutcome(t, err, nil)
	configurePlan(t, db, space, "Example", 2)
	invitation, err := s.Invite(ctx, owner, space, Subject{"test.provider", "second"}, hosted.Member)
	checkOutcome(t, err, nil)
	accept := func() error { return s.AcceptInvite(ctx, second, space, invitation) }
	blocked(t, db, nil, "UPDATE hosted.workspaces SET seat_limit=1", accept)
	configurePlan(t, db, space, "Example", 2)
	executeSQL(t, db, `CREATE FUNCTION hosted.abort_admission() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'fixture rejection'; END $$;
 CREATE CONSTRAINT TRIGGER reject_member AFTER INSERT ON hosted.memberships
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION hosted.abort_admission();`)
	checkOutcome(t, accept(), hosted.ErrUnavailable)
	u, err := s.Usage(ctx, owner, space)
	if err != nil || u.ActiveSeats != 1 {
		t.Fatal("failed commit consumed a seat", err)
	}
	executeSQL(t, db, "DROP TRIGGER reject_member ON hosted.memberships")
	checkOutcome(t, accept(), nil)
	checkOutcome(t, s.ChangeRole(ctx, owner, space, Subject{"test.provider", "second"}, hosted.Owner), nil)
	blocked(t, db, nil, `UPDATE hosted.memberships SET role='viewer' WHERE user_id IN
 (SELECT user_id FROM hosted.identities WHERE issuer='test.provider' AND subject='second')`, func() error {
		_, err := s.Usage(ctx, second, space)
		return err
	})
}

func TestHTTPSUsage(t *testing.T) {
	server := newHTTPSFixture(t)
	owner := signedClient(t, server, "first")
	guest := signedClient(t, server, "second")
	type input map[string]string
	const route = "/api/workspaces/usage"
	a := owner.post(t, "/api/workspaces/create", input{"name": "Club"}, 200)["workspaceID"].(string)
	b := owner.post(t, "/api/workspaces/create", input{"name": "Club"}, 200)["workspaceID"].(string)
	channel := owner.post(t, "/api/channels/create", input{"workspaceID": a, "name": "General"}, 200)["channel"].(map[string]any)["id"].(string)
	post := input{"workspaceID": a, "channelID": channel, "body": "Where?", "parentID": ""}
	post["parentID"] = owner.post(t, "/api/messages/create", post, 200)["message"].(map[string]any)["id"].(string)
	post["body"] = "Library"
	owner.post(t, "/api/messages/create", post, 200)
	owner.post(t, "/api/tickets/from-message", input{"workspaceID": a, "channelID": channel, "messageID": post["parentID"], "body": "Book a room"}, 200)
	owner.post(t, "/api/tickets/create", input{"workspaceID": a, "ticketID": "2", "body": "Confirm"}, 200)
	query := input{"workspaceID": a}
	seats := input{"workspaceID": a, "scope": "seats"}
	if available := owner.post(t, route, seats, 200); len(available) != 1 || available["seatAvailable"] != true {
		t.Fatal("expected only seat availability")
	}
	guest.post(t, route, seats, 403)
	owner.post(t, route, input{"workspaceID": a, "scope": "unknown"}, 400)
	owner.post(t, route, input{"workspaceID": a, "scope": "seats", "role": "owner"}, 400)
	owner.post(t, route, input{"workspaceID": a, "role": "owner"}, 400)
	third := guest.post(t, "/api/workspaces/create", input{"name": "Club"}, 200)["workspaceID"].(string)
	owner.post(t, route, input{"workspaceID": third}, 403)
	guest.post(t, route, query, 403)
	u := owner.post(t, route, query, 200)
	if len(u) != 7 || u["plan"] != "" || u["seatLimit"] != nil || u["activeSeats"] != float64(1) || u["channels"] != float64(1) || u["messages"] != float64(1) || u["replies"] != float64(1) || u["tickets"] != float64(2) {
		t.Fatal("unexpected workspace usage")
	}
	empty := owner.post(t, route, input{"workspaceID": b}, 200)
	for _, key := range []string{"channels", "messages", "replies", "tickets"} {
		if empty[key] != float64(0) {
			t.Fatal("aggregated another workspace")
		}
	}
	owner.post(t, "/api/sign-out", input{}, 200)
	owner.post(t, route, query, 403)
}
