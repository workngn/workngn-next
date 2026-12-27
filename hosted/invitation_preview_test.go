package hosteddb

import (
	"context"
	"testing"

	"github.com/workngn/workngn-next/internal/hosted"
)

func TestInvitationPreview(t *testing.T) {
	ctx := t.Context()
	dir, _, admin, runtime := stagingDB(t)
	store := Store{DB: runtime}
	issuer := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	owner := signedIn(t, issuer, "first")
	guest := signedIn(t, issuer, "second")
	other := issuer
	other.Verify = func(context.Context, string) (Subject, error) { return Subject{"other.provider", "second"}, nil }
	unrelated := signedIn(t, other, "second")
	name := `Planning "Q&A" · 春`
	workspace, err := store.CreateWorkspace(ctx, owner, name)
	checkOutcome(t, err, nil)
	invite := func(role hosted.Role) string {
		t.Helper()
		id, err := store.Invite(ctx, owner, workspace, Subject{"test.provider", "second"}, role)
		checkOutcome(t, err, nil)
		return id
	}
	denied := func(actor Session, space, id string) {
		t.Helper()
		detail, err := store.PreviewInvite(ctx, actor, space, id)
		if err != hosted.ErrDenied || detail != (InvitationPreview{}) {
			t.Fatal("inaccessible invitation disclosed")
		}
	}
	id := invite(hosted.Viewer)
	denied(owner, workspace, id)
	denied(unrelated, workspace, id)
	denied(guest, "other", id)
	denied(Session{}, workspace, id)
	detail, err := store.PreviewInvite(ctx, guest, workspace, id)
	checkOutcome(t, err, nil)
	if detail.Name != name || detail.Role != hosted.Viewer {
		t.Fatal("wrong invitation details")
	}
	executeSQL(t, admin, "UPDATE hosted.invitations SET expires_at=clock_timestamp() WHERE status='pending'")
	denied(guest, workspace, id)
	checkOutcome(t, store.AcceptInvite(ctx, guest, workspace, id), hosted.ErrDenied)
	id = invite(hosted.Member)
	checkOutcome(t, store.SignOut(ctx, guest), nil)
	denied(guest, workspace, id)
	guest = signedIn(t, issuer, "second")
	executeSQL(t, admin, "UPDATE hosted.memberships SET active=false WHERE role='owner'")
	denied(guest, workspace, id)
}

func TestHTTPSInvitationPreview(t *testing.T) {
	server := newHTTPSFixture(t)
	owner := signedClient(t, server, "first")
	member := signedClient(t, server, "second")
	type args = map[string]string
	space := owner.post(t, "/api/workspaces/create", args{"name": "Actual name"}, 200)["workspaceID"].(string)
	invite := func(role string) args {
		t.Helper()
		id := owner.post(t, "/api/invites/create", args{
			"workspaceID": space, "role": role, "recipientIssuer": "test.provider", "recipientID": "second",
		}, 200)["inviteID"].(string)
		return args{"workspaceID": space, "inviteID": id}
	}
	const read = "/api/invites/read"
	first := invite("viewer")
	owner.post(t, read, first, 403)
	member.post(t, read, args{"workspaceID": space, "inviteID": first["inviteID"], "role": "owner"}, 400)
	if got := member.post(t, read, first, 200); len(got) != 2 || got["role"] != "viewer" || got["name"] != "Actual name" {
		t.Fatal("preview scope")
	}
	second := invite("member")
	member.post(t, read, first, 403)
	member.post(t, "/api/invites/accept", first, 403)
	if member.post(t, read, second, 200)["role"] != "member" {
		t.Fatal("wrong replacement role")
	}
	owner.post(t, "/api/invites/revoke", second, 200)
	member.post(t, read, second, 403)
	member.post(t, "/api/invites/accept", second, 403)
	third := invite("viewer")
	member.post(t, read, third, 200)
	member.post(t, "/api/invites/accept", third, 200)
	member.post(t, read, third, 403)
}
