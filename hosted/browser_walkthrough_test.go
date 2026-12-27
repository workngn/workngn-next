//go:build teamsmoke

package hosteddb

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"testing"
)

func TestTeamBrowserWalkthrough(t *testing.T) {
	dir, _, _, runtime := stagingDB(t)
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
	cmd := exec.CommandContext(t.Context(), "node", "testdata/team-windows.cjs", s.URL+"/team/")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("team walkthrough: %v\n%s", err, out)
	}
}
