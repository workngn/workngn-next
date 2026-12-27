package hosteddb

import (
	"context"
	"testing"

	"github.com/workngn/workngn-next/internal/hosted"
)

func signedIn(t *testing.T, i Issuer, proof string) Session {
	t.Helper()
	cookie, csrf, err := i.SignIn(t.Context(), proof)
	if err != nil {
		t.Fatal(err)
	}
	session, err := (Gate{Host: "staging.invalid"}).Resolve(protectedRequest(t, cookie, csrf))
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func checkOutcome(t *testing.T, got, want error) {
	t.Helper()
	if got != want {
		t.Fatalf("operation returned %v, want %v", got, want)
	}
}

func exactlyOne(t *testing.T, first, second func() error) {
	t.Helper()
	ready := make(chan struct{})
	done := make(chan error, 2)
	for _, op := range []func() error{first, second} {
		go func() { <-ready; done <- op() }()
	}
	close(ready)
	a, b := <-done, <-done
	if a == hosted.ErrDenied && b == nil {
		return
	}
	if a == nil && b == hosted.ErrDenied {
		return
	}
	t.Fatalf("wanted one success and one denial, got %v and %v", a, b)
}

func TestInvitations(t *testing.T) {
	ctx := t.Context()
	dir, _, admin, runtime := stagingDB(t)
	identity := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	s := Store{DB: runtime}
	first := signedIn(t, identity, "first")
	owner := Subject{"test.provider", "first"}
	guest := Subject{"test.provider", "second"}
	a, err := s.CreateWorkspace(ctx, first, "A")
	checkOutcome(t, err, nil)
	target := hosted.Target{WorkspaceID: a, TicketID: "WNG-1"}
	checkOutcome(t, s.Create(ctx, first, target, "before"), nil)
	checkOutcome(t, s.RemoveMember(ctx, first, a, owner), hosted.ErrDenied)
	checkOutcome(t, s.ChangeRole(ctx, first, a, owner, hosted.Viewer), hosted.ErrDenied)
	if _, err := s.Invite(ctx, first, a, guest, hosted.Owner); err != hosted.ErrDenied {
		t.Fatal("direct owner invitation", err)
	}
	invite := func() string {
		t.Helper()
		id, err := s.Invite(ctx, first, a, guest, hosted.Viewer)
		if err != nil || id == "" {
			t.Fatal("invitation failed", err)
		}
		return id
	}
	id := invite()
	// The same subject at another verified issuer is a different identity.
	other := identity
	other.Verify = func(context.Context, string) (Subject, error) { return Subject{"other.provider", "second"}, nil }
	checkOutcome(t, s.AcceptInvite(ctx, signedIn(t, other, "second"), a, id), hosted.ErrDenied)
	second := signedIn(t, identity, "second")
	b, err := s.CreateWorkspace(ctx, second, "B")
	checkOutcome(t, err, nil)
	checkOutcome(t, s.AcceptInvite(ctx, second, b, id), hosted.ErrDenied)
	checkOutcome(t, s.RevokeInvite(ctx, second, a, id), hosted.ErrDenied)
	checkOutcome(t, s.RevokeInvite(ctx, second, b, id), hosted.ErrDenied)
	checkOutcome(t, s.AcceptInvite(ctx, first, a, id), hosted.ErrDenied)
	checkOutcome(t, s.RevokeInvite(ctx, first, a, id), nil)
	checkOutcome(t, s.AcceptInvite(ctx, second, a, id), hosted.ErrDenied)
	expired := invite()
	executeSQL(t, admin, "UPDATE hosted.invitations SET expires_at=clock_timestamp() WHERE status='pending'")
	checkOutcome(t, s.AcceptInvite(ctx, second, a, expired), hosted.ErrDenied)
	previous := invite()
	id = invite()
	checkOutcome(t, s.AcceptInvite(ctx, second, a, previous), hosted.ErrDenied)
	accept := func() error { return s.AcceptInvite(ctx, second, a, id) }
	exactlyOne(t, accept, accept)
	checkOutcome(t, accept(), hosted.ErrDenied)
	got, err := s.Read(ctx, second, target)
	if err != nil || got.Body != "before" {
		t.Fatal("viewer read", err)
	}
	_, err = s.Edit(ctx, second, target, "change", got.Version)
	checkOutcome(t, err, hosted.ErrDenied)
	checkOutcome(t, s.ChangeRole(ctx, second, a, guest, hosted.Owner), hosted.ErrDenied)
	checkOutcome(t, s.ChangeRole(ctx, first, b, guest, hosted.Member), hosted.ErrDenied)
	checkOutcome(t, s.ChangeRole(ctx, first, a, guest, hosted.Member), nil)
	_, err = s.Edit(ctx, second, target, "after", got.Version)
	checkOutcome(t, err, nil)
	if _, err := s.Invite(ctx, second, a, owner, hosted.Viewer); err != hosted.ErrDenied {
		t.Fatal("member invited", err)
	}
	checkOutcome(t, s.RemoveMember(ctx, first, a, guest), nil)
	if _, err := s.Read(ctx, second, target); err != hosted.ErrDenied {
		t.Fatal("removed user read ticket", err)
	}
	checkOutcome(t, accept(), hosted.ErrDenied)
	checkOutcome(t, s.AcceptInvite(ctx, second, a, invite()), nil)
	checkOutcome(t, s.ChangeRole(ctx, first, a, guest, hosted.Owner), nil)
	pending, err := s.Invite(ctx, second, a, Subject{"other.provider", "second"}, hosted.Member)
	checkOutcome(t, err, nil)
	checkOutcome(t, s.ChangeRole(ctx, first, a, guest, hosted.Member), nil)
	checkOutcome(t, s.ChangeRole(ctx, first, a, guest, hosted.Owner), nil)
	checkOutcome(t, s.AcceptInvite(ctx, signedIn(t, other, "second"), a, pending), hosted.ErrDenied)
	exactlyOne(t, func() error { return s.RemoveMember(ctx, first, a, owner) }, func() error { return s.ChangeRole(ctx, second, a, guest, hosted.Viewer) })
	var owners int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM hosted.memberships WHERE workspace_id=$1 AND active AND role='owner'", a).Scan(&owners); err != nil || owners != 1 {
		t.Fatal("lost the last owner", err)
	}
}
