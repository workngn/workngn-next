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
