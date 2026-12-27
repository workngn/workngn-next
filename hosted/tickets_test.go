package hosteddb

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/workngn/workngn-next/internal/hosted"
)

func executeSQL(t *testing.T, p *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := p.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}

func TestPostgres(t *testing.T) {
	dir, admin, original, runtime := stagingDB(t)
	executeSQL(t, original, `
 INSERT INTO hosted.users VALUES ('alice'), ('bob'), ('retired');
 INSERT INTO hosted.workspaces VALUES ('a'), ('b');
 INSERT INTO hosted.memberships VALUES ('a','alice','member',true),('b','bob','owner',true),('a','retired','member',true);
 INSERT INTO hosted.identities VALUES ('test.provider','former','retired');
 INSERT INTO hosted.invitations (workspace_id,id,issuer,subject,role,invited_by)
 VALUES ('b','before-backup','test.provider','former','member','bob');
 INSERT INTO hosted.sessions VALUES ('prior','alice',now()+interval '1 hour',true);
 `)
	a := hosted.Target{WorkspaceID: "a", TicketID: "WNG-1"}
	if err := (Store{DB: runtime}).Create(t.Context(), Session{"prior"}, a, "persisted"); err != nil {
		t.Fatal(err)
	}
	dump := filepath.Join(dir, "private.dump")
	tool(t, "pg_dump", "-h", dir, "-U", "fixture", "-Fc", "--exclude-table-data=hosted.sessions", "--exclude-table-data=hosted.memberships", "--exclude-table-data=hosted.invitations", "--exclude-table-data=hosted.invite_requests", "--exclude-table-data=hosted.ownership_offers", "-f", dump, "staging")
	executeSQL(t, original, "UPDATE hosted.memberships SET active=false WHERE user_id='retired'; UPDATE hosted.invitations SET status='revoked'")
	t.Run("staging", func(t *testing.T) { exercise(t, original, runtime) })
	executeSQL(t, admin, "CREATE DATABASE restored OWNER migrator")
	tool(t, "pg_restore", "-h", dir, "-U", "migrator", "--exit-on-error", "-d", "restored", dump)
	restored := pool(t, dir, "restored", "migrator")
	app := pool(t, dir, "restored", "app")
	if _, err := (Store{DB: app}).Read(t.Context(), Session{"prior"}, a); err != hosted.ErrDenied {
		t.Fatal("restored session remained active", err)
	}
	// Do not restore any access from stale membership rows. An independent
	// authority must reconcile current membership before tickets become visible.
	executeSQL(t, restored, `INSERT INTO hosted.sessions VALUES ('fresh','alice',now()+interval '1 hour',true)`)
	if _, err := (Store{DB: app}).Read(t.Context(), Session{"fresh"}, a); err != hosted.ErrDenied {
		t.Fatal("stale membership granted access", err)
	}
	executeSQL(t, restored, `INSERT INTO hosted.memberships VALUES ('a','alice','member',true),('b','bob','owner',true)`)
	executeSQL(t, restored, `INSERT INTO hosted.sessions VALUES ('reverified','retired',now()+interval '1 hour',true)`)
	if _, err := (Store{DB: app}).Read(t.Context(), Session{"reverified"}, a); err != hosted.ErrDenied {
		t.Fatal("revoked membership returned after reconciliation", err)
	}
	if err := (Store{DB: app}).AcceptInvite(t.Context(), Session{"reverified"}, "b", "before-backup"); err != hosted.ErrDenied {
		t.Fatal("invitation revived during recovery", err)
	}
	t.Run("restored", func(t *testing.T) { exercise(t, restored, app) })
}

func exercise(t *testing.T, p, app *pgxpool.Pool) {
	ctx := t.Context()
	executeSQL(t, p, `INSERT INTO hosted.sessions VALUES
 ('one','alice',now()+interval '1 hour',true),
 ('two','bob',now()+interval '1 hour',true),
 ('expired','alice',now()-interval '1 hour',true)`)
	s := Store{DB: app}
	a := hosted.Target{WorkspaceID: "a", TicketID: "WNG-1"}
	b := hosted.Target{WorkspaceID: "b", TicketID: "WNG-1"}
	read := func(ref string, target hosted.Target, want string, expected error) {
		t.Helper()
		got, err := s.Read(ctx, Session{ref}, target)
		if got.Body != want || !errors.Is(err, expected) {
			t.Fatalf("unexpected ticket or error %v", err)
		}
	}
	read("one", a, "persisted", nil)
	if err := s.Create(ctx, Session{"one"}, a, "duplicate"); err != hosted.ErrUnavailable {
		t.Fatal("duplicate accepted", err)
	}
	read("one", a, "persisted", nil)
	read("expired", a, "", hosted.ErrDenied)
	read("alice", a, "", hosted.ErrDenied)
	read("two", b, "", hosted.ErrDenied)
	read("two", a, "", hosted.ErrDenied)
	if err := s.Create(ctx, Session{"one"}, b, "forbidden"); err != hosted.ErrDenied {
		t.Fatal("cross-workspace create", err)
	}
	if err := s.Create(ctx, Session{"two"}, b, "other"); err != nil {
		t.Fatal(err)
	}
	initial, err := s.Read(ctx, Session{"one"}, a)
	checkOutcome(t, err, nil)
	if _, err := s.Edit(ctx, Session{"one"}, b, "forbidden", initial.Version); err != hosted.ErrDenied {
		t.Fatal("cross-workspace update", err)
	}
	read("two", b, "other", nil)

	// Independent authorized reads and writes use the same display number.
	done := make(chan error, 12)
	for i := range 6 {
		go func() {
			if _, err := s.Edit(ctx, Session{"one"}, a, fmt.Sprintf("revision %d", i), initial.Version); err != nil {
				done <- err
				return
			}
			got, err := s.Read(ctx, Session{"two"}, b)
			if err == nil && got.Body != "other" {
				err = errors.New("ticket crossed tenant boundary")
			}
			done <- err
		}()
		go func() { _, err := s.Read(ctx, Session{"one"}, a); done <- err }()
	}
	conflicts := 0
	for range 12 {
		if err := <-done; err == ErrTicketConflict {
			conflicts++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if conflicts != 5 {
		t.Fatal("expected exactly one edit to succeed")
	}

	// A deferred constraint that fails at commit must roll back both writes.
	executeSQL(t, p, `CREATE FUNCTION hosted.reject_write() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, pg_temp AS $$
 BEGIN
 UPDATE hosted.memberships SET active=false WHERE workspace_id=NEW.workspace_id;
 RAISE EXCEPTION 'rejected';
 END $$;
 CREATE CONSTRAINT TRIGGER reject AFTER UPDATE ON hosted.tickets
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION hosted.reject_write();`)
	before, err := s.Read(ctx, Session{"one"}, a)
	if err != nil || before.Body == "persisted" {
		t.Fatal("missing committed edit", err)
	}
	if _, err := s.Edit(ctx, Session{"one"}, a, "fail", before.Version); err != hosted.ErrUnavailable {
		t.Fatal("unexpected write outcome", err)
	}
	if after, err := s.Read(ctx, Session{"one"}, a); err != nil || after != before {
		t.Fatal("commit failure changed body or version", err)
	}
	executeSQL(t, p, "DROP TRIGGER reject ON hosted.tickets")

	blocked(t, p, nil, "UPDATE hosted.memberships SET role='viewer' WHERE user_id='alice'", func() error {
		_, err := s.Edit(ctx, Session{"one"}, a, "denied", initial.Version)
		return err
	})
	read("one", a, before.Body, nil)
	if err := s.Create(ctx, Session{"one"}, hosted.Target{WorkspaceID: "a", TicketID: "WNG-2"}, "viewer"); err != hosted.ErrDenied {
		t.Fatal("viewer created ticket", err)
	}
	executeSQL(t, p, "UPDATE hosted.memberships SET active=false WHERE user_id='alice'")
	read("one", a, "", hosted.ErrDenied)
	blocked(t, p, nil, "UPDATE hosted.sessions SET active=false WHERE id='two'", func() error { _, err := s.Read(ctx, Session{"two"}, b); return err })
	read("two", b, "", hosted.ErrDenied)
}

// Keep a revocation in flight until the request is waiting for the same row.
func blocked(t *testing.T, p *pgxpool.Pool, beforeRelease func(pgx.Tx), change string, request func() error) {
	t.Helper()
	ctx := t.Context()
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, change); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- request() }()
	until := time.Now().Add(5 * time.Second)
	for {
		var waiting bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_locks WHERE NOT granted AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case e := <-done:
			t.Fatal("request bypassed pending revocation", e)
		default:
		}
		if time.Now().After(until) {
			t.Fatal("request never waited for revocation")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if beforeRelease != nil {
		beforeRelease(tx)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != hosted.ErrDenied {
		t.Fatal("revocation ignored", err)
	}
}

// Revoke while the request waits, then restore the role before releasing the
// lock. Only expiry should prevent the edit after the lock is released.
func TestSessionExpiresDuringMembershipChange(t *testing.T) {
	ctx := t.Context()
	_, _, admin, app := stagingDB(t)
	executeSQL(t, admin, `INSERT INTO hosted.users VALUES ('alice');
 INSERT INTO hosted.workspaces VALUES ('a');
 INSERT INTO hosted.memberships VALUES ('a','alice','member',true);
 INSERT INTO hosted.tickets VALUES ('a','one','before');
 INSERT INTO hosted.sessions VALUES ('short','alice',clock_timestamp()+interval '2 seconds',true)`)
	s := Store{DB: app}
	target := hosted.Target{WorkspaceID: "a", TicketID: "one"}
	before, err := s.Read(ctx, Session{"short"}, target)
	checkOutcome(t, err, nil)
	blocked(t, admin, func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, `SELECT pg_sleep_until(expires_at + interval '50 milliseconds') FROM hosted.sessions WHERE id='short';
 UPDATE hosted.memberships SET active=true WHERE user_id='alice'`); err != nil {
			t.Fatal(err)
		}
	}, "UPDATE hosted.memberships SET active=false WHERE user_id='alice'", func() error {
		_, err := s.Edit(ctx, Session{"short"}, target, "after", before.Version)
		return err
	})
	var body string
	if err := admin.QueryRow(ctx, "SELECT body FROM hosted.tickets WHERE workspace_id='a' AND id='one'").Scan(&body); err != nil || body != "before" {
		t.Fatal("expired write persisted", err)
	}
}
