package hosteddb

import "testing"

func TestChannelMentions(t *testing.T) {
	server := newHTTPSFixture(t)
	owner := signedClient(t, server, "first")
	guest := signedClient(t, server, "second")
	type input = map[string]string
	w := owner.post(t, "/api/workspaces/create", input{"name": "Workshop"}, 200)["workspaceID"].(string)
	c := owner.post(t, "/api/channels/create", input{"workspaceID": w, "name": "notes"}, 200)["channel"].(map[string]any)["id"].(string)
	invite := owner.post(t, "/api/invites/create", input{"workspaceID": w, "recipientIssuer": "test.provider", "recipientID": "second", "role": "viewer"}, 200)
	guest.post(t, "/api/invites/accept", input{"workspaceID": w, "inviteID": invite["inviteID"].(string)}, 200)
	ref := func(person *apiClient, space string) string {
		return person.post(t, "/api/members/name", input{"workspaceID": space, "expectedName": "", "name": "River"}, 200)["id"].(string)
	}
	self, other := ref(owner, w), ref(guest, w)
	foreign := ref(owner, owner.post(t, "/api/workspaces/create", input{"name": "Workshop"}, 200)["workspaceID"].(string))
	const send = "/api/messages/create"
	const list = "/api/messages/list"
	msg := input{"workspaceID": w, "channelID": c, "body": "@River", "parentID": ""}
	owner.post(t, send, msg, 200)
	for _, bad := range []string{self, foreign, other + "," + other} {
		msg["mentionIDs"] = bad
		owner.post(t, send, msg, 403)
	}
	msg["mentionIDs"] = other
	guest.post(t, send, msg, 403)
	root := owner.post(t, send, msg, 200)["message"].(map[string]any)
	if root["mentionIDs"] != other {
		t.Fatal("missing selected reference")
	}
	msg["parentID"] = root["id"].(string)
	another := owner.post(t, "/api/channels/create", input{"workspaceID": w, "name": "review"}, 200)["channel"].(map[string]any)["id"].(string)
	msg["channelID"] = another
	owner.post(t, send, msg, 403)
	msg["channelID"] = c
	reply := owner.post(t, send, msg, 200)["message"].(map[string]any)
	inbox := input{"workspaceID": w, "scope": "mentions", "after": "", "limit": "1"}
	if len(owner.post(t, list, inbox, 200)["messages"].([]any)) != 0 {
		t.Fatal("wrong recipient")
	}
	guest.post(t, list, input{"workspaceID": w, "scope": "mentions", "limit": "1", "after": "", "memberID": self}, 400)
	guest.post(t, list, input{"workspaceID": w, "scope": "mentions", "limit": "1", "after": another + "/" + root["id"].(string)}, 403)
	owner.post(t, list, input{"workspaceID": w, "scope": "mentions", "limit": "1", "after": c + "/" + root["id"].(string)}, 403)
	for _, m := range []map[string]any{reply, root} {
		items := guest.post(t, list, inbox, 200)["messages"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["id"] != m["id"] {
			t.Fatal("wrong inbox order")
		}
		inbox["after"] = c + "/" + m["id"].(string)
	}
	if len(guest.post(t, list, inbox, 200)["messages"].([]any)) != 0 {
		t.Fatal("plain text became a mention")
	}
	owner.post(t, "/api/members/remove", input{"workspaceID": w, "recipientIssuer": "test.provider", "recipientID": "second"}, 200)
	guest.post(t, list, inbox, 403)
	owner.post(t, send, msg, 403)
}
