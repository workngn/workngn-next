package hosteddb

import (
	"strings"
	"testing"
)

func TestWorkspaceNamesAPI(t *testing.T) {
	server := newHTTPSFixture(t)
	owner := signedClient(t, server, "first")
	viewer := signedClient(t, server, "second")
	type input map[string]string
	directory := "/api/members/directory"
	rename := "/api/members/name"
	create := func() string {
		return owner.post(t, "/api/workspaces/create", input{"name": "Shared"}, 200)["workspaceID"].(string)
	}
	a, b := create(), create()
	page := input{"workspaceID": a, "after": "", "limit": "100"}
	viewer.post(t, directory, page, 403)
	viewer.post(t, rename, input{"workspaceID": a, "name": "Outside", "expectedName": ""}, 403)
	for _, bad := range []string{"  ", " Name", "Name\nHere", "a\u202eb", "a\u2028b", strings.Repeat("海", 61)} {
		owner.post(t, rename, input{"workspaceID": a, "name": bad, "expectedName": ""}, 400)
	}
	name := "Jo <海>"
	me := owner.post(t, rename, input{"workspaceID": a, "name": name, "expectedName": ""}, 200)
	other := owner.post(t, rename, input{"workspaceID": b, "name": "Elsewhere", "expectedName": ""}, 200)
	if len(me) != 4 || me["self"] != true || me["id"] == other["id"] || me["name"] != name {
		t.Fatal("identity was not scoped to one workspace")
	}
	conflict := owner.post(t, rename, input{"workspaceID": a, "name": "Later", "expectedName": ""}, 409)
	if len(conflict) != 1 {
		t.Fatal("stale name leaked current details")
	}
	for _, entry := range []map[string]any{me, other} {
		space := a
		if entry["id"] == other["id"] {
			space = b
		}
		channel := owner.post(t, "/api/channels/create", input{"workspaceID": space, "name": "chat"}, 200)["channel"].(map[string]any)["id"].(string)
		msg := owner.post(t, "/api/messages/create", input{"workspaceID": space, "channelID": channel, "parentID": "", "body": "Hello"}, 200)["message"].(map[string]any)
		if msg["authorID"] != entry["id"] {
			t.Fatal("message author crossed workspaces")
		}
		ticket := owner.post(t, "/api/tickets/from-message", input{"workspaceID": space, "channelID": channel, "messageID": msg["id"].(string), "body": "Plan"}, 200)["ticket"].(map[string]any)
		src := owner.post(t, "/api/tickets/source", input{"workspaceID": space, "ticketID": ticket["id"].(string)}, 200)
		if src["message"].(map[string]any)["authorID"] != entry["id"] || src["root"].(map[string]any)["authorID"] != entry["id"] {
			t.Fatal("source author mismatch")
		}
	}
	invite := owner.post(t, "/api/invites/create", input{"workspaceID": a, "recipientIssuer": "test.provider", "recipientID": "second", "role": "viewer"}, 200)["inviteID"].(string)
	viewer.post(t, "/api/invites/accept", input{"workspaceID": a, "inviteID": invite}, 200)
	viewer.post(t, rename, input{"workspaceID": a, "id": me["id"].(string), "name": "Other", "expectedName": name}, 400)
	them := viewer.post(t, rename, input{"workspaceID": a, "name": name, "expectedName": ""}, 200)
	if them["id"] == me["id"] || them["role"] != "viewer" {
		t.Fatal("duplicate name confused identity")
	}
	choices := viewer.post(t, "/api/members/list", page, 200)["members"].([]any)
	if len(choices) != 1 || choices[0].(map[string]any)["name"] != name || choices[0].(map[string]any)["self"] != false {
		t.Fatal("wrong choices")
	}
	page["limit"] = "1"
	first := viewer.post(t, directory, page, 200)["members"].([]any)[0].(map[string]any)
	page["after"] = first["id"].(string)
	second := viewer.post(t, directory, page, 200)["members"].([]any)[0].(map[string]any)
	if first["id"] == second["id"] || first["name"] != name || second["name"] != name || first["self"] == second["self"] {
		t.Fatal("wrong directory")
	}
	viewer.post(t, rename, input{"workspaceID": a, "name": "Revised", "expectedName": name}, 200)
	owner.post(t, "/api/members/remove", input{"workspaceID": a, "recipientIssuer": "test.provider", "recipientID": "second"}, 200)
	page["limit"], page["after"] = "100", ""
	viewer.post(t, directory, page, 403)
	viewer.post(t, rename, input{"workspaceID": a, "name": "Gone", "expectedName": "Revised"}, 403)
	current := owner.post(t, directory, page, 200)["members"].([]any)
	if len(current) != 1 || current[0].(map[string]any)["id"] != me["id"] {
		t.Fatal("removed user remained discoverable")
	}
	cleared := owner.post(t, rename, input{"workspaceID": a, "name": "", "expectedName": name}, 200)
	if cleared["name"] != "" || cleared["id"] != me["id"] {
		t.Fatal("could not clear display name")
	}
}

func TestMemberNameConflictAndRevocation(t *testing.T) {
	ctx := t.Context()
	_, _, db, runtime := stagingDB(t)
	executeSQL(t, db, `
 INSERT INTO hosted.users VALUES ('reader');
 INSERT INTO hosted.workspaces VALUES ('a'),('b');
 INSERT INTO hosted.memberships VALUES ('a','reader','viewer',true);
 INSERT INTO hosted.sessions VALUES ('view','reader',now()+interval '1 hour',true);`)
	s := Store{DB: runtime}
	actor := Session{"view"}
	start := make(chan struct{})
	done := make(chan error, 2)
	for _, label := range []string{"One", "Two"} {
		go func() {
			<-start
			_, err := s.SetMemberName(ctx, actor, "a", "", label)
			done <- err
		}()
	}
	close(start)
	winner, loser := <-done, <-done
	if winner != nil {
		winner, loser = loser, winner
	}
	checkOutcome(t, winner, nil)
	checkOutcome(t, loser, ErrNameConflict)
	names, err := s.members(ctx, actor, "a", "", 10, false)
	if err != nil || len(names) != 1 || names[0].Name == "" || names[0].ID == "reader" {
		t.Fatal("wrong profile", err)
	}
	if _, err := runtime.Exec(ctx, `UPDATE hosted.assignment_refs SET display_name='changed'`); err == nil {
		t.Fatal("runtime could rename directly")
	}
	blocked(t, db, nil, "UPDATE hosted.memberships SET active=false WHERE workspace_id='a'", func() error {
		_, err := s.SetMemberName(ctx, actor, "a", names[0].Name, "stale")
		return err
	})
}
