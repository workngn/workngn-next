package hosteddb

import (
	"strings"
	"testing"

	"github.com/workngn/workngn-next/internal/hosted"
)

func TestDirectPrivacyAPI(t *testing.T) {
	server := newHTTPSFixture(t)
	owner := signedClient(t, server, "first")
	a := signedClient(t, server, "second")
	b := signedClient(t, server, "third")
	type input map[string]string
	const open = "/api/direct/open"
	const list = "/api/direct/list"
	const send = "/api/direct/send"
	const read = "/api/direct/messages"
	add := func(w string, user *apiClient, id string) {
		invite := owner.post(t, "/api/invites/create", input{"workspaceID": w, "recipientIssuer": "test.provider", "recipientID": id, "role": "member"}, 200)["inviteID"].(string)
		user.post(t, "/api/invites/accept", input{"workspaceID": w, "inviteID": invite}, 200)
	}
	setup := func() string {
		w := owner.post(t, "/api/workspaces/create", input{"name": "Team"}, 200)["workspaceID"].(string)
		add(w, a, "second")
		add(w, b, "third")
		return w
	}
	page := func(w string) input { return input{"workspaceID": w, "after": "", "limit": "100"} }
	self := func(w string, c *apiClient) string {
		for _, v := range c.post(t, "/api/members/directory", page(w), 200)["members"].([]any) {
			m := v.(map[string]any)
			if m["self"] == true {
				return m["id"].(string)
			}
		}
		t.Fatal("no self reference")
		return ""
	}
	w, other := setup(), setup()
	aid, bid := self(w, a), self(w, b)
	target := input{"workspaceID": w, "memberID": bid}
	conversation := a.post(t, open, target, 200)
	if len(conversation) != 2 || conversation["memberID"] != bid {
		t.Fatal("wrong recipient")
	}
	id := conversation["id"].(string)
	if b.post(t, open, input{"workspaceID": w, "memberID": aid}, 200)["id"] != id {
		t.Fatal("pair duplicated")
	}
	a.post(t, open, input{"workspaceID": w, "memberID": aid}, 403)
	a.post(t, open, input{"workspaceID": other, "memberID": bid}, 403)
	text := input{"workspaceID": w, "conversationID": id, "body": "Private one"}
	msg := a.post(t, send, text, 200)
	if len(msg) != 4 || msg["authorID"] != aid || msg["createdAt"] == nil {
		t.Fatal("unexpected author")
	}
	text["body"] = "Private two"
	b.post(t, send, text, 200)
	text["authorID"] = aid
	b.post(t, send, text, 400)
	delete(text, "authorID")
	history := page(w)
	history["conversationID"] = id
	history["limit"] = "1"
	messages := b.post(t, read, history, 200)["messages"].([]any)
	if len(messages) != 1 || messages[0].(map[string]any)["body"] != "Private one" {
		t.Fatal("missing first")
	}
	history["after"] = msg["id"].(string)
	messages = a.post(t, read, history, 200)["messages"].([]any)
	if len(messages) != 1 || messages[0].(map[string]any)["authorID"] != bid {
		t.Fatal("missing next")
	}
	history["after"] = id
	a.post(t, read, history, 403)
	history["after"] = ""
	owner.post(t, read, history, 403)
	owner.post(t, send, text, 403)
	if len(owner.post(t, list, page(w), 200)["conversations"].([]any)) != 0 {
		t.Fatal("owner read private pair")
	}
	cursor := page(w)
	cursor["after"] = id
	owner.post(t, list, cursor, 403)
	// A second legitimate pair with one shared participant must not
	// accept a message cursor belonging to the first conversation.
	withOwner := a.post(t, open, input{"workspaceID": w, "memberID": self(w, owner)}, 200)["id"].(string)
	directPage := page(w)
	directPage["limit"] = "1"
	first := a.post(t, list, directPage, 200)["conversations"].([]any)
	if len(first) != 1 || first[0].(map[string]any)["id"] != id {
		t.Fatal("wrong first pair")
	}
	directPage["after"] = id
	next := a.post(t, list, directPage, 200)["conversations"].([]any)
	if len(next) != 1 || next[0].(map[string]any)["id"] != withOwner {
		t.Fatal("wrong next pair")
	}
	a.post(t, read, input{"workspaceID": w, "conversationID": withOwner, "after": msg["id"].(string), "limit": "1"}, 403)
	b.post(t, read, input{"workspaceID": w, "conversationID": withOwner, "after": "", "limit": "1"}, 403)
	text["workspaceID"], history["workspaceID"] = other, other
	a.post(t, send, text, 403)
	b.post(t, read, history, 403)
	text["workspaceID"], history["workspaceID"] = w, w
	channel := owner.post(t, "/api/channels/create", input{"workspaceID": w, "name": "public"}, 200)["channel"].(map[string]any)["id"].(string)
	a.post(t, "/api/reactions/set", input{"workspaceID": w, "channelID": channel, "messageID": msg["id"].(string), "reaction": "like", "active": "true"}, 403)
	a.post(t, "/api/tickets/from-message", input{"workspaceID": w, "channelID": channel, "messageID": msg["id"].(string), "body": "Forbidden"}, 403)
	if got := owner.post(t, "/api/workspaces/usage", input{"workspaceID": w}, 200); got["messages"] != float64(0) {
		t.Fatal("usage leaked private messages")
	}
	for _, c := range []*apiClient{owner, a, b} {
		export := c.post(t, "/api/account/export", input{"workspaceID": w, "afterChannelID": "", "afterMessageID": "", "limit": "25"}, 200)
		if len(export["messages"].([]any)) != 0 {
			t.Fatal("private export leak")
		}
		channels := page(w)
		channels["channelID"] = channel
		if len(c.post(t, "/api/messages/list", channels, 200)["messages"].([]any)) != 0 {
			t.Fatal("private post leaked")
		}
	}
	owner.post(t, "/api/members/remove", input{"workspaceID": w, "recipientIssuer": "test.provider", "recipientID": "third"}, 200)
	b.post(t, list, page(w), 403)
	a.post(t, read, history, 403)
	b.post(t, read, history, 403)
	a.post(t, send, text, 403)
	add(w, b, "third")
	for _, c := range []*apiClient{a, b} {
		c.post(t, read, history, 403)
		c.post(t, send, text, 403)
		for _, pair := range c.post(t, list, page(w), 200)["conversations"].([]any) {
			if pair.(map[string]any)["id"] != withOwner || c != a {
				t.Fatal("old conversation restored")
			}
		}
	}
	fresh := a.post(t, open, target, 200)["id"].(string)
	if fresh == id {
		t.Fatal("reused old conversation")
	}
	history["conversationID"] = fresh
	if len(b.post(t, read, history, 200)["messages"].([]any)) != 0 {
		t.Fatal("rejoined with old messages")
	}
	text["conversationID"] = fresh
	for _, bad := range []string{" ", strings.Repeat("x", 16001)} {
		text["body"] = bad
		a.post(t, send, text, 400)
	}
}

func TestDirectConcurrencyAndRoles(t *testing.T) {
	ctx := t.Context()
	dir, _, db, app := stagingDB(t)
	i := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	s := Store{DB: app}
	owner := signedIn(t, i, "first")
	guest := signedIn(t, i, "second")
	w, err := s.CreateWorkspace(ctx, owner, "Room")
	checkOutcome(t, err, nil)
	recipient := Subject{"test.provider", "second"}
	invite, err := s.Invite(ctx, owner, w, recipient, hosted.Member)
	checkOutcome(t, err, nil)
	checkOutcome(t, s.AcceptInvite(ctx, guest, w, invite), nil)
	choices, err := s.Choices(ctx, owner, w, "", 10)
	checkOutcome(t, err, nil)
	var peer, me string
	for _, m := range choices {
		if m.Self {
			me = m.ID
		} else {
			peer = m.ID
		}
	}
	for _, query := range []string{"SELECT * FROM hosted.direct_pairs", "SELECT * FROM hosted.direct_posts", "SELECT * FROM hosted.direct_access('w',NULL,0,100)", "UPDATE hosted.memberships SET direct_period=gen_random_uuid()", "INSERT INTO hosted.direct_posts DEFAULT VALUES"} {
		if _, err := app.Exec(ctx, query); err == nil {
			t.Fatal("runtime has direct access")
		}
	}
	type result struct {
		id  string
		err error
	}
	done := make(chan result, 10)
	start := make(chan struct{})
	for n := range 10 {
		go func() {
			<-start
			user, id := owner, peer
			if n%2 == 0 {
				user, id = guest, me
			}
			c, err := s.OpenDirect(ctx, user, w, id)
			done <- result{c.ID, err}
		}()
	}
	close(start)
	var id string
	for range 10 {
		out := <-done
		checkOutcome(t, out.err, nil)
		if id != "" && id != out.id {
			t.Fatal("parallel creation forked")
		}
		id = out.id
	}
	for range 10 {
		go func() { msg, err := s.SendDirect(ctx, owner, w, id, "Test"); done <- result{msg.ID, err} }()
	}
	for range 10 {
		checkOutcome(t, (<-done).err, nil)
	}
	checkOutcome(t, s.ChangeRole(ctx, owner, w, recipient, hosted.Viewer), nil)
	for _, u := range []Session{owner, guest} {
		_, err = s.SendDirect(ctx, u, w, id, "No")
		checkOutcome(t, err, hosted.ErrDenied)
		posts, err := s.DirectMessages(ctx, u, w, id, "", 100)
		if err != nil || len(posts) != 10 {
			t.Fatal("viewer lost read access", err)
		}
	}
	_, err = s.OpenDirect(ctx, owner, w, peer)
	checkOutcome(t, err, hosted.ErrDenied)
	_, err = s.OpenDirect(ctx, guest, w, me)
	checkOutcome(t, err, hosted.ErrDenied)
	checkOutcome(t, s.ChangeRole(ctx, owner, w, recipient, hosted.Member), nil)
	blocked(t, db, nil, "UPDATE hosted.memberships SET active=false WHERE role='member'", func() error {
		_, err := s.SendDirect(ctx, owner, w, id, "Late")
		return err
	})
}
