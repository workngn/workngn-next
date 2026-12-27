package hosteddb

import "testing"

func TestTeamChannelAPI(t *testing.T) {
	server := newHTTPSFixture(t)
	first := signedClient(t, server, "first")
	second := signedClient(t, server, "second")
	type input map[string]string
	space := first.post(t, "/api/workspaces/create", input{"name": "Book club"}, 200)["workspaceID"].(string)
	list := input{"workspaceID": space, "after": "", "limit": "20"}
	empty := first.post(t, "/api/channels/list", list, 200)
	if rows, ok := empty["channels"].([]any); !ok || len(rows) != 0 {
		t.Fatal("expected empty list")
	}
	first.post(t, "/api/channels/list", input{"workspaceID": space, "after": "", "limit": "101"}, 400)
	c := first.post(t, "/api/channels/create", input{"workspaceID": space, "name": "general"}, 200)["channel"].(map[string]any)
	channel := c["id"].(string)
	post := input{"workspaceID": space, "channelID": channel, "parentID": "", "body": "Where?"}
	parent := first.post(t, "/api/messages/create", post, 200)["message"].(map[string]any)
	second.post(t, "/api/messages/create", post, 403)
	second.post(t, "/api/channels/list", list, 403)
	invite := first.post(t, "/api/invites/create", input{"workspaceID": space, "recipientIssuer": "test.provider", "recipientID": "second", "role": "member"}, 200)["inviteID"].(string)
	second.post(t, "/api/invites/accept", input{"workspaceID": space, "inviteID": invite}, 200)
	post["body"] = "At the library."
	post["parentID"] = parent["id"].(string)
	post["authorID"] = parent["authorID"].(string)
	second.post(t, "/api/messages/create", post, 400)
	delete(post, "authorID")
	second.post(t, "/api/messages/create", post, 200)
	list["channelID"] = channel
	list["after"] = post["parentID"]
	messages := first.post(t, "/api/messages/list", list, 200)["messages"].([]any)
	if len(messages) != 1 {
		t.Fatal("expected one reply")
	}
	reply := messages[0].(map[string]any)
	if reply["authorID"] == parent["authorID"] || reply["body"] != post["body"] || reply["parentID"] != parent["id"] {
		t.Fatal("incorrect thread")
	}
	first.post(t, "/api/members/remove", input{"workspaceID": space, "recipientIssuer": "test.provider", "recipientID": "second"}, 200)
	second.post(t, "/api/messages/list", list, 403)
}
