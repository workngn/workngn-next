package hosteddb

import "testing"

func TestLinkedTicketAPI(t *testing.T) {
	server := newHTTPSFixture(t)
	first := signedClient(t, server, "first")
	second := signedClient(t, server, "second")
	type input map[string]string
	space := first.post(t, "/api/workspaces/create", input{"name": "Book club"}, 200)["workspaceID"].(string)
	list := input{"workspaceID": space, "after": "", "limit": "10"}
	if rows, ok := first.post(t, "/api/tickets/list", list, 200)["tickets"].([]any); !ok || len(rows) != 0 {
		t.Fatal("expected empty list")
	}
	first.post(t, "/api/tickets/list", input{"workspaceID": space, "after": "", "limit": "-1"}, 400)
	c := first.post(t, "/api/channels/create", input{"workspaceID": space, "name": "general"}, 200)["channel"].(map[string]any)
	channel := c["id"].(string)
	message := first.post(t, "/api/messages/create", input{"workspaceID": space, "channelID": channel, "parentID": "", "body": "Where?"}, 200)["message"].(map[string]any)
	reply := first.post(t, "/api/messages/create", input{"workspaceID": space, "channelID": channel, "parentID": message["id"].(string), "body": "The library."}, 200)["message"].(map[string]any)
	source := input{"workspaceID": space, "channelID": channel, "messageID": reply["id"].(string), "body": " "}
	first.post(t, "/api/tickets/from-message", source, 400)
	source["body"] = "Request a room."
	source["authorID"] = "ignored"
	first.post(t, "/api/tickets/from-message", source, 400)
	delete(source, "authorID")
	second.post(t, "/api/tickets/from-message", source, 403)
	created := first.post(t, "/api/tickets/from-message", source, 200)["ticket"].(map[string]any)
	first.post(t, "/api/tickets/from-message", source, 403)
	key := input{"workspaceID": space, "ticketID": created["id"].(string)}
	second.post(t, "/api/tickets/source", key, 403)
	invite := first.post(t, "/api/invites/create", input{"workspaceID": space, "recipientIssuer": "test.provider", "recipientID": "second", "role": "viewer"}, 200)["inviteID"].(string)
	second.post(t, "/api/invites/accept", input{"workspaceID": space, "inviteID": invite}, 200)
	source["messageID"] = message["id"].(string)
	second.post(t, "/api/tickets/from-message", source, 403)
	rows := second.post(t, "/api/tickets/list", list, 200)["tickets"].([]any)
	if len(rows) != 1 {
		t.Fatal("duplicate conversation ticket")
	}
	discovered := rows[0].(map[string]any)
	if discovered["id"] != created["id"] || discovered["messageID"] != reply["id"] || discovered["channelID"] != channel || discovered["body"] != source["body"] {
		t.Fatal("incorrect ticket discovery")
	}
	links := input{"workspaceID": space, "channelID": channel, "after": "", "limit": "10"}
	result := second.post(t, "/api/tickets/list", links, 200)["tickets"].([]any)
	if len(result) != 1 || len(result[0].(map[string]any)) != 4 || result[0].(map[string]any)["messageID"] != reply["id"] {
		t.Fatal("incorrect channel ticket summary")
	}
	out := second.post(t, "/api/tickets/source", key, 200)
	if out["channel"].(map[string]any)["id"] != channel || out["message"].(map[string]any)["id"] != reply["id"] || out["root"].(map[string]any)["id"] != message["id"] {
		t.Fatal("incorrect source")
	}
	first.post(t, "/api/members/remove", input{"workspaceID": space, "recipientIssuer": "test.provider", "recipientID": "second"}, 200)
	second.post(t, "/api/tickets/source", key, 403)
	second.post(t, "/api/tickets/list", list, 403)
	second.post(t, "/api/tickets/list", links, 403)
	first.post(t, "/api/sign-out", input{}, 200)
	first.post(t, "/api/tickets/from-message", source, 403)
}
