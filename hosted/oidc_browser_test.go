//go:build teamsmoke

package hosteddb

import (
	"bufio"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"os/exec"
	"testing"
)

// Control expiry and revocation through the test process only. No HTTP
// endpoint or operator credential can perform these test actions.
func TestOIDCBrowser(t *testing.T) {
	_, provider, db := oidcServer(t)
	exerciseOIDCBrowser(t, provider, db)
}

func exerciseOIDCBrowser(t *testing.T, provider *providerFixture, db *pgxpool.Pool) {
	cmd := exec.CommandContext(t.Context(), "node", "testdata/oidc.cjs", provider.origin, provider.server.URL)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	var phase string
	for lines := bufio.NewScanner(out); lines.Scan(); {
		phase = lines.Text()
		var change string
		switch phase {
		case "expire":
			change = "expires_at=clock_timestamp()-interval '1 minute'"
		case "revoke":
			change = "active=false"
		case "complete":
			continue
		default:
			in.Close()
			continue
		}
		tag, err := db.Exec(t.Context(), "UPDATE hosted.sessions SET "+change+" WHERE active AND expires_at>clock_timestamp() AND user_id=(SELECT user_id FROM hosted.identities WHERE issuer=$1 AND subject='first')", provider.server.URL)
		if err != nil || tag.RowsAffected() != 1 {
			in.Close()
			t.Error("wrong number of current sessions")
			continue
		}
		fmt.Fprintln(in, "done")
	}
	if err = cmd.Wait(); err != nil || phase != "complete" {
		t.Fatalf("staging browser failed at %q", phase)
	}
}
