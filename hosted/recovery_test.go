package hosteddb

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/workngn/workngn-next/internal/hosted"
)

// This verifier is confined to restore tests. It models two issuers that
// independently assign the same subject to different people.
func otherIssuerSession(t *testing.T, issuer Issuer) Session {
	t.Helper()
	issuer.Verify = func(_ context.Context, proof string) (Subject, error) {
		if proof != "alternate" {
			return Subject{}, hosted.ErrDenied
		}
		return Subject{"other.provider", "first"}, nil
	}
	return signedIn(t, issuer, "alternate")
}

// The synthetic recovery roster names one current owner by the exact verified
// issuer and subject. No membership rows come from the backup.
func restoreOwner(t *testing.T, db *pgxpool.Pool, workspace string, owner Subject) {
	t.Helper()
	tag, err := db.Exec(t.Context(), `
 INSERT INTO hosted.memberships (workspace_id,user_id,role,active)
 SELECT $1,user_id,'owner',true FROM hosted.identities
 WHERE issuer=$2 AND subject=$3`, workspace, owner.Issuer, owner.ID)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal("expected exactly one verified owner", err)
	}
}
