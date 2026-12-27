package hosteddb

import (
	"testing"

	"github.com/workngn/workngn-next/internal/hosted"
)

func TestTicketEditConflictAPI(t *testing.T) {
	server := newHTTPSFixture(t)
	owner := signedClient(t, server, "first")
	member := signedClient(t, server, "second")
	type input map[string]string
	workspace := owner.post(t, "/api/workspaces/create", input{"name": "Club"}, 200)["workspaceID"].(string)
	owner.post(t, "/api/tickets/create", input{"workspaceID": workspace, "ticketID": "1", "body": "Original"}, 200)
	target := input{"workspaceID": workspace, "ticketID": "1"}
	original := owner.post(t, "/api/tickets/read", target, 200)
	version, ok := original["version"].(string)
	if !ok || version == "" {
		t.Fatal("missing ticket version")
	}
	edit := input{"workspaceID": workspace, "ticketID": "1", "body": "My draft"}
	owner.post(t, "/api/tickets/edit", edit, 400)
	edit["version"] = "invalid"
	owner.post(t, "/api/tickets/edit", edit, 400)
	edit["version"] = version
	member.post(t, "/api/tickets/edit", edit, 403)
	invite := owner.post(t, "/api/invites/create", input{"workspaceID": workspace, "recipientIssuer": "test.provider", "recipientID": "second", "role": "member"}, 200)["inviteID"].(string)
	member.post(t, "/api/invites/accept", input{"workspaceID": workspace, "inviteID": invite}, 200)
	first := owner.post(t, "/api/tickets/edit", input{"workspaceID": workspace, "ticketID": "1", "body": "First save", "version": version}, 200)
	if first["version"] == version || first["body"] != "First save" {
		t.Fatal("edit did not rotate version")
	}
	conflict := member.post(t, "/api/tickets/edit", edit, 409)
	if conflict["error"] != "Ticket changed. Read it again before saving." {
		t.Fatal("unexpected conflict detail")
	}
	next := member.post(t, "/api/tickets/read", target, 200)
	if next["version"] != first["version"] || next["body"] != "First save" {
		t.Fatal("lost edit")
	}
	edit["version"] = next["version"].(string)
	edit["body"] = "Original"
	restored := member.post(t, "/api/tickets/edit", edit, 200)
	if restored["version"] == version {
		t.Fatal("old version reused after text restored")
	}
	edit["version"] = version
	owner.post(t, "/api/tickets/edit", edit, 409)
	owner.post(t, "/api/members/remove", input{"workspaceID": workspace, "recipientIssuer": "test.provider", "recipientID": "second"}, 200)
	denied := member.post(t, "/api/tickets/edit", edit, 403)
	edit["ticketID"] = "missing"
	missing := member.post(t, "/api/tickets/edit", edit, 403)
	if denied["error"] != missing["error"] {
		t.Fatal("revoked client could distinguish ticket existence")
	}
}

func TestConcurrentLinkedEdits(t *testing.T) {
	ctx := t.Context()
	dir, _, _, app := stagingDB(t)
	identity := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	s := Store{DB: app}
	owner := signedIn(t, identity, "first")
	member := signedIn(t, identity, "second")
	guest := Subject{"test.provider", "second"}
	a, err := s.CreateWorkspace(ctx, owner, "Club")
	checkOutcome(t, err, nil)
	invite, err := s.Invite(ctx, owner, a, guest, hosted.Member)
	checkOutcome(t, err, nil)
	checkOutcome(t, s.AcceptInvite(ctx, member, a, invite), nil)
	channel, err := s.CreateChannel(ctx, owner, a, "general")
	checkOutcome(t, err, nil)
	message, err := s.PostMessage(ctx, owner, a, channel.ID, "", "Meet at noon?")
	checkOutcome(t, err, nil)
	ticket, err := s.TicketFromMessage(ctx, owner, a, channel.ID, message.ID, "Schedule meeting")
	checkOutcome(t, err, nil)
	list, err := s.Tickets(ctx, member, a, "", 10)
	if err != nil || len(list) != 1 || list[0] != ticket || ticket.Version == "" {
		t.Fatal("list version mismatch")
	}
	target := hosted.Target{WorkspaceID: a, TicketID: ticket.ID}
	ready := make(chan struct{})
	type outcome struct {
		rev Revision
		err error
	}
	done := make(chan outcome, 2)
	for i, session := range []Session{owner, member} {
		go func() {
			<-ready
			rev, err := s.Edit(ctx, session, target, []string{"Noon", "One"}[i], ticket.Version)
			done <- outcome{rev, err}
		}()
	}
	close(ready)
	winner, loser := <-done, <-done
	if winner.err != nil {
		winner, loser = loser, winner
	}
	if winner.err != nil || winner.rev.Version == ticket.Version || loser.err != ErrTicketConflict || loser.rev != (Revision{}) {
		t.Fatal("expected one committed write and one opaque conflict")
	}
	current, err := s.Read(ctx, owner, target)
	if err != nil || current != winner.rev {
		t.Fatal("lost first save")
	}
	src, err := s.TicketSource(ctx, owner, target)
	if err != nil || src.Message != message {
		t.Fatal("changed source")
	}
	identical, err := s.Edit(ctx, owner, target, current.Body, current.Version)
	if err != nil || identical.Body != current.Body || identical.Version == current.Version {
		t.Fatal("identical save reused version", err)
	}
	checkOutcome(t, s.ChangeRole(ctx, owner, a, guest, hosted.Viewer), nil)
	if rev, err := s.Edit(ctx, member, target, "stale", ticket.Version); err != hosted.ErrDenied || rev != (Revision{}) {
		t.Fatal("viewer received conflict")
	}
}
