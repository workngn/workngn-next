package hosteddb

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/workngn/workngn-next/internal/hosted"
)

func TestTicketTriageAPI(t *testing.T) {
	server := newHTTPSFixture(t)
	owner := signedClient(t, server, "first")
	member := signedClient(t, server, "second")
	type input map[string]string
	create := func() string {
		space := owner.post(t, "/api/workspaces/create", input{"name": "Team"}, 200)["workspaceID"].(string)
		owner.post(t, "/api/tickets/create", input{"workspaceID": space, "ticketID": "1", "body": "private ticket text"}, 200)
		return space
	}
	a, b := create(), create()
	activity := "/api/tickets/activity"
	triage := "/api/tickets/triage"
	choices := "/api/members/list"
	page := input{"workspaceID": a, "after": "", "limit": "100"}
	history := input{"workspaceID": a, "ticketID": "1", "after": "", "limit": "100"}
	invite := owner.post(t, "/api/invites/create", input{"workspaceID": a, "recipientIssuer": "test.provider", "recipientID": "second", "role": "member"}, 200)["inviteID"].(string)
	member.post(t, "/api/invites/accept", input{"workspaceID": a, "inviteID": invite}, 200)
	members := member.post(t, choices, page, 200)["members"].([]any)
	if len(members) != 2 {
		t.Fatal("missing choices")
	}
	var id string
	for _, v := range members {
		m := v.(map[string]any)
		if len(m) != 4 || m["name"] != "" || !validUUID.MatchString(m["id"].(string)) {
			t.Fatal("unexpected identity fields")
		}
		if m["self"] == true && m["role"] == "member" {
			id = m["id"].(string)
		}
	}
	if id == "" {
		t.Fatal("missing self")
	}
	page["after"] = members[0].(map[string]any)["id"].(string)
	if got := member.post(t, choices, page, 200)["members"].([]any); len(got) != 1 || got[0].(map[string]any)["id"] != members[1].(map[string]any)["id"] {
		t.Fatal("member cursor")
	}
	page["after"] = ""
	initial := member.post(t, activity, history, 200)
	if initial["status"] != "backlog" || initial["priority"] != "normal" || initial["assigneeID"] != "" {
		t.Fatal("wrong defaults")
	}
	change := input{"workspaceID": a, "ticketID": "1", "version": initial["version"].(string), "status": "review", "priority": "urgent", "assigneeID": id}
	saved := member.post(t, triage, change, 200)
	if saved["version"] == change["version"] || saved["body"] != "private ticket text" || saved["assigneeID"] != id {
		t.Fatal("triage did not persist")
	}
	owner.post(t, triage, change, 409)
	edit := input{"workspaceID": a, "ticketID": "1", "body": "replacement", "version": change["version"]}
	owner.post(t, "/api/tickets/edit", edit, 409)
	change["version"] = saved["version"].(string)
	edit["version"] = change["version"]
	edited := owner.post(t, "/api/tickets/edit", edit, 200)
	if edited["priority"] != "urgent" || edited["assigneeID"] != id {
		t.Fatal("body edit discarded metadata")
	}
	member.post(t, triage, change, 409)
	history["workspaceID"] = b
	member.post(t, activity, history, 403)
	other := owner.post(t, activity, history, 200)
	if len(other["events"].([]any)) != 1 || other["assigneeID"] != "" {
		t.Fatal("mixed tenants")
	}
	change["workspaceID"] = b
	change["version"] = other["version"].(string)
	owner.post(t, triage, change, 403)
	change["workspaceID"], history["workspaceID"] = a, a
	owner.post(t, "/api/members/remove", input{"workspaceID": a, "recipientIssuer": "test.provider", "recipientID": "second"}, 200)
	member.post(t, choices, page, 403)
	member.post(t, activity, history, 403)
	member.post(t, triage, change, 403)
	if len(owner.post(t, choices, page, 200)["members"].([]any)) != 1 {
		t.Fatal("removed member selectable")
	}
	change["version"] = edited["version"].(string)
	change["assigneeID"] = ""
	cleared := owner.post(t, triage, change, 200)
	change["version"] = cleared["version"].(string)
	change["assigneeID"] = id
	owner.post(t, triage, change, 403)
	change["status"] = "invalid"
	owner.post(t, triage, change, 400)
	out := owner.post(t, activity, history, 200)
	raw, _ := json.Marshal(out)
	for _, bad := range []string{"private ticket text", "replacement", "test.provider", "second"} {
		if strings.Contains(string(raw), bad) {
			t.Fatal("sensitive data in activity")
		}
	}
	events := out["events"].([]any)
	if len(events) != 3 || events[0].(map[string]any)["created"] != true || len(events[1].(map[string]any)["changes"].([]any)) != 3 {
		t.Fatal("unexpected history")
	}
	history["after"] = events[1].(map[string]any)["id"].(string)
	last := owner.post(t, activity, history, 200)["events"].([]any)
	delta := last[0].(map[string]any)["changes"].([]any)
	if len(last) != 1 || len(delta) != 1 || delta[0].(map[string]any)["from"] != id || delta[0].(map[string]any)["to"] != "" {
		t.Fatal("wrong assignment history")
	}
}

func TestTicketTriageConcurrency(t *testing.T) {
	ctx := t.Context()
	_, _, db, app := stagingDB(t)
	executeSQL(t, db, `
 INSERT INTO hosted.users VALUES ('writer'),('viewer');
 INSERT INTO hosted.workspaces VALUES ('one'),('two');
 INSERT INTO hosted.memberships VALUES ('one','writer','member',true),('two','writer','owner',true),('one','viewer','viewer',true);
 INSERT INTO hosted.sessions VALUES ('write','writer',now()+interval '1 hour',true),('view','viewer',now()+interval '1 hour',true);
 INSERT INTO hosted.tickets VALUES ('one','a','original');`)
	s := Store{DB: app}
	writer, viewer := Session{"write"}, Session{"view"}
	target := hosted.Target{WorkspaceID: "one", TicketID: "a"}
	before, err := s.Activity(ctx, viewer, target, 0, 1)
	checkOutcome(t, err, nil)
	if len(before.Events) != 1 || before.Events[0].At.IsZero() || before.Events[0].ID != "1" {
		t.Fatal("missing creation")
	}
	choices, err := s.Choices(ctx, viewer, "one", "", 10)
	if err != nil || len(choices) != 1 || choices[0].Self {
		t.Fatal("viewer selectable", err)
	}
	other, err := s.Choices(ctx, writer, "two", "", 10)
	if err != nil || len(other) != 1 || other[0].ID == choices[0].ID {
		t.Fatal("shared assignment reference", err)
	}
	change := Triage{Status: "in_progress", Priority: "normal", AssigneeID: choices[0].ID}
	_, err = s.Triage(ctx, viewer, target, change, "stale")
	checkOutcome(t, err, hosted.ErrDenied)
	ready := make(chan struct{})
	done := make(chan error, 2)
	for _, priority := range []string{"high", "low"} {
		go func() {
			<-ready
			next := change
			next.Priority = priority
			_, err := s.Triage(ctx, writer, target, next, before.Version)
			done <- err
		}()
	}
	close(ready)
	winner, loser := <-done, <-done
	if winner != nil {
		winner, loser = loser, winner
	}
	checkOutcome(t, winner, nil)
	checkOutcome(t, loser, ErrTicketConflict)
	page, err := s.Activity(ctx, viewer, target, 1, 1)
	if err != nil || len(page.Events) != 1 || page.Events[0].ID != "2" || page.Status != change.Status || page.AssigneeID != change.AssigneeID || page.Version == before.Version {
		t.Fatal("inconsistent triage", err)
	}
	same, err := s.Triage(ctx, writer, target, page.Triage, page.Version)
	if err != nil || same.Version == page.Version {
		t.Fatal("identical save did not rotate version", err)
	}
	final, err := s.Activity(ctx, viewer, target, 2, 100)
	if err != nil || len(final.Events) != 0 {
		t.Fatal("duplicate events", err)
	}
	blocked(t, db, nil, `UPDATE hosted.memberships SET active=false WHERE workspace_id='one' AND user_id='viewer'`, func() error {
		_, err := s.Activity(ctx, viewer, target, 0, 100)
		return err
	})
}
