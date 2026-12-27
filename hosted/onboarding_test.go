package hosteddb

import (
	"testing"

	"github.com/workngn/workngn-next/internal/hosted"
)

func TestOnboard(t *testing.T) {
	ctx := t.Context()
	dir, _, admin, runtime := stagingDB(t)
	identity := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	store := Store{DB: runtime}
	first := signedIn(t, identity, "first")
	second := signedIn(t, identity, "second")
	if _, err := store.CreateWorkspace(ctx, first, "   "); err != hosted.ErrDenied {
		t.Fatal("empty name")
	}
	a, err := store.CreateWorkspace(ctx, first, "Example")
	if err != nil || a == "" {
		t.Fatal(err)
	}
	b, err := store.CreateWorkspace(ctx, second, "Example")
	if err != nil || a == b {
		t.Fatal("workspace identifier collision", err)
	}
	target := hosted.Target{WorkspaceID: a, TicketID: "WNG-1"}
	if err := store.Create(ctx, first, target, "hello"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Read(ctx, second, target); err != hosted.ErrDenied {
		t.Fatal("shared name granted access", err)
	}
	if err := store.SignOut(ctx, first); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateWorkspace(ctx, first, "Revoked"); err != hosted.ErrDenied {
		t.Fatal("revoked session onboarded", err)
	}
	var owners, spaces int
	if err := admin.QueryRow(ctx, `SELECT (SELECT count(*) FROM hosted.workspaces),count(*) FROM hosted.memberships WHERE active AND role='owner'`).Scan(&spaces, &owners); err != nil || spaces != 2 || owners != 2 {
		t.Fatal("orphaned onboarding", err)
	}
}
