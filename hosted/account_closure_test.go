package hosteddb

import (
	"context"
	"testing"

	"github.com/workngn/workngn-next/internal/hosted"
)

func TestAccountClosure(t *testing.T) {
	ctx := t.Context()
	dir, _, admin, runtime := stagingDB(t)
	issuer := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	s := Store{DB: runtime}
	a, b, b2 := signedIn(t, issuer, "first"), signedIn(t, issuer, "second"), signedIn(t, issuer, "second")
	review := func(session Session) ClosureReview {
		t.Helper()
		v, err := s.PrepareClosure(ctx, session)
		checkOutcome(t, err, nil)
		return v
	}
	space, err := s.CreateWorkspace(ctx, a, "Keep this")
	checkOutcome(t, err, nil)
	v := review(a)
	if v.Confirmation != "" || len(v.Blocking) != 1 || v.Blocking[0].ID != space {
		t.Fatal("sole owner not protected")
	}
	guest := Subject{"test.provider", "second"}
	invite, err := s.Invite(ctx, a, space, guest, hosted.Member)
	checkOutcome(t, err, nil)
	pending := review(b)
	checkOutcome(t, s.AcceptInvite(ctx, b, space, invite), nil)
	checkOutcome(t, s.CloseAccount(ctx, b, pending.Confirmation), ErrClosureChanged)
	checkOutcome(t, s.CloseAccount(ctx, b, pending.Confirmation), hosted.ErrDenied)
	ticket := hosted.Target{WorkspaceID: space, TicketID: "WNG-1"}
	checkOutcome(t, s.Create(ctx, b, ticket, "shared work"), nil)
	v = review(b)
	if v.Memberships != 1 || len(v.Blocking) != 0 || !validUUID.MatchString(v.Confirmation) {
		t.Fatal("bad scope")
	}
	checkOutcome(t, s.CloseAccount(ctx, b2, v.Confirmation), hosted.ErrDenied)
	executeSQL(t, admin, "UPDATE hosted.sessions SET close_before=clock_timestamp()")
	checkOutcome(t, s.CloseAccount(ctx, b, v.Confirmation), hosted.ErrDenied)
	v = review(b)
	checkOutcome(t, s.ChangeRole(ctx, a, space, guest, hosted.Owner), nil)
	checkOutcome(t, s.CloseAccount(ctx, b, v.Confirmation), ErrClosureChanged)
	v = review(b)
	checkOutcome(t, s.ChangeRole(ctx, a, space, Subject{"test.provider", "first"}, hosted.Member), nil)
	checkOutcome(t, s.CloseAccount(ctx, b, v.Confirmation), ErrClosureChanged)
	checkOutcome(t, s.ChangeRole(ctx, b, space, Subject{"test.provider", "first"}, hosted.Owner), nil)
	checkOutcome(t, s.CloseAccount(ctx, b, review(b).Confirmation), nil)
	for _, sess := range []Session{b, b2} {
		_, err = s.Workspaces(ctx, sess)
		checkOutcome(t, err, hosted.ErrDenied)
	}
	_, _, err = issuer.SignIn(ctx, "second")
	checkOutcome(t, err, hosted.ErrDenied)
	revision, err := s.Read(ctx, a, ticket)
	if err != nil || revision.Body != "shared work" {
		t.Fatal("shared work lost")
	}
	issuer.Verify = func(context.Context, string) (Subject, error) { return Subject{"other.provider", "second"}, nil }
	signedIn(t, issuer, "second")
}

func TestAccountClosureCompetingOwners(t *testing.T) {
	ctx := t.Context()
	dir, _, _, runtime := stagingDB(t)
	issuer := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	s := Store{DB: runtime}
	a, b := signedIn(t, issuer, "first"), signedIn(t, issuer, "second")
	space, err := s.CreateWorkspace(ctx, a, "Keep this")
	checkOutcome(t, err, nil)
	guest := Subject{"test.provider", "second"}
	invite, err := s.Invite(ctx, a, space, guest, hosted.Member)
	checkOutcome(t, err, nil)
	checkOutcome(t, s.AcceptInvite(ctx, b, space, invite), nil)
	checkOutcome(t, s.ChangeRole(ctx, a, space, guest, hosted.Owner), nil)
	start := make(chan struct{})
	done := make(chan error, 2)
	for _, actor := range []Session{a, b} {
		v, err := s.PrepareClosure(ctx, actor)
		checkOutcome(t, err, nil)
		go func() { <-start; done <- s.CloseAccount(ctx, actor, v.Confirmation) }()
	}
	close(start)
	one, two := <-done, <-done
	if one == nil {
		one, two = two, one
	}
	if one != ErrClosureChanged || two != nil {
		t.Fatalf("expected one remaining owner: %v %v", one, two)
	}
}

func TestAccountClosureSessionsAndDMs(t *testing.T) {
	server := newHTTPSFixture(t)
	owner := signedClient(t, server, "first")
	guest := signedClient(t, server, "second")
	other := signedClient(t, server, "second")
	type input map[string]string
	var histories []input
	for range 2 {
		space := owner.post(t, "/api/workspaces/create", input{"name": "Team"}, 200)["workspaceID"].(string)
		id := owner.post(t, "/api/invites/create", input{"workspaceID": space, "recipientIssuer": "test.provider", "recipientID": "second", "role": "member"}, 200)["inviteID"].(string)
		guest.post(t, "/api/invites/accept", input{"workspaceID": space, "inviteID": id}, 200)
		page := input{"workspaceID": space, "after": "", "limit": "100"}
		for _, raw := range guest.post(t, "/api/members/directory", page, 200)["members"].([]any) {
			m := raw.(map[string]any)
			if m["self"] != true {
				continue
			}
			conversation := owner.post(t, "/api/direct/open", input{"workspaceID": space, "memberID": m["id"].(string)}, 200)["id"].(string)
			guest.post(t, "/api/direct/send", input{"workspaceID": space, "conversationID": conversation, "body": "Retained"}, 200)
			page["conversationID"] = conversation
			histories = append(histories, page)
		}
	}
	review := guest.post(t, "/api/account/review", input{}, 200)
	if len(histories) != 2 || review["memberships"] != float64(2) {
		t.Fatal("incomplete scope")
	}
	data := input{"confirmation": review["confirmation"].(string), "phrase": "CLOSE"}
	guest.post(t, "/api/account/close", data, 200)
	guest.post(t, "/api/account/close", data, 403)
	other.post(t, "/api/workspaces/list", input{}, 403)
	for _, page := range histories {
		owner.post(t, "/api/direct/messages", page, 403)
		delete(page, "conversationID")
		if len(owner.post(t, "/api/members/directory", page, 200)["members"].([]any)) != 1 {
			t.Fatal("retained access")
		}
	}
}

func TestAccountClosureSignInRace(t *testing.T) {
	ctx := t.Context()
	dir, _, admin, runtime := stagingDB(t)
	issuer := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	s := Store{DB: runtime}
	actor := signedIn(t, issuer, "first")
	v, err := s.PrepareClosure(ctx, actor)
	checkOutcome(t, err, nil)
	start := make(chan struct{})
	done := make(chan error, 8)
	for range cap(done) {
		go func() { <-start; _, _, err := issuer.SignIn(ctx, "first"); done <- err }()
	}
	close(start)
	checkOutcome(t, s.CloseAccount(ctx, actor, v.Confirmation), nil)
	for range cap(done) {
		if err := <-done; err != nil && err != hosted.ErrDenied {
			t.Fatal(err)
		}
	}
	var active int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM hosted.sessions WHERE active").Scan(&active); err != nil || active != 0 {
		t.Fatal("sign-in survived closure", err)
	}
}
