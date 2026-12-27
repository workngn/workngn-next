package hosteddb

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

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
	dir := cluster(t)
	admin := pool(t, dir, "postgres")
	executeSQL(t, admin, "CREATE DATABASE staging")
	original := pool(t, dir, "staging")
	if err := Migrate(t.Context(), original); err != nil {
		t.Fatal(err)
	}
	executeSQL(t, original, `
 INSERT INTO hosted.users VALUES ('alice'), ('bob');
 INSERT INTO hosted.workspaces VALUES ('a'), ('b');
 INSERT INTO hosted.memberships VALUES ('a','alice','member',true),('b','bob','owner',true);
 INSERT INTO hosted.sessions VALUES ('prior','alice',now()+interval '1 hour',true);
 `)
	a := hosted.Target{WorkspaceID: "a", TicketID: "WNG-1"}
	if err := (Store{DB: original}).Create(t.Context(), "prior", a, "persisted"); err != nil {
		t.Fatal(err)
	}
	dump := filepath.Join(dir, "private.dump")
	tool(t, "pg_dump", "-h", dir, "-U", "fixture", "-Fc", "--exclude-table-data=hosted.sessions", "-f", dump, "staging")
	t.Run("staging", func(t *testing.T) { exercise(t, original) })
	executeSQL(t, admin, "CREATE DATABASE restored")
	tool(t, "pg_restore", "-h", dir, "-U", "fixture", "--exit-on-error", "-d", "restored", dump)
	restored := pool(t, dir, "restored")
	if _, err := (Store{DB: restored}).Read(t.Context(), "prior", a); err != hosted.ErrDenied {
		t.Fatal("restored session remained active", err)
	}
	t.Run("restored", func(t *testing.T) { exercise(t, restored) })
}

func exercise(t *testing.T, p *pgxpool.Pool) {
	ctx := t.Context()
	executeSQL(t, p, `INSERT INTO hosted.sessions VALUES
 ('one','alice',now()+interval '1 hour',true),
 ('two','bob',now()+interval '1 hour',true),
 ('expired','alice',now()-interval '1 hour',true)`)
	s := Store{DB: p}
	a := hosted.Target{WorkspaceID: "a", TicketID: "WNG-1"}
	b := hosted.Target{WorkspaceID: "b", TicketID: "WNG-1"}
	read := func(ref string, target hosted.Target, want string, expected error) {
		t.Helper()
		got, err := s.Read(ctx, ref, target)
		if got != want || !errors.Is(err, expected) {
			t.Fatalf("unexpected ticket or error %v", err)
		}
	}
	read("one", a, "persisted", nil)
	if err := s.Create(ctx, "one", a, "duplicate"); err != hosted.ErrUnavailable {
		t.Fatal("duplicate accepted", err)
	}
	read("one", a, "persisted", nil)
	read("expired", a, "", hosted.ErrDenied)
	read("alice", a, "", hosted.ErrDenied)
	read("two", b, "", hosted.ErrDenied)
	read("two", a, "", hosted.ErrDenied)
	if err := s.Create(ctx, "one", b, "forbidden"); err != hosted.ErrDenied {
		t.Fatal("cross-workspace create", err)
	}
	if err := s.Create(ctx, "two", b, "other"); err != nil {
		t.Fatal(err)
	}
	if err := s.Edit(ctx, "one", b, "forbidden"); err != hosted.ErrDenied {
		t.Fatal("cross-workspace update", err)
	}
	read("two", b, "other", nil)

	// Independent authorized reads and writes use the same display number.
	done := make(chan error, 12)
	for i := range 6 {
		go func() {
			if err := s.Edit(ctx, "one", a, fmt.Sprintf("revision %d", i)); err != nil {
				done <- err
				return
			}
			got, err := s.Read(ctx, "two", b)
			if err == nil && got != "other" {
				err = errors.New("ticket crossed tenant boundary")
			}
			done <- err
		}()
		go func() { _, err := s.Read(ctx, "one", a); done <- err }()
	}
	for range 12 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}

	// A deferred constraint that fails at commit must roll back both writes.
	executeSQL(t, p, `CREATE FUNCTION hosted.reject_write() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
 UPDATE hosted.memberships SET active=false WHERE workspace_id=NEW.workspace_id;
 RAISE EXCEPTION 'rejected';
 END $$;
 CREATE CONSTRAINT TRIGGER reject AFTER UPDATE ON hosted.tickets
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION hosted.reject_write();`)
	before, err := s.Read(ctx, "one", a)
	if err != nil || before == "persisted" {
		t.Fatal("missing committed edit", err)
	}
	if err := s.Edit(ctx, "one", a, "fail"); err != hosted.ErrUnavailable {
		t.Fatal("unexpected write outcome", err)
	}
	read("one", a, before, nil)
	executeSQL(t, p, "DROP TRIGGER reject ON hosted.tickets")

	blocked(t, p, "UPDATE hosted.memberships SET role='viewer' WHERE user_id='alice'", func() error { return s.Edit(ctx, "one", a, "denied") })
	read("one", a, before, nil)
	if err := s.Create(ctx, "one", hosted.Target{WorkspaceID: "a", TicketID: "WNG-2"}, "viewer"); err != hosted.ErrDenied {
		t.Fatal("viewer created ticket", err)
	}
	executeSQL(t, p, "UPDATE hosted.memberships SET active=false WHERE user_id='alice'")
	read("one", a, "", hosted.ErrDenied)
	blocked(t, p, "UPDATE hosted.sessions SET active=false WHERE id='two'", func() error { _, err := s.Read(ctx, "two", b); return err })
	read("two", b, "", hosted.ErrDenied)
}

// Keep a revocation in flight until the request is waiting for the same row.
func blocked(t *testing.T, p *pgxpool.Pool, change string, request func() error) {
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
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_stat_activity WHERE pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&waiting)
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
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != hosted.ErrDenied {
		t.Fatal("revocation ignored", err)
	}
}
