package hosteddb

import (
	"reflect"
	"testing"

	"github.com/workngn/workngn-next/internal/hosted"
)

func TestHTTPSWorkspaceDirectory(t *testing.T) {
	server := newHTTPSFixture(t)
	owner := signedClient(t, server, "first")
	guest := signedClient(t, server, "second")
	type fields = map[string]string
	const path = "/api/workspaces/list"
	list := func(client *apiClient, want ...fields) {
		t.Helper()
		response := client.post(t, path, fields{}, 200)
		rows, ok := response["workspaces"].([]any)
		if len(response) != 1 || !ok || len(rows) != len(want) {
			t.Fatal("wrong workspace scope")
		}
		for i, row := range rows {
			record := want[i]
			if !reflect.DeepEqual(row, map[string]any{"id": record["id"], "name": record["name"], "role": record["role"]}) {
				t.Fatal("wrong workspace fields or sort order")
			}
		}
	}
	create := func(client *apiClient, name string) fields {
		t.Helper()
		id := client.post(t, "/api/workspaces/create", fields{"name": name}, 200)["workspaceID"].(string)
		return fields{"id": id, "name": name, "role": "owner"}
	}
	list(guest)
	team := create(owner, "Calendar")
	private := create(owner, "Private")
	one := create(guest, "A · 春")
	two := create(guest, "A · 春")
	if two["id"] < one["id"] {
		one, two = two, one
	}
	list(owner, team, private)
	guest.post(t, path, fields{"workspaceID": team["id"]}, 400)
	invite := func(role string) {
		t.Helper()
		workspace := team["id"]
		id := owner.post(t, "/api/invites/create", fields{"workspaceID": workspace, "recipientIssuer": "test.provider", "recipientID": "second", "role": role}, 200)["inviteID"].(string)
		list(guest, one, two)
		guest.post(t, "/api/invites/accept", fields{"workspaceID": workspace, "inviteID": id}, 200)
		list(guest, one, two, fields{"id": workspace, "name": "Calendar", "role": role})
	}
	invite("viewer")
	owner.post(t, "/api/members/remove", fields{"workspaceID": team["id"], "recipientIssuer": "test.provider", "recipientID": "second"}, 200)
	list(guest, one, two)
	invite("member")
	list(owner, team, private)
	guest.post(t, "/api/sign-out", fields{}, 200)
	guest.post(t, path, fields{}, 403)
}

func TestDirectorySessionAndRole(t *testing.T) {
	ctx := t.Context()
	dir, _, admin, runtime := stagingDB(t)
	auth := pool(t, dir, "staging", "auth")
	issuer := Issuer{DB: auth, Verify: fixtureVerify}
	store := Store{DB: runtime}
	owner := signedIn(t, issuer, "first")
	member := signedIn(t, issuer, "second")
	space, err := store.CreateWorkspace(ctx, owner, "Planning")
	checkOutcome(t, err, nil)
	subject := Subject{"test.provider", "second"}
	id, err := store.Invite(ctx, owner, space, subject, hosted.Member)
	checkOutcome(t, err, nil)
	checkOutcome(t, store.AcceptInvite(ctx, member, space, id), nil)
	checkOutcome(t, store.ChangeRole(ctx, owner, space, subject, hosted.Viewer), nil)
	entries, err := store.Workspaces(ctx, member)
	checkOutcome(t, err, nil)
	if len(entries) != 1 || entries[0] != (Workspace{ID: space, Name: "Planning", Role: hosted.Viewer}) {
		t.Fatal("stale membership")
	}
	if _, err := runtime.Exec(ctx, "SELECT name FROM hosted.workspaces"); err == nil {
		t.Fatal("runtime can enumerate workspace names")
	}
	if _, err := auth.Exec(ctx, "SELECT hosted.list_workspaces()"); err == nil {
		t.Fatal("identity role can list memberships")
	}
	var raw *string
	if err := runtime.QueryRow(ctx, "SELECT hosted.list_workspaces()").Scan(&raw); err != nil || raw != nil {
		t.Fatal("directory without session")
	}
	checkOutcome(t, store.SignOut(ctx, owner), nil)
	executeSQL(t, admin, "UPDATE hosted.sessions SET expires_at=clock_timestamp() WHERE active")
	for _, session := range []Session{{}, owner, member} {
		if entries, err := store.Workspaces(ctx, session); err != hosted.ErrDenied || entries != nil {
			t.Fatal("disclosed membership without a current session")
		}
	}
}
