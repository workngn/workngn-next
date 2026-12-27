package hosteddb

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/workngn/workngn-next/internal/hosted"
)

func TestInvitationRequestAPI(t *testing.T) {
	server := newHTTPSFixture(t)
	owner := signedClient(t, server, "first")
	guest := signedClient(t, server, "second")
	type input map[string]string
	createSpace := func() string {
		return owner.post(t, "/api/workspaces/create", input{"name": "Team"}, 200)["workspaceID"].(string)
	}
	a, b := createSpace(), createSpace()
	const endpoint = "/api/invite-requests/"
	create := func() input {
		data := guest.post(t, endpoint+"create", input{"workspaceID": a}, 200)
		if len(data) != 3 || len(data["code"].(string)) != 43 {
			t.Fatal("unexpected request fields")
		}
		expires, err := time.Parse(time.RFC3339Nano, data["expiresAt"].(string))
		if err != nil || time.Until(expires) > 15*time.Minute || time.Until(expires) <= 0 {
			t.Fatal("invalid expiry")
		}
		return input{"workspaceID": a, "code": data["code"].(string), "confirmation": data["confirmation"].(string), "role": "member"}
	}
	key := func(x input) input { return input{"workspaceID": x["workspaceID"], "code": x["code"]} }
	previous := create()
	x := create()
	if previous["code"] == x["code"] || previous["confirmation"] == x["confirmation"] {
		t.Fatal("request not rotated")
	}
	owner.post(t, endpoint+"read", key(previous), 403)
	owner.post(t, endpoint+"confirm", previous, 403)
	guest.post(t, endpoint+"read", key(x), 403)
	guest.post(t, endpoint+"confirm", x, 403)
	owner.post(t, endpoint+"revoke", key(x), 403)
	preview := owner.post(t, endpoint+"read", key(x), 200)
	if len(preview) != 2 || preview["confirmation"] != x["confirmation"] || preview["expiresAt"] == nil {
		t.Fatal("unexpected preview")
	}
	x["workspaceID"] = b
	owner.post(t, endpoint+"read", key(x), 403)
	owner.post(t, endpoint+"confirm", x, 403)
	x["workspaceID"] = a
	x["role"] = "owner"
	owner.post(t, endpoint+"confirm", x, 400)
	x["role"] = "member"
	x["confirmation"] = previous["confirmation"]
	owner.post(t, endpoint+"confirm", x, 403)
	guest.post(t, endpoint+"revoke", key(x), 200)
	owner.post(t, endpoint+"read", key(x), 403)
	x = create()
	owner.post(t, endpoint+"read", key(x), 200)
	id := owner.post(t, endpoint+"confirm", x, 200)["inviteID"].(string)
	owner.post(t, endpoint+"confirm", x, 403)
	owner.post(t, endpoint+"read", key(x), 403)
	if len(guest.post(t, "/api/workspaces/list", input{}, 200)["workspaces"].([]any)) != 0 {
		t.Fatal("request granted membership")
	}
	join := input{"workspaceID": a, "inviteID": id}
	owner.post(t, "/api/invites/accept", join, 403)
	guest.post(t, "/api/invites/read", join, 200)
	owner.post(t, "/api/invites/revoke", join, 200)
	guest.post(t, "/api/invites/accept", join, 403)
	x = create()
	x["role"] = "viewer"
	join["inviteID"] = owner.post(t, endpoint+"confirm", x, 200)["inviteID"].(string)
	if guest.post(t, "/api/invites/read", join, 200)["role"] != "viewer" {
		t.Fatal("wrong role")
	}
	guest.post(t, "/api/invites/accept", join, 200)
	guest.post(t, "/api/invites/accept", join, 403)
	guest.post(t, "/api/channels/create", input{"workspaceID": a, "name": "not allowed"}, 403)
	guest.post(t, endpoint+"create", input{"workspaceID": a, "recipientID": "other"}, 400)
	owner.post(t, endpoint+"read", input{"workspaceID": a, "code": strings.Repeat("?", 43)}, 400)
}

func TestInvitationRequestLifecycle(t *testing.T) {
	ctx := t.Context()
	dir, _, db, app := stagingDB(t)
	i := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	s := Store{DB: app}
	owner := signedIn(t, i, "first")
	guest := signedIn(t, i, "second")
	other := i
	other.Verify = func(context.Context, string) (Subject, error) { return Subject{"other.provider", "second"}, nil }
	different := signedIn(t, other, "second")
	space, err := s.CreateWorkspace(ctx, owner, "Team")
	checkOutcome(t, err, nil)
	request := func() InviteRequest {
		r, err := s.RequestInvite(ctx, guest, space)
		checkOutcome(t, err, nil)
		return r
	}
	confirm := func(r InviteRequest) (string, error) {
		return s.ConfirmRequest(ctx, owner, space, r.Code, r.Confirmation, hosted.Member)
	}
	r := request()
	var stored bool
	if err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM hosted.invite_requests WHERE code_digest=$1)", codeDigest(r.Code)).Scan(&stored); err != nil || !stored {
		t.Fatal("expected digest only")
	}
	if _, err := app.Exec(ctx, "SELECT * FROM hosted.invite_requests"); err == nil {
		t.Fatal("request records exposed")
	}
	executeSQL(t, db, "UPDATE hosted.invite_requests SET expires_at=now()-interval '1 minute'")
	_, err = s.ReadRequest(ctx, owner, space, r.Code)
	checkOutcome(t, err, hosted.ErrDenied)
	_, err = confirm(r)
	checkOutcome(t, err, hosted.ErrDenied)
	r = request()
	checkOutcome(t, s.SignOut(ctx, guest), nil)
	_, err = confirm(r)
	checkOutcome(t, err, hosted.ErrDenied)
	guest = signedIn(t, i, "second")
	r = request()
	start := make(chan struct{})
	type outcome struct {
		id  string
		err error
	}
	done := make(chan outcome, 2)
	for range 2 {
		go func() { <-start; id, err := confirm(r); done <- outcome{id, err} }()
	}
	close(start)
	good, bad := <-done, <-done
	if good.err != nil {
		good, bad = bad, good
	}
	checkOutcome(t, good.err, nil)
	checkOutcome(t, bad.err, hosted.ErrDenied)
	checkOutcome(t, s.AcceptInvite(ctx, different, space, good.id), hosted.ErrDenied)
	configurePlan(t, db, space, "Full", 1)
	checkOutcome(t, s.AcceptInvite(ctx, guest, space, good.id), hosted.ErrDenied)
	configurePlan(t, db, space, "More", 2)
	checkOutcome(t, s.AcceptInvite(ctx, guest, space, good.id), nil)
	checkOutcome(t, s.RemoveMember(ctx, owner, space, Subject{"test.provider", "second"}), nil)
	r = request()
	_, err = s.ReadRequest(ctx, owner, space, r.Code)
	checkOutcome(t, err, nil)
	blocked(t, db, nil, "UPDATE hosted.memberships SET active=false WHERE role='owner'", func() error {
		_, err := confirm(r)
		return err
	})
}
