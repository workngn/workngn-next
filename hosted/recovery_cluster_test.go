package hosteddb

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/workngn/workngn-next/internal/hosted"
)

type recoveryGrant struct {
	subject Subject
	role    hosted.Role
	period  string
}

// Apply a complete synthetic roster in one transaction. A missing identity
// must leave even earlier valid entries inaccessible.
func reconcileFixture(ctx context.Context, db *pgxpool.Pool, space string, roster []recoveryGrant) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		owner := false
		for _, g := range roster {
			tag, err := tx.Exec(ctx, `INSERT INTO hosted.memberships (workspace_id,user_id,role,active,direct_period)
 SELECT $1,user_id,$2,true,coalesce(nullif($5,'')::uuid,gen_random_uuid()) FROM hosted.identities WHERE issuer=$3 AND subject=$4`,
				space, g.role, g.subject.Issuer, g.subject.ID, g.period)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return errors.New("cannot resolve a current membership")
			}
			owner = owner || g.role == hosted.Owner
		}
		if !owner {
			return errors.New("missing current owner")
		}
		return nil
	})
}

func clusterIdentifier(t *testing.T, admin *pgxpool.Pool) string {
	t.Helper()
	var id string
	if err := admin.QueryRow(t.Context(), `SELECT system_identifier::text FROM pg_control_system() WHERE current_setting('listen_addresses')=''`).Scan(&id); err != nil || id == "" {
		t.Fatal("expected a socket-only test cluster", err)
	}
	return id
}

func recoverySessions(t *testing.T, dir string) []Session {
	t.Helper()
	issuer := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: func(ctx context.Context, proof string) (Subject, error) {
		if proof == "reader" {
			return Subject{"test.provider", "reader"}, nil
		}
		return fixtureVerify(ctx, proof)
	}}
	return []Session{signedIn(t, issuer, "first"), signedIn(t, issuer, "second"), signedIn(t, issuer, "reader"), otherIssuerSession(t, issuer)}
}

func TestIndependentClusterRecovery(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "workspace.dump")
	var sourceID, space, pending string
	var request InviteRequest
	var old []Session
	var channel Channel
	var root, reply Message
	var ticket Ticket
	var checklist SavedChecklist
	var continuous, sealed DirectConversation
	var private DirectMessage
	// Synthetic continuity evidence fixed outside the archive. Never use
	// values from backed-up conversations to decide who regains access.
	const ownerPeriod = "00000000-0000-4000-8000-000000000001"
	const readerPeriod = "00000000-0000-4000-8000-000000000002"

	// The source subtest owns its cluster. All its pools and the server are
	// closed and its data directory removed before the destination starts.
	if !t.Run("source", func(t *testing.T) {
		ctx := t.Context()
		dir, admin, config, runtime := stagingDB(t)
		sourceID = clusterIdentifier(t, admin)
		old = recoverySessions(t, dir)
		owner, writer, reader, invitee := old[0], old[1], old[2], old[3]
		store := Store{DB: runtime}
		var err error
		space, err = store.CreateWorkspace(ctx, owner, "Book club")
		checkOutcome(t, err, nil)
		configurePlan(t, config, space, "Example", 3)
		for id, session := range map[string]Session{"second": writer, "reader": reader} {
			invite, err := store.Invite(ctx, owner, space, Subject{"test.provider", id}, hosted.Member)
			checkOutcome(t, err, nil)
			checkOutcome(t, store.AcceptInvite(ctx, session, space, invite), nil)
		}
		_, err = config.Exec(ctx, `UPDATE hosted.memberships m SET direct_period=CASE i.subject WHEN 'first' THEN $2::uuid ELSE $3::uuid END
 FROM hosted.identities i WHERE m.workspace_id=$1 AND m.user_id=i.user_id AND i.subject IN ('first','reader')`, space, ownerPeriod, readerPeriod)
		checkOutcome(t, err, nil)
		_, err = store.SetMemberName(ctx, owner, space, "", "Organizer")
		checkOutcome(t, err, nil)
		_, err = store.SetMemberName(ctx, writer, space, "", "Former contributor")
		checkOutcome(t, err, nil)
		channel, err = store.CreateChannel(ctx, owner, space, "Planning")
		checkOutcome(t, err, nil)
		root, err = store.PostMessage(ctx, owner, space, channel.ID, "", "Where?")
		checkOutcome(t, err, nil)
		reply, err = store.PostMessage(ctx, writer, space, channel.ID, root.ID, "At the library.")
		checkOutcome(t, err, nil)
		checkOutcome(t, store.setReaction(ctx, writer, space, channel.ID, reply.ID, "eyes", true), nil)
		continuous, err = store.OpenDirect(ctx, reader, space, root.AuthorID)
		checkOutcome(t, err, nil)
		private, err = store.SendDirect(ctx, reader, space, continuous.ID, "Private notes")
		checkOutcome(t, err, nil)
		sealed, err = store.OpenDirect(ctx, writer, space, root.AuthorID)
		checkOutcome(t, err, nil)
		_, err = store.SendDirect(ctx, owner, space, sealed.ID, "Previously shared")
		checkOutcome(t, err, nil)
		ticket, err = store.TicketFromMessage(ctx, reader, space, channel.ID, reply.ID, "Book a room")
		checkOutcome(t, err, nil)
		choices, err := store.Choices(ctx, writer, space, "", 10)
		checkOutcome(t, err, nil)
		for _, choice := range choices {
			if choice.Self {
				ticket.AssigneeID = choice.ID
			}
		}
		if ticket.AssigneeID == "" {
			t.Fatal("missing writer choice")
		}
		ticket.Priority = "urgent"
		triaged, err := store.Triage(ctx, reader, hosted.Target{WorkspaceID: space, TicketID: ticket.ID}, Triage{Status: ticket.Status, Priority: ticket.Priority, AssigneeID: ticket.AssigneeID}, ticket.Version)
		checkOutcome(t, err, nil)
		ticket.Version = triaged.Version
		target := hosted.Target{WorkspaceID: space, TicketID: ticket.ID}
		hub := NewRunnerHub("stage.invalid", store)
		_, in := reviewFixture(t, hub, owner, target)
		_, err = hub.control(ctx, owner, "/api/runners/save", in)
		checkOutcome(t, err, nil)
		history, err := store.Checklists(ctx, reader, target, 0)
		if err != nil || len(history.Entries) != 1 {
			t.Fatal("missing saved checklist", err)
		}
		checklist = history.Entries[0]
		request, err = store.RequestInvite(ctx, invitee, space)
		checkOutcome(t, err, nil)
		pending, err = store.Invite(ctx, owner, space, Subject{"other.provider", "first"}, hosted.Member)
		checkOutcome(t, err, nil)
		_, err = store.PreviewInvite(ctx, invitee, space, pending)
		checkOutcome(t, err, nil)
		closed := signedIn(t, Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}, "third")
		review, err := store.PrepareClosure(ctx, closed)
		checkOutcome(t, err, nil)
		checkOutcome(t, store.CloseAccount(ctx, closed, review.Confirmation), nil)
		offer := ownershipConfirmation(t, store, owner, space, ticket.AssigneeID, "proposed")
		checkOutcome(t, ownershipDecision(ctx, store, owner, space, "offer", offer), nil)
		start := time.Now()
		tool(t, "pg_dump", "-h", dir, "-U", "migrator", "-Fc", "--exclude-table-data=hosted.sessions", "--exclude-table-data=hosted.memberships", "--exclude-table-data=hosted.invitations", "--exclude-table-data=hosted.invite_requests", "--exclude-table-data=hosted.ownership_offers", "-f", archive, "staging")
		t.Logf("logical backup %s", time.Since(start))
		// The archive predates all of these decisions.
		checkOutcome(t, store.RemoveMember(ctx, owner, space, Subject{"test.provider", "second"}), nil)
		checkOutcome(t, store.ChangeRole(ctx, owner, space, Subject{"test.provider", "reader"}, hosted.Viewer), nil)
		checkOutcome(t, store.RevokeInvite(ctx, owner, space, pending), nil)
	}) {
		return
	}

	ctx := t.Context()
	start := time.Now()
	dir, admin, db, runtime := emptyStagingDB(t)
	if clusterIdentifier(t, admin) == sourceID {
		t.Fatal("source cluster reused")
	}
	provisioned := time.Now()
	tool(t, "pg_restore", "-h", dir, "-U", "migrator", "--single-transaction", "--exit-on-error", "-d", "staging", archive)
	restored := time.Now()
	var excess bool
	if err := db.QueryRow(ctx, `SELECT
 has_table_privilege('app','hosted.memberships','SELECT,INSERT,UPDATE,DELETE')
 OR has_table_privilege('app','hosted.sessions','SELECT,INSERT,UPDATE,DELETE')
 OR has_table_privilege('auth','hosted.tickets','SELECT')
 OR has_table_privilege('auth','hosted.messages','SELECT')
 OR EXISTS (SELECT FROM pg_roles WHERE rolname IN ('app','auth','migrator') AND (rolsuper OR rolbypassrls))`).Scan(&excess); err != nil || excess {
		t.Fatal("restored role privileges", err)
	}
	var grants int
	if err := db.QueryRow(ctx, `SELECT (SELECT count(*) FROM hosted.sessions) + (SELECT count(*) FROM hosted.memberships) + (SELECT count(*) FROM hosted.invitations) + (SELECT count(*) FROM hosted.invite_requests) + (SELECT count(*) FROM hosted.ownership_offers)`).Scan(&grants); err != nil || grants != 0 {
		t.Fatal("access records present before reconciliation", err)
	}
	store := Store{DB: runtime}
	for _, previous := range old {
		_, err := store.Workspaces(ctx, previous)
		checkOutcome(t, err, hosted.ErrDenied)
	}
	issuer := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	_, _, denied := issuer.SignIn(ctx, "third")
	checkOutcome(t, denied, hosted.ErrDenied)
	fresh := recoverySessions(t, dir)
	owner, removed, reader, invitee := fresh[0], fresh[1], fresh[2], fresh[3]
	target := hosted.Target{WorkspaceID: space, TicketID: ticket.ID}
	deny := func(session Session) {
		t.Helper()
		_, err := store.Checklists(ctx, session, target, 0)
		checkOutcome(t, err, hosted.ErrDenied)
		_, err = store.Usage(ctx, session, space)
		checkOutcome(t, err, hosted.ErrDenied)
		spaces, err := store.Workspaces(ctx, session)
		if err != nil || len(spaces) > 0 {
			t.Fatal("unexpected workspace discovery", err)
		}
		_, err = store.DirectList(ctx, session, space, "", 10)
		checkOutcome(t, err, hosted.ErrDenied)
		_, err = store.DirectMessages(ctx, session, space, continuous.ID, "", 10)
		checkOutcome(t, err, hosted.ErrDenied)
		_, err = store.reactions(ctx, session, space, channel.ID, "", 10)
		checkOutcome(t, err, hosted.ErrDenied)
		_, err = store.Messages(ctx, session, space, channel.ID, "", 10)
		checkOutcome(t, err, hosted.ErrDenied)
		_, err = store.Activity(ctx, session, target, 0, 10)
		checkOutcome(t, err, hosted.ErrDenied)
		_, err = store.Contributions(ctx, session, space, "", "", 10)
		checkOutcome(t, err, hosted.ErrDenied)
		_, err = store.members(ctx, session, space, "", 10, false)
		checkOutcome(t, err, hosted.ErrDenied)
		_, err = store.SetMemberName(ctx, session, space, "", "Unavailable")
		checkOutcome(t, err, hosted.ErrDenied)
		_, err = store.Choices(ctx, session, space, "", 10)
		checkOutcome(t, err, hosted.ErrDenied)
		_, err = store.TicketSource(ctx, session, target)
		checkOutcome(t, err, hosted.ErrDenied)
		_, err = store.Edit(ctx, session, target, "not allowed", ticket.Version)
		checkOutcome(t, err, hosted.ErrDenied)
	}
	for _, session := range fresh {
		deny(session)
	}
	// This current fixture comes from outside the dump and never queries the
	// original database. Issuer and subject together identify each person.
	roster := []recoveryGrant{
		{Subject{"test.provider", "first"}, hosted.Owner, ownerPeriod},
		{Subject{"test.provider", "reader"}, hosted.Viewer, readerPeriod},
	}
	incomplete := append(slices.Clone(roster), recoveryGrant{Subject{"test.provider", "unknown"}, hosted.Member, ""})
	if reconcileFixture(ctx, db, space, incomplete) == nil {
		t.Fatal("accepted an unresolved identity")
	}
	if reconcileFixture(ctx, db, space, roster[1:]) == nil {
		t.Fatal("accepted an ownerless roster")
	}
	deny(owner)
	deny(reader)
	verified := time.Now()
	checkOutcome(t, reconcileFixture(ctx, db, space, roster), nil)
	reconciled := time.Now()

	usage, err := store.Usage(ctx, owner, space)
	if err != nil || usage.SeatLimit == nil || *usage.SeatLimit != 3 || usage.Plan != "Example" || usage.ActiveSeats != 2 || usage.Channels != 1 || usage.Messages != 1 || usage.Replies != 1 || usage.Tickets != 1 {
		t.Fatal("usage did not match the restored records and current roster", err)
	}
	_, err = store.Usage(ctx, reader, space)
	checkOutcome(t, err, hosted.ErrDenied)
	deny(removed)
	deny(invitee)
	_, err = store.ReadRequest(ctx, owner, space, request.Code)
	checkOutcome(t, err, hosted.ErrDenied)
	_, err = store.PreviewInvite(ctx, invitee, space, pending)
	checkOutcome(t, err, hosted.ErrDenied)
	checkOutcome(t, store.AcceptInvite(ctx, invitee, space, pending), hosted.ErrDenied)
	for _, session := range old {
		_, err := store.Read(ctx, session, target)
		checkOutcome(t, err, hosted.ErrDenied)
	}
	for session, role := range map[Session]hosted.Role{owner: hosted.Owner, reader: hosted.Viewer} {
		spaces, err := store.Workspaces(ctx, session)
		if err != nil || len(spaces) != 1 || spaces[0].Role != role || spaces[0].ID != space {
			t.Fatal("unexpected recovered role", err)
		}
		pairs, err := store.DirectList(ctx, session, space, "", 10)
		if err != nil || len(pairs) != 1 || pairs[0].ID != continuous.ID {
			t.Fatal("missing authorized private pair", err)
		}
		posts, err := store.DirectMessages(ctx, session, space, continuous.ID, "", 10)
		if err != nil || !slices.Equal(posts, []DirectMessage{private}) {
			t.Fatal("direct history changed", err)
		}
		_, err = store.SendDirect(ctx, session, space, continuous.ID, "blocked by viewer")
		checkOutcome(t, err, hosted.ErrDenied)
		_, err = store.DirectMessages(ctx, session, space, sealed.ID, "", 10)
		checkOutcome(t, err, hosted.ErrDenied)
		channels, err := store.Channels(ctx, session, space, "", 10)
		if err != nil || !slices.Equal(channels, []Channel{channel}) {
			t.Fatal("channel mismatch", err)
		}
		groups, err := store.reactions(ctx, session, space, channel.ID, "", 10)
		if err != nil || len(groups) != 1 || groups[0].ID != reply.ID || !slices.Equal(groups[0].Eyes, []string{reply.AuthorID}) {
			t.Fatal("restored reaction mismatch", err)
		}
		messages, err := store.Messages(ctx, session, space, channel.ID, "", 10)
		if err != nil || !slices.Equal(messages, []Message{root, reply}) {
			t.Fatal("reply mismatch", err)
		}
		tickets, err := store.Tickets(ctx, session, space, "", 10)
		if err != nil || !slices.Equal(tickets, []Ticket{ticket}) {
			t.Fatal("ticket mismatch", err)
		}
		history, err := store.Checklists(ctx, session, target, 0)
		if err != nil || len(history.Entries) != 1 || history.Entries[0] != checklist || checklist.MemberID != root.AuthorID {
			t.Fatal("lost reviewed checklist", err)
		}
		page, err := store.Activity(ctx, session, target, 0, 10)
		if err != nil || len(page.Events) != 2 || page.AssigneeID != ticket.AssigneeID || page.Version != ticket.Version || page.Priority != "urgent" {
			t.Fatal("lost assignment history", err)
		}
		choices, err := store.Choices(ctx, session, space, "", 10)
		if err != nil || len(choices) != 1 || choices[0].Role != hosted.Owner || choices[0].Name != "Organizer" || choices[0].ID != root.AuthorID || reply.AuthorID != ticket.AssigneeID {
			t.Fatal("recovery restored inactive assignee access", err)
		}
		directory, err := store.members(ctx, session, space, "", 10, false)
		if err != nil || len(directory) != 2 {
			t.Fatal("unexpected recovered directory", err)
		}
		for _, member := range directory {
			if member.ID == reply.AuthorID || member.Name == "Former contributor" {
				t.Fatal("removed writer present after restore")
			}
		}
		personal, err := store.Contributions(ctx, session, space, "", "", 10)
		checkOutcome(t, err, nil)
		if role == hosted.Owner {
			if personal.Name != "Organizer" || len(personal.Messages) != 1 || personal.Messages[0].ID != root.ID {
				t.Fatal("wrong restored author export")
			}
		} else if len(personal.Messages) != 0 || personal.Name != "" {
			t.Fatal("restored viewer exported another person's contributions")
		}
		source, err := store.TicketSource(ctx, session, target)
		if err != nil || source != (Source{Channel: channel, Message: reply, Root: root}) {
			t.Fatal("source mismatch", err)
		}
	}
	_, err = store.Edit(ctx, reader, target, "stale grant", ticket.Version)
	checkOutcome(t, err, hosted.ErrDenied)
	saved, err := store.Edit(ctx, owner, target, "Room booked", ticket.Version)
	if err != nil || saved.Version == ticket.Version {
		t.Fatal("new authorized write failed", err)
	}
	_, err = store.Edit(ctx, owner, target, "stale version", ticket.Version)
	checkOutcome(t, err, ErrTicketConflict)
	// A later new grant, even to the exact old subject, must not
	// recover a conversation sealed by the interruption.
	reinvite, err := store.Invite(ctx, owner, space, Subject{"test.provider", "second"}, hosted.Member)
	checkOutcome(t, err, nil)
	checkOutcome(t, store.AcceptInvite(ctx, removed, space, reinvite), nil)
	for _, user := range []Session{owner, removed} {
		_, err = store.DirectMessages(ctx, user, space, sealed.ID, "", 10)
		checkOutcome(t, err, hosted.ErrDenied)
	}
	end := time.Now()
	t.Logf("new cluster and roles %s, restore %s, access checks %s, roster %s, final verification %s, total recovery %s", provisioned.Sub(start), restored.Sub(provisioned), verified.Sub(restored), reconciled.Sub(verified), end.Sub(reconciled), end.Sub(start))
}
