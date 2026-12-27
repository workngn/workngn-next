package hosteddb

import (
	"context"
	"testing"

	"github.com/workngn/workngn-next/internal/hosted"
)

func TestOwnershipTransfer(t *testing.T) {
	server := newHTTPSFixture(t)
	a := signedClient(t, server, "first")
	b := signedClient(t, server, "second")
	c := signedClient(t, server, "third")
	b2 := signedClient(t, server, "second")
	type input map[string]string
	create := func(name string) string {
		return a.post(t, "/api/workspaces/create", input{"name": name}, 200)["workspaceID"].(string)
	}
	w, other := create("Team"), create("Team")
	join := func(user *apiClient, subject, role string) string {
		id := a.post(t, "/api/invites/create", input{"workspaceID": w, "recipientIssuer": "test.provider", "recipientID": subject, "role": role}, 200)["inviteID"].(string)
		user.post(t, "/api/invites/accept", input{"workspaceID": w, "inviteID": id}, 200)
		for _, entry := range user.post(t, "/api/members/directory", input{"workspaceID": w, "after": "", "limit": "100"}, 200)["members"].([]any) {
			row := entry.(map[string]any)
			if row["self"] == true {
				return row["id"].(string)
			}
		}
		t.Fatal("missing reference")
		return ""
	}
	member := join(b, "second", "member")
	viewer := join(c, "third", "viewer")
	preview := func(user *apiClient, subject, state string) string {
		t.Helper()
		result := user.post(t, "/api/ownership/review", input{"workspaceID": w, "memberID": subject}, 200)
		if result["state"] != state {
			t.Fatal("unexpected state", result["state"])
		}
		if state == "none" || state == "choose" {
			if len(result) != 1 {
				t.Fatal("private information in idle state")
			}
			return ""
		}
		if result["memberID"] != member || result["workspaceID"] != w || result["name"] != "Team" || result["ownerID"] == member || result["ownerID"] == nil || result["confirmBefore"] == nil {
			t.Fatal("wrong handoff")
		}
		return result["confirmation"].(string)
	}
	decide := func(user *apiClient, op, space, ref string, status int) {
		t.Helper()
		user.post(t, "/api/ownership/"+op, input{"workspaceID": space, "confirmation": ref}, status)
	}
	preview(a, "", "choose")
	preview(b, "", "none")
	for _, bad := range []input{{"workspaceID": w, "memberID": viewer}, {"workspaceID": other, "memberID": member}} {
		a.post(t, "/api/ownership/review", bad, 403)
	}
	b.post(t, "/api/ownership/review", input{"workspaceID": w, "memberID": member}, 403)
	offer := preview(a, member, "proposed")
	decide(a, "offer", other, offer, 403)
	decide(b, "offer", w, offer, 403)
	decide(a, "offer", w, offer, 200)
	decide(a, "offer", w, offer, 403)
	preview(c, "", "none")
	pending := preview(b, "", "incoming")
	decide(b2, "accept", w, pending, 403)
	decide(c, "accept", w, pending, 403)
	decide(a, "cancel", w, preview(a, "", "outgoing"), 200)
	decide(b, "accept", w, pending, 403)
	decide(a, "offer", w, preview(a, member, "proposed"), 200)
	decide(b, "decline", w, preview(b, "", "incoming"), 200)
	preview(a, "", "choose")
	decide(a, "offer", w, preview(a, member, "proposed"), 200)
	pending = preview(b, "", "incoming")
	b.post(t, "/api/members/name", input{"workspaceID": w, "expectedName": "", "name": "Updated"}, 200)
	decide(b, "accept", w, pending, 403)
	preview(a, "", "choose")
	decide(a, "offer", w, preview(a, member, "proposed"), 200)
	if count := len(a.post(t, "/api/account/review", input{}, 200)["blocking"].([]any)); count != 2 {
		t.Fatal("early transfer")
	}
	previous := b.post(t, "/api/account/review", input{}, 200)["confirmation"].(string)
	decide(b, "accept", w, preview(b, "", "incoming"), 200)
	b.post(t, "/api/account/close", input{"confirmation": previous, "phrase": "CLOSE"}, 409)
	if len(b.post(t, "/api/account/review", input{}, 200)["blocking"].([]any)) != 1 {
		t.Fatal("new sole owner not protected")
	}
	preview(a, "", "none")
	preview(b, "", "choose")
}

func ownershipConfirmation(t *testing.T, s Store, actor Session, space, member, state string) string {
	t.Helper()
	out, err := s.ownership(t.Context(), actor, "/api/ownership/review", map[string]string{"workspaceID": space, "memberID": member})
	review, ok := out.(ownershipDetails)
	if err != nil || !ok || review.State != state {
		t.Fatal("unexpected ownership review", err)
	}
	return review.Confirmation
}

func ownershipDecision(ctx context.Context, s Store, actor Session, space, op, confirmation string) error {
	_, err := s.ownership(ctx, actor, "/api/ownership/"+op, map[string]string{"workspaceID": space, "confirmation": confirmation})
	return err
}

func TestOwnershipExpiryRemovalAndRace(t *testing.T) {
	ctx := t.Context()
	dir, _, admin, runtime := stagingDB(t)
	issuer := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	a, b := signedIn(t, issuer, "first"), signedIn(t, issuer, "second")
	s := Store{DB: runtime}
	w, err := s.CreateWorkspace(ctx, a, "Shared")
	checkOutcome(t, err, nil)
	subject := Subject{"test.provider", "second"}
	join := func() {
		id, err := s.Invite(ctx, a, w, subject, hosted.Member)
		checkOutcome(t, err, nil)
		checkOutcome(t, s.AcceptInvite(ctx, b, w, id), nil)
	}
	join()
	members, err := s.Choices(ctx, b, w, "", 10)
	checkOutcome(t, err, nil)
	var ref string
	for _, member := range members {
		if member.Self {
			ref = member.ID
		}
	}
	propose := func() string { return ownershipConfirmation(t, s, a, w, ref, "proposed") }
	offer := func() string {
		checkOutcome(t, ownershipDecision(ctx, s, a, w, "offer", propose()), nil)
		return ownershipConfirmation(t, s, b, w, "", "incoming")
	}
	stale := propose()
	executeSQL(t, admin, "UPDATE hosted.sessions SET transfer_before=clock_timestamp()")
	checkOutcome(t, ownershipDecision(ctx, s, a, w, "offer", stale), hosted.ErrDenied)
	stale = propose()
	_, err = s.SetMemberName(ctx, b, w, "", "Renamed")
	checkOutcome(t, err, nil)
	checkOutcome(t, ownershipDecision(ctx, s, a, w, "offer", stale), hosted.ErrDenied)
	pending := offer()
	executeSQL(t, admin, "UPDATE hosted.ownership_offers SET expires_at=clock_timestamp()")
	checkOutcome(t, ownershipDecision(ctx, s, b, w, "accept", pending), hosted.ErrDenied)
	pending = offer()
	checkOutcome(t, s.RemoveMember(ctx, a, w, subject), nil)
	join()
	checkOutcome(t, ownershipDecision(ctx, s, b, w, "accept", pending), hosted.ErrDenied)
	pending = offer()
	checkOutcome(t, s.ChangeRole(ctx, a, w, subject, hosted.Viewer), nil)
	checkOutcome(t, s.ChangeRole(ctx, a, w, subject, hosted.Member), nil)
	checkOutcome(t, ownershipDecision(ctx, s, b, w, "accept", pending), hosted.ErrDenied)
	pending = offer()
	cancel := ownershipConfirmation(t, s, a, w, "", "outgoing")
	exactlyOne(t, func() error { return ownershipDecision(ctx, s, b, w, "accept", pending) }, func() error { return ownershipDecision(ctx, s, a, w, "cancel", cancel) })
	var owners int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM hosted.memberships WHERE active AND role='owner'").Scan(&owners); err != nil || owners != 1 {
		t.Fatal("owner invariant", err)
	}
}
