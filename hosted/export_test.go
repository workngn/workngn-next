package hosteddb

import (
	"testing"

	"github.com/workngn/workngn-next/internal/hosted"
)

func TestExportContributionsAPI(t *testing.T) {
	server := newHTTPSFixture(t)
	owner := signedClient(t, server, "first")
	writer := signedClient(t, server, "second")
	type input map[string]string
	const export = "/api/account/export"
	setup := func(name string) (string, string) {
		space := owner.post(t, "/api/workspaces/create", input{"name": name}, 200)["workspaceID"].(string)
		invite := owner.post(t, "/api/invites/create", input{"workspaceID": space, "recipientIssuer": "test.provider", "recipientID": "second", "role": "member"}, 200)["inviteID"].(string)
		writer.post(t, "/api/invites/accept", input{"workspaceID": space, "inviteID": invite}, 200)
		writer.post(t, "/api/members/name", input{"workspaceID": space, "name": name, "expectedName": ""}, 200)
		channel := owner.post(t, "/api/channels/create", input{"workspaceID": space, "name": "chat"}, 200)["channel"].(map[string]any)["id"].(string)
		return space, channel
	}
	a, channel := setup("My name")
	b, other := setup("My other name")
	send := func(who *apiClient, space, ch, parent, body string) string {
		return who.post(t, "/api/messages/create", input{"workspaceID": space, "channelID": ch, "parentID": parent, "body": body}, 200)["message"].(map[string]any)["id"].(string)
	}
	page := input{"workspaceID": a, "afterChannelID": "", "afterMessageID": "", "limit": "1"}
	empty := writer.post(t, export, page, 200)
	if len(empty) != 2 || empty["name"] != "My name" || len(empty["messages"].([]any)) != 0 {
		t.Fatal("unexpected empty page")
	}
	foreign := send(writer, b, other, "", "Different workspace")
	parent := send(owner, a, channel, "", "Someone else's question")
	reply := send(writer, a, channel, parent, "My answer")
	send(owner, a, channel, parent, "Another person's reply")
	root := send(writer, a, channel, "", "My question")
	owner.post(t, "/api/tickets/from-message", input{"workspaceID": a, "channelID": channel, "messageID": reply, "body": "Someone else's plan"}, 200)
	check := func(id, parent, body string) {
		t.Helper()
		out := writer.post(t, export, page, 200)
		if len(out) != 2 || out["name"] != "My name" || len(out["messages"].([]any)) != 1 {
			t.Fatal("unexpected export fields")
		}
		row := out["messages"].([]any)[0].(map[string]any)
		if len(row) != 5 || row["id"] != id || row["body"] != body || row["channelID"] != channel || row["parentID"] != parent || row["createdAt"] == nil {
			t.Fatal("wrong contribution")
		}
	}
	check(reply, parent, "My answer")
	page["afterChannelID"], page["afterMessageID"] = channel, reply
	owner.post(t, export, page, 403)
	check(root, "", "My question")
	page["afterMessageID"] = root
	if len(writer.post(t, export, page, 200)["messages"].([]any)) != 0 {
		t.Fatal("expected end of export")
	}
	page["afterChannelID"], page["afterMessageID"] = other, foreign
	writer.post(t, export, page, 403)
	page["afterChannelID"], page["afterMessageID"] = channel, parent
	writer.post(t, export, page, 403)
	page["afterMessageID"] = ""
	writer.post(t, export, page, 400)
	page["afterMessageID"] = reply
	page["authorID"] = "first"
	writer.post(t, export, page, 400)
	delete(page, "authorID")
	for _, bad := range []string{"0", "26", "01", "-1"} {
		page["limit"] = bad
		writer.post(t, export, page, 400)
	}
	page["limit"] = "25"
	owner.post(t, "/api/members/remove", input{"workspaceID": a, "recipientIssuer": "test.provider", "recipientID": "second"}, 200)
	writer.post(t, export, page, 403)
	page["workspaceID"], page["afterChannelID"], page["afterMessageID"] = b, "", ""
	if out := writer.post(t, export, page, 200); out["name"] != "My other name" || len(out["messages"].([]any)) != 1 {
		t.Fatal("other workspace changed")
	}
	writer.post(t, "/api/sign-out", input{}, 200)
	writer.post(t, export, page, 403)
}

func TestExportDuringRevocation(t *testing.T) {
	ctx := t.Context()
	_, _, db, app := stagingDB(t)
	executeSQL(t, db, `
 INSERT INTO hosted.users VALUES ('author');
 INSERT INTO hosted.workspaces VALUES ('w');
 INSERT INTO hosted.memberships VALUES ('w','author','member',true);
 INSERT INTO hosted.sessions VALUES ('one','author',now()+interval '1 hour',true),('two','author',now()+interval '1 hour',true);
 INSERT INTO hosted.channels(workspace_id,id,name,position) VALUES ('w','a','First',1),('w','b','Second',2);`)
	store := Store{DB: app}
	author := Session{"one"}
	_, err := store.PostMessage(ctx, author, "w", "b", "", "Next page")
	checkOutcome(t, err, nil)
	first, err := store.PostMessage(ctx, author, "w", "a", "", "First page")
	checkOutcome(t, err, nil)
	executeSQL(t, db, "UPDATE hosted.memberships SET role='viewer'")
	next := func(session Session) (ContributionPage, error) {
		return store.Contributions(ctx, session, "w", "a", first.ID, 1)
	}
	page, err := next(author)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Body != "Next page" {
		t.Fatal("viewer lost own contributions", err)
	}
	for _, step := range []struct {
		sql     string
		session Session
	}{
		{"UPDATE hosted.sessions SET active=false WHERE id='one'", author},
		{"UPDATE hosted.memberships SET active=false WHERE user_id='author'", Session{"two"}},
	} {
		blocked(t, db, nil, step.sql, func() error {
			result, err := next(step.session)
			if result.Messages != nil || result.Name != "" {
				return hosted.ErrUnavailable
			}
			return err
		})
	}
}
