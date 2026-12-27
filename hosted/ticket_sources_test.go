package hosteddb

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/workngn/workngn-next/internal/hosted"
)

func TestTicketFromMessage(t *testing.T) {
	ctx := t.Context()
	dir, admin, db, app := stagingDB(t)
	identity := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	s := Store{DB: app}
	owner := signedIn(t, identity, "first")
	second := signedIn(t, identity, "second")
	guest := Subject{"test.provider", "second"}
	a, err := s.CreateWorkspace(ctx, owner, "Book club")
	checkOutcome(t, err, nil)
	b, err := s.CreateWorkspace(ctx, second, "Book club")
	checkOutcome(t, err, nil)
	c, err := s.CreateChannel(ctx, owner, a, "general")
	checkOutcome(t, err, nil)
	other, err := s.CreateChannel(ctx, owner, a, "other")
	checkOutcome(t, err, nil)
	foreign, err := s.CreateChannel(ctx, second, b, "general")
	checkOutcome(t, err, nil)
	message, err := s.PostMessage(ctx, owner, a, c.ID, "", "Where?")
	checkOutcome(t, err, nil)
	reply, err := s.PostMessage(ctx, owner, a, c.ID, message.ID, "The library.")
	checkOutcome(t, err, nil)
	invite, err := s.Invite(ctx, owner, a, guest, hosted.Viewer)
	checkOutcome(t, err, nil)
	checkOutcome(t, s.AcceptInvite(ctx, second, a, invite), nil)
	_, err = s.TicketFromMessage(ctx, second, a, c.ID, reply.ID, "forbidden")
	checkOutcome(t, err, hosted.ErrDenied)
	for _, body := range []string{"", "\t ", "\x00", strings.Repeat("é", 16385)} {
		_, err = s.TicketFromMessage(ctx, owner, a, c.ID, reply.ID, body)
		checkOutcome(t, err, hosted.ErrDenied)
	}
	checkOutcome(t, s.ChangeRole(ctx, owner, a, guest, hosted.Member), nil)
	for _, pair := range [][2]string{{a, other.ID}, {a, foreign.ID}, {b, foreign.ID}, {b, c.ID}} {
		_, err = s.TicketFromMessage(ctx, second, pair[0], pair[1], reply.ID, "wrong source")
		checkOutcome(t, err, hosted.ErrDenied)
	}
	manual := hosted.Target{WorkspaceID: a, TicketID: "WNG-1"}
	checkOutcome(t, s.Create(ctx, owner, manual, "Manual ticket"), nil)
	_, err = s.TicketSource(ctx, owner, manual)
	checkOutcome(t, err, hosted.ErrDenied)
	first, err := s.TicketFromMessage(ctx, second, a, c.ID, message.ID, "Review venues")
	checkOutcome(t, err, nil)
	src, err := s.TicketSource(ctx, owner, hosted.Target{WorkspaceID: a, TicketID: first.ID})
	checkOutcome(t, err, nil)
	if src.Message != message || src.Root != message || src.Channel != c {
		t.Fatal("wrong top-level source")
	}
	exactlyOne(t, func() error {
		_, err := s.TicketFromMessage(ctx, second, a, c.ID, reply.ID, "Check access")
		return err
	},
		func() error {
			_, err := s.TicketFromMessage(ctx, owner, a, c.ID, reply.ID, "Ask for hours")
			return err
		})
	page, err := s.Tickets(ctx, owner, a, "", 2)
	checkOutcome(t, err, nil)
	if len(page) != 2 || page[0].ID != "WNG-1" || page[0].ChannelID != "" || page[0].MessageID != "" || page[1] != first {
		t.Fatal("ticket page")
	}
	page, err = s.Tickets(ctx, second, a, first.ID, 1)
	checkOutcome(t, err, nil)
	if len(page) != 1 || page[0].MessageID != reply.ID || page[0].ChannelID != c.ID || (page[0].Body != "Check access" && page[0].Body != "Ask for hours") {
		t.Fatal("duplicate or changed ticket")
	}
	target := hosted.Target{WorkspaceID: a, TicketID: page[0].ID}
	_, err = s.Tickets(ctx, second, b, target.TicketID, 100)
	checkOutcome(t, err, hosted.ErrDenied)
	_, err = s.TicketSource(ctx, second, hosted.Target{WorkspaceID: b, TicketID: target.TicketID})
	checkOutcome(t, err, hosted.ErrDenied)
	edited, err := s.Edit(ctx, second, target, "Reviewed and edited", page[0].Version)
	checkOutcome(t, err, nil)
	checkOutcome(t, s.ChangeRole(ctx, owner, a, guest, hosted.Viewer), nil)
	_, err = s.Edit(ctx, second, target, "blocked", edited.Version)
	checkOutcome(t, err, hosted.ErrDenied)
	src, err = s.TicketSource(ctx, second, target)
	checkOutcome(t, err, nil)
	if src.Message != reply || src.Root != message || src.Channel != c {
		t.Fatal("wrong reply source")
	}
	links, err := s.ChannelTickets(ctx, second, a, c.ID, "", 1)
	checkOutcome(t, err, nil)
	if len(links) != 1 || links[0].ID != first.ID || links[0].MessageID != message.ID {
		t.Fatal("wrong root link")
	}
	links, err = s.ChannelTickets(ctx, second, a, c.ID, first.ID, 1)
	checkOutcome(t, err, nil)
	if len(links) != 1 || links[0].ID != target.TicketID || links[0].MessageID != reply.ID || links[0].Excerpt != "Reviewed and edited" {
		t.Fatal("wrong reply link")
	}
	for _, pair := range [][2]string{{a, foreign.ID}, {b, c.ID}, {a, other.ID}} {
		_, err = s.ChannelTickets(ctx, second, pair[0], pair[1], first.ID, 10)
		checkOutcome(t, err, hosted.ErrDenied)
	}
	_, err = s.ChannelTickets(ctx, second, b, c.ID, "", 10)
	checkOutcome(t, err, hosted.ErrDenied)
	done := make(chan error, 10)
	for i := range 10 {
		go func() {
			done <- s.Create(ctx, owner, hosted.Target{WorkspaceID: a, TicketID: fmt.Sprint(i)}, "Other")
		}()
	}
	for range 10 {
		checkOutcome(t, <-done, nil)
	}
	all, err := s.Tickets(ctx, second, a, "", 100)
	if err != nil || len(all) != 13 || all[2].Body != "Reviewed and edited" {
		t.Fatal("wrong ticket list", err)
	}
	alternate := otherIssuerSession(t, identity)
	dump := filepath.Join(dir, "tickets.dump")
	tool(t, "pg_dump", "-h", dir, "-U", "fixture", "-Fc", "--exclude-table-data=hosted.sessions", "--exclude-table-data=hosted.memberships", "--exclude-table-data=hosted.invitations", "--exclude-table-data=hosted.invite_requests", "--exclude-table-data=hosted.ownership_offers", "-f", dump, "staging")
	checkOutcome(t, s.RemoveMember(ctx, owner, a, guest), nil)
	_, err = s.ChannelTickets(ctx, second, a, c.ID, "", 10)
	checkOutcome(t, err, hosted.ErrDenied)
	_, err = s.TicketSource(ctx, second, target)
	checkOutcome(t, err, hosted.ErrDenied)
	_, err = s.Tickets(ctx, second, a, "", 100)
	checkOutcome(t, err, hosted.ErrDenied)
	checkOutcome(t, s.SignOut(ctx, owner), nil)
	_, err = s.Tickets(ctx, owner, a, "", 100)
	checkOutcome(t, err, hosted.ErrDenied)
	executeSQL(t, admin, "CREATE DATABASE restored OWNER migrator")
	tool(t, "pg_restore", "-h", dir, "-U", "migrator", "--exit-on-error", "-d", "restored", dump)
	db = pool(t, dir, "restored", "migrator")
	identity.DB = pool(t, dir, "restored", "auth")
	s.DB = pool(t, dir, "restored", "app")
	fresh := signedIn(t, identity, "first")
	removed := signedIn(t, identity, "second")
	otherIssuer := otherIssuerSession(t, identity)
	_, err = s.TicketSource(ctx, fresh, target)
	checkOutcome(t, err, hosted.ErrDenied)
	restoreOwner(t, db, a, Subject{"test.provider", "first"})
	if spaces, err := s.Workspaces(ctx, otherIssuer); err != nil || len(spaces) != 0 {
		t.Fatal("other issuer discovered restored workspace", err)
	}
	for _, session := range []Session{owner, second, removed, alternate, otherIssuer} {
		_, err = s.Tickets(ctx, session, a, "", 100)
		checkOutcome(t, err, hosted.ErrDenied)
		_, err = s.TicketSource(ctx, session, target)
		checkOutcome(t, err, hosted.ErrDenied)
	}
	_, err = s.Edit(ctx, otherIssuer, target, "must be refused", edited.Version)
	checkOutcome(t, err, hosted.ErrDenied)
	restored, err := s.Tickets(ctx, fresh, a, "", 100)
	if err != nil || !slices.Equal(restored, all) {
		t.Fatal("ticket history changed after recovery", err)
	}
	recovered, err := s.TicketSource(ctx, fresh, target)
	if err != nil || recovered != src {
		t.Fatal("lost source link", err)
	}
	_, err = s.TicketFromMessage(ctx, fresh, a, c.ID, reply.ID, "duplicate")
	checkOutcome(t, err, hosted.ErrDenied)
}

func TestUpgradeTicketSources(t *testing.T) {
	ctx := t.Context()
	dir, admin, _, _ := stagingDB(t)
	executeSQL(t, admin, "CREATE DATABASE legacy OWNER migrator")
	legacy := pool(t, dir, "legacy", "migrator")
	for _, sql := range []string{firstMigration, runtimeMigration, invitationMigration, channelMigration} {
		executeSQL(t, legacy, sql)
	}
	executeSQL(t, legacy, `
 INSERT INTO hosted.users VALUES ('writer');
 INSERT INTO hosted.workspaces VALUES ('a'),('b');
 INSERT INTO hosted.memberships VALUES ('a','writer','member',true);
 INSERT INTO hosted.sessions VALUES ('write','writer',now()+interval '1 hour',true);
 INSERT INTO hosted.tickets VALUES ('a','old2','second'),('a','old1','first'),('b','old1','private');
 INSERT INTO hosted.channels (workspace_id,id,name,position) VALUES ('a','same','General',1),('b','same','General',1);
 INSERT INTO hosted.messages (workspace_id,channel_id,id,position,author_id,body) VALUES ('a','same','one',1,'writer','visible'),('b','same','two',1,'writer','private');`)
	for _, sql := range []string{invitationPreviewMigration, sourceMigration, directoryMigration, versionMigration, usageMigration, activityMigration, nameMigration, contributionMigration, inviteRequestMigration, directMigration} {
		executeSQL(t, legacy, sql)
	}
	runtime := pool(t, dir, "legacy", "app")
	s := Store{DB: runtime}
	actor := Session{"write"}
	legacyPage, err := s.Activity(ctx, actor, hosted.Target{WorkspaceID: "a", TicketID: "old1"}, 0, 100)
	if err != nil || len(legacyPage.Events) != 0 || legacyPage.AssigneeID != "" {
		t.Fatal("legacy history invented", err)
	}
	choices, err := s.Choices(ctx, actor, "a", "", 10)
	if err != nil || len(choices) != 1 || !choices[0].Self {
		t.Fatal("legacy writer missing", err)
	}
	messages, err := s.Messages(ctx, actor, "a", "same", "", 10)
	if err != nil || len(messages) != 1 || messages[0].AuthorID != choices[0].ID || messages[0].AuthorID == "writer" {
		t.Fatal("migration exposed original author identity", err)
	}
	personal, err := s.Contributions(ctx, actor, "a", "", "", 25)
	if err != nil || len(personal.Messages) != 1 || personal.Messages[0].Body != "visible" {
		t.Fatal("legacy export mixed workspaces", err)
	}
	linked, err := s.TicketFromMessage(ctx, actor, "a", "same", "one", "edited")
	checkOutcome(t, err, nil)
	all, err := s.Tickets(ctx, actor, "a", "", 100)
	if err != nil || len(all) != 3 || all[0].Version == "" || all[1].Version == "" || all[0].Version == all[1].Version {
		t.Fatal("ticket migration did not assign distinct versions", err)
	}
	all[0].Version, all[1].Version = "", ""
	if !slices.Equal(all, []Ticket{{ID: "old1", Body: "first", Status: "backlog", Priority: "normal"}, {ID: "old2", Body: "second", Status: "backlog", Priority: "normal"}, linked}) {
		t.Fatal("existing ticket lost during migration", err)
	}
	if _, err := legacy.Exec(ctx, `INSERT INTO hosted.tickets(workspace_id,id,body,channel_id,message_id) VALUES ('a','invalid','bad','same','two')`); err == nil {
		t.Fatal("cross-workspace association allowed")
	}
	tx, err := runtime.Begin(ctx)
	checkOutcome(t, err, nil)
	defer tx.Rollback(ctx)
	checkOutcome(t, bind(ctx, tx, actor.ref), nil)
	if _, err := tx.Exec(ctx, `UPDATE hosted.tickets SET channel_id=null,message_id=null WHERE workspace_id='a' AND id=$1`, linked.ID); err == nil {
		t.Fatal("source association mutable")
	}
	checkOutcome(t, tx.Rollback(ctx), nil)
	blocked(t, legacy, nil, `UPDATE hosted.memberships SET active=false WHERE user_id='writer'`, func() error {
		_, err := s.TicketSource(ctx, actor, hosted.Target{WorkspaceID: "a", TicketID: linked.ID})
		return err
	})
}
