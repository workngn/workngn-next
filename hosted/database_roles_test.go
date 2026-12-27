package hosteddb

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func stagingDB(t *testing.T) (dir string, admin, migration, runtime *pgxpool.Pool) {
	t.Helper()
	dir, admin, migration, runtime = emptyStagingDB(t)
	if err := Migrate(t.Context(), migration); err != nil {
		t.Fatal(err)
	}
	return
}

// A restore needs a fresh database and roles, without an initialized schema.
func emptyStagingDB(t *testing.T) (dir string, admin, migration, runtime *pgxpool.Pool) {
	t.Helper()
	dir = cluster(t)
	admin = pool(t, dir, "postgres", "fixture")
	executeSQL(t, admin, `
 CREATE ROLE migrator LOGIN;
 CREATE ROLE workngn_runtime NOLOGIN;
 CREATE ROLE workngn_identity NOLOGIN;
 CREATE ROLE app LOGIN IN ROLE workngn_runtime;
 CREATE ROLE auth LOGIN IN ROLE workngn_identity;`)
	executeSQL(t, admin, "CREATE DATABASE staging OWNER migrator")
	migration = pool(t, dir, "staging", "migrator")
	runtime = pool(t, dir, "staging", "app")
	return
}

func TestRestrictedRole(t *testing.T) {
	dir, _, admin, runtime := stagingDB(t)
	ctx := t.Context()
	executeSQL(t, admin, `
 INSERT INTO hosted.users VALUES ('alice');
 INSERT INTO hosted.workspaces VALUES ('a'), ('b');
 INSERT INTO hosted.memberships VALUES ('a','alice','viewer',true);
 INSERT INTO hosted.sessions VALUES ('fixture','alice',now()+interval '1 hour',true);
 INSERT INTO hosted.assignment_refs(workspace_id,user_id) VALUES ('b','alice');
 INSERT INTO hosted.channels(workspace_id,id,name,position) SELECT workspace_id,'notes','notes',1 FROM hosted.assignment_refs;
 INSERT INTO hosted.messages(workspace_id,channel_id,id,author_id,body,position)
 SELECT workspace_id,'notes','post',member_id,'Hello',1 FROM hosted.assignment_refs;
 INSERT INTO hosted.message_reactions SELECT workspace_id,'notes','post','like',member_id FROM hosted.assignment_refs;
 INSERT INTO hosted.tickets VALUES ('a','one','visible'), ('b','one','private');`)
	for _, query := range []string{
		"SELECT * FROM hosted.sessions",
		"SELECT * FROM hosted.assignment_refs",
		"INSERT INTO hosted.message_reactions DEFAULT VALUES",
		"UPDATE hosted.message_reactions SET reaction='eyes'",
		"DELETE FROM hosted.message_reactions",
		"INSERT INTO hosted.ticket_checklists DEFAULT VALUES",
		"UPDATE hosted.ticket_checklists SET result='replaced'",
		"DELETE FROM hosted.ticket_checklists",
		"INSERT INTO hosted.ticket_activity DEFAULT VALUES",
		"UPDATE hosted.ticket_activity SET changes='[]'",
		"DELETE FROM hosted.ticket_activity",
		"SELECT * FROM hosted.memberships",
		"SELECT * FROM hosted.invitations",
		"UPDATE hosted.invitations SET status='pending'",
		"SELECT hosted.lock_owner('a')",
		"UPDATE hosted.memberships SET role='owner'",
		"UPDATE hosted.sessions SET active=true",
		"UPDATE hosted.tickets SET workspace_id='a'",
		"DELETE FROM hosted.tickets",
		"SELECT hosted.issue('issuer','subject','new')",
		"SET ROLE migrator",
		"SET ROLE workngn_identity",
	} {
		if _, err := runtime.Exec(ctx, query); err == nil {
			t.Fatal("excess runtime privilege", query)
		}
	}
	auth := pool(t, dir, "staging", "auth")
	if _, err := auth.Exec(ctx, "SELECT * FROM hosted.tickets"); err == nil {
		t.Fatal("identity issuer read tickets")
	}
	tx, err := runtime.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	check := func(want int) {
		t.Helper()
		var count int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM hosted.message_reactions").Scan(&count); err != nil || count != want {
			t.Fatal("reaction row policy failed", count, err)
		}
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM hosted.ticket_activity").Scan(&count); err != nil || count != want {
			t.Fatal("activity row policy failed", count, err)
		}
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM hosted.tickets").Scan(&count); err != nil || count != want {
			t.Fatal("row policy failed", count, err)
		}
	}
	check(0)
	if _, err := tx.Exec(ctx, "SELECT set_config('workngn.session','fixture',true)"); err != nil {
		t.Fatal(err)
	}
	check(1)
	var reacted bool
	if err := tx.QueryRow(ctx, "SELECT hosted.set_reaction('a','notes','post','like',false)").Scan(&reacted); err != nil || reacted {
		t.Fatal("viewer could remove reaction", err)
	}
	if tag, err := tx.Exec(ctx, "UPDATE hosted.tickets SET body='change',status='done',priority='high',assignee_id=NULL"); err != nil || tag.RowsAffected() != 0 {
		t.Fatal("viewer changed a ticket", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := runtime.QueryRow(ctx, "SELECT count(*) FROM hosted.tickets").Scan(&count); err != nil || count != 0 {
		t.Fatal("session escaped request")
	}
}
