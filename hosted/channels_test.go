package hosteddb

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/workngn/workngn-next/internal/hosted"
)

func TestTeamChannels(t *testing.T) {
	ctx := t.Context()
	dir, admin, db, app := stagingDB(t)
	identity := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	s := Store{DB: app}
	owner := signedIn(t, identity, "first")
	second := signedIn(t, identity, "second")
	guest := Subject{"test.provider", "second"}
	a, err := s.CreateWorkspace(ctx, owner, "Example")
	checkOutcome(t, err, nil)
	b, err := s.CreateWorkspace(ctx, second, "Example")
	checkOutcome(t, err, nil)
	c, err := s.CreateChannel(ctx, owner, a, "general")
	checkOutcome(t, err, nil)
	other, err := s.CreateChannel(ctx, owner, a, "Other")
	checkOutcome(t, err, nil)
	foreign, err := s.CreateChannel(ctx, second, b, "general")
	checkOutcome(t, err, nil)
	for _, name := range []string{"", " general", "GENERAL", "bad\nname", strings.Repeat("a", 61)} {
		_, err = s.CreateChannel(ctx, owner, a, name)
		checkOutcome(t, err, hosted.ErrDenied)
	}
	_, err = s.Channels(ctx, second, a, "", 10)
	checkOutcome(t, err, hosted.ErrDenied)
	invite, err := s.Invite(ctx, owner, a, guest, hosted.Viewer)
	checkOutcome(t, err, nil)
	checkOutcome(t, s.AcceptInvite(ctx, second, a, invite), nil)
	page, err := s.Channels(ctx, second, a, c.ID, 1)
	if err != nil || !slices.Equal(page, []Channel{other}) {
		t.Fatal("channel page", err)
	}
	_, err = s.Channels(ctx, second, a, foreign.ID, 1)
	checkOutcome(t, err, hosted.ErrDenied)
	_, err = s.Messages(ctx, second, a, foreign.ID, "", 1)
	checkOutcome(t, err, hosted.ErrDenied)
	root, err := s.PostMessage(ctx, owner, a, c.ID, "", "What time?")
	checkOutcome(t, err, nil)
	if root.AuthorID == "" || root.CreatedAt.IsZero() || root.ParentID != "" {
		t.Fatal("missing attribution")
	}
	_, err = s.PostMessage(ctx, second, a, c.ID, root.ID, "no")
	checkOutcome(t, err, hosted.ErrDenied)
	checkOutcome(t, s.ChangeRole(ctx, owner, a, guest, hosted.Member), nil)
	_, err = s.CreateChannel(ctx, second, a, "members")
	checkOutcome(t, err, hosted.ErrDenied)
	reply, err := s.PostMessage(ctx, second, a, c.ID, root.ID, "Noon.")
	checkOutcome(t, err, nil)
	if reply.AuthorID == "" || root.AuthorID == reply.AuthorID || reply.ParentID != root.ID {
		t.Fatal("wrong author or thread")
	}
	for _, bad := range [][4]string{{a, c.ID, reply.ID, "nested"}, {a, other.ID, root.ID, "wrong channel"}, {b, foreign.ID, root.ID, "wrong workspace"}, {a, c.ID, "", "\t "}, {a, c.ID, "", strings.Repeat("a", 16001)}} {
		_, err = s.PostMessage(ctx, second, bad[0], bad[1], bad[2], bad[3])
		checkOutcome(t, err, hosted.ErrDenied)
	}
	_, err = s.Messages(ctx, second, a, other.ID, root.ID, 1)
	checkOutcome(t, err, hosted.ErrDenied)
	for _, limit := range []int{0, -1, 101} {
		_, err = s.Messages(ctx, second, a, c.ID, "", limit)
		checkOutcome(t, err, hosted.ErrDenied)
	}
	done := make(chan error, 20)
	for i := range 20 {
		go func() { _, err := s.PostMessage(ctx, second, a, c.ID, root.ID, fmt.Sprint(i)); done <- err }()
	}
	for range 20 {
		checkOutcome(t, <-done, nil)
	}
	all, err := s.Messages(ctx, owner, a, c.ID, "", 100)
	if err != nil || len(all) != 22 || all[0] != root || all[1] != reply {
		t.Fatal("incorrect history", err)
	}
	var read []Message
	after := ""
	for {
		rows, err := s.Messages(ctx, second, a, c.ID, after, 3)
		checkOutcome(t, err, nil)
		if len(rows) == 0 {
			break
		}
		read = append(read, rows...)
		if len(read) > len(all) {
			t.Fatal("repeating page")
		}
		after = rows[len(rows)-1].ID
	}
	if !slices.Equal(read, all) {
		t.Fatal("unstable pagination")
	}
	alternate := otherIssuerSession(t, identity)
	dump := filepath.Join(dir, "messages.dump")
	tool(t, "pg_dump", "-h", dir, "-U", "fixture", "-Fc", "--exclude-table-data=hosted.sessions", "--exclude-table-data=hosted.memberships", "--exclude-table-data=hosted.invitations", "--exclude-table-data=hosted.invite_requests", "--exclude-table-data=hosted.ownership_offers", "-f", dump, "staging")
	checkOutcome(t, s.RemoveMember(ctx, owner, a, guest), nil)
	_, err = s.Messages(ctx, second, a, c.ID, "", 100)
	checkOutcome(t, err, hosted.ErrDenied)
	_, err = s.PostMessage(ctx, second, a, c.ID, "", "removed")
	checkOutcome(t, err, hosted.ErrDenied)
	checkOutcome(t, s.SignOut(ctx, owner), nil)
	_, err = s.Channels(ctx, owner, a, "", 10)
	checkOutcome(t, err, hosted.ErrDenied)
	for _, stmt := range []string{"INSERT INTO hosted.channels DEFAULT VALUES", "INSERT INTO hosted.messages DEFAULT VALUES", "UPDATE hosted.messages SET body='changed'", "DELETE FROM hosted.channels"} {
		if _, err := app.Exec(ctx, stmt); err == nil {
			t.Fatal("unexpected write access")
		}
	}
	executeSQL(t, admin, "CREATE DATABASE restored OWNER migrator")
	tool(t, "pg_restore", "-h", dir, "-U", "migrator", "--exit-on-error", "-d", "restored", dump)
	db = pool(t, dir, "restored", "migrator")
	identity.DB = pool(t, dir, "restored", "auth")
	s.DB = pool(t, dir, "restored", "app")
	fresh := signedIn(t, identity, "first")
	removed := signedIn(t, identity, "second")
	otherIssuer := otherIssuerSession(t, identity)
	_, err = s.Messages(ctx, fresh, a, c.ID, "", 100)
	checkOutcome(t, err, hosted.ErrDenied)
	restoreOwner(t, db, a, Subject{"test.provider", "first"})
	if spaces, err := s.Workspaces(ctx, otherIssuer); err != nil || len(spaces) != 0 {
		t.Fatal("other issuer discovered restored workspace", err)
	}
	for _, session := range []Session{owner, second, removed, alternate, otherIssuer} {
		_, err = s.Messages(ctx, session, a, c.ID, "", 100)
		checkOutcome(t, err, hosted.ErrDenied)
	}
	_, err = s.PostMessage(ctx, otherIssuer, a, c.ID, "", "must be refused")
	checkOutcome(t, err, hosted.ErrDenied)
	restored, err := s.Messages(ctx, fresh, a, c.ID, "", 100)
	if err != nil || !slices.Equal(restored, all) {
		t.Fatal("history changed after recovery", err)
	}
}

func TestChannelDatabasePolicy(t *testing.T) {
	_, _, db, runtime := stagingDB(t)
	ctx := t.Context()
	executeSQL(t, db, `
 INSERT INTO hosted.users VALUES ('reader'), ('writer');
 INSERT INTO hosted.workspaces VALUES ('a'),('b');
 INSERT INTO hosted.memberships VALUES ('a','reader','viewer',true),('a','writer','member',true),('b','writer','member',false);
 INSERT INTO hosted.channels (workspace_id,id,name,position) VALUES ('a','same','General',1), ('b','same','General',1);
 INSERT INTO hosted.messages (workspace_id,channel_id,id,position,author_id,body)
 SELECT workspace_id,'same','one',1,member_id,CASE WHEN workspace_id='a' THEN 'visible' ELSE 'private' END
 FROM hosted.assignment_refs WHERE user_id='writer';
 INSERT INTO hosted.sessions VALUES ('view','reader',now()+interval '1 hour',true),('write','writer',now()+interval '1 hour',true)`)
	tx, err := runtime.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := bind(ctx, tx, "view"); err != nil {
		t.Fatal(err)
	}
	var channels, messages int
	var created, posted *string
	err = tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM hosted.channels),(SELECT count(*) FROM hosted.messages),
 hosted.create_channel('a','blocked'),hosted.post_message('a','same','','blocked')`).Scan(&channels, &messages, &created, &posted)
	if err != nil || channels != 1 || messages != 1 || created != nil || posted != nil {
		t.Fatal("viewer database policy", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	store := Store{DB: runtime}
	blocked(t, db, nil, "UPDATE hosted.memberships SET role='viewer' WHERE user_id='writer'", func() error {
		_, err := store.PostMessage(ctx, Session{"write"}, "a", "same", "", "must roll back")
		return err
	})
	blocked(t, db, nil, "UPDATE hosted.memberships SET active=false WHERE user_id='reader'", func() error {
		_, err := store.Messages(ctx, Session{"view"}, "a", "same", "", 10)
		return err
	})
	rows, err := store.Messages(ctx, Session{"write"}, "a", "same", "", 10)
	if err != nil || len(rows) != 1 || rows[0].Body != "visible" {
		t.Fatal("unexpected write after role change", err)
	}
}
