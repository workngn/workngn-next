//go:build teamsmoke

package hosteddb

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"testing"
)

func TestTeamBrowserWalkthrough(t *testing.T) {
	t.Run("Closure", func(t *testing.T) { teamBrowserWalkthrough(t, "testdata/team-closure.cjs", false) })
	t.Run("Ownership", func(t *testing.T) { teamBrowserWalkthrough(t, "testdata/team-ownership.cjs", false) })
	t.Run("Simulation", func(t *testing.T) { teamBrowserWalkthrough(t, "testdata/team-simulation.cjs", false) })
	t.Run("Invitations", func(t *testing.T) { teamBrowserWalkthrough(t, "testdata/team-invites.cjs", true) })
	t.Run("Mentions", func(t *testing.T) { teamBrowserWalkthrough(t, "testdata/team-mentions.cjs", false) })
	t.Run("Reactions", func(t *testing.T) { teamBrowserWalkthrough(t, "testdata/team-reactions.cjs", false) })
	t.Run("Links", func(t *testing.T) { teamBrowserWalkthrough(t, "testdata/team-links.cjs", false) })
	t.Run("Channels", func(t *testing.T) { teamBrowserWalkthrough(t, "testdata/team-windows.cjs", true) })
	t.Run("Search", func(t *testing.T) { teamBrowserWalkthrough(t, "testdata/team-search.cjs", true) })
	t.Run("Direct", func(t *testing.T) { teamBrowserWalkthrough(t, "testdata/team-direct.cjs", false) })
}

func teamBrowserWalkthrough(t *testing.T, script string, twoSeats bool) {
	dir, _, config, runtime := stagingDB(t)
	// Synthetic plan for this disposable walkthrough only.
	if twoSeats {
		executeSQL(t, config, `ALTER TABLE hosted.workspaces
 ALTER COLUMN plan_name SET DEFAULT 'Example', ALTER COLUMN seat_limit SET DEFAULT 2`)
	}
	if script == "testdata/team-simulation.cjs" {
		executeSQL(t, config, subscriptionFixture)
		issuer := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
		owner := signedIn(t, issuer, "first")
		guest := signedIn(t, issuer, "second")
		store := Store{DB: runtime}
		space, err := store.CreateWorkspace(t.Context(), owner, "Studio")
		checkOutcome(t, err, nil)
		role, err := store.Invite(t.Context(), owner, space, Subject{"test.provider", "second"}, "member")
		checkOutcome(t, err, nil)
		checkOutcome(t, store.AcceptInvite(t.Context(), guest, space, role), nil)
		fixtureEvent{space, "e1", 1, "paid", "i1", "Test 8"}.expect(t, config, "applied")
		fixtureEvent{space, "e2", 2, "failed", "i2", "Test 3"}.expect(t, config, "applied")
		fixtureEvent{space, "e3", 3, "cancelled", "", ""}.expect(t, config, "applied")
	}
	s := httptest.NewUnstartedServer(nil)
	host := s.Listener.Addr().String()
	mux := http.NewServeMux()
	mux.Handle("/api/", API{
		Gate:   Gate{Host: host},
		Issuer: Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify},
		Store:  Store{DB: runtime},
	})
	mux.Handle("/team/", TeamBrowser(host, "export default async function(){ return window.testSubject; }"))
	s.Config.Handler = mux
	s.StartTLS()
	t.Cleanup(s.Close)
	cmd := exec.CommandContext(t.Context(), "node", script, s.URL+"/team/")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("team walkthrough: %v\n%s", err, out)
	}
}
