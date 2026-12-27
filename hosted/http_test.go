package hosteddb

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func newHTTPSFixture(t *testing.T) *httptest.Server {
	t.Helper()
	dir, _, _, runtime := stagingDB(t)
	s := httptest.NewUnstartedServer(nil)
	s.Config.Handler = API{
		Gate:   Gate{Host: s.Listener.Addr().String()},
		Issuer: Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify},
		Store:  Store{DB: runtime},
	}
	s.StartTLS()
	t.Cleanup(s.Close)
	return s
}

type apiClient struct {
	client       *http.Client
	origin, csrf string
}

func signedClient(t *testing.T, server *httptest.Server, proof string) *apiClient {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &apiClient{
		client: &http.Client{Transport: server.Client().Transport, Jar: jar,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		origin: server.URL,
	}
	out := c.post(t, "/api/sign-in", map[string]string{"proof": proof}, 200)
	c.csrf, _ = out["csrf"].(string)
	if len(c.csrf) != 43 || len(out) != 1 {
		t.Fatal("expected only request proof")
	}
	return c
}

func (c *apiClient) post(t *testing.T, path string, in map[string]string, status int) map[string]any {
	t.Helper()
	payload, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, c.origin+path, bytes.NewReader(payload))
	if err != nil {
		t.Fatal("cannot prepare request")
	}
	req.Header.Set("Origin", c.origin)
	req.Header.Set("Content-Type", "application/json")
	if c.csrf != "" {
		req.Header.Set("X-Workngn-CSRF", c.csrf)
	}
	res, err := c.client.Do(req)
	if err != nil {
		t.Fatal("HTTPS request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != status || res.Header.Get("Cache-Control") != "no-store" ||
		res.Header.Get("Content-Type") != "application/json" || res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("request %s got status %d, expected %d and private JSON", path, res.StatusCode, status)
	}
	if status == 200 && (path == "/api/sign-in" || path == "/api/sign-out" || path == "/api/account/close") {
		cs := res.Cookies()
		if len(cs) != 2 || cs[0].Name != cookieName || cs[1].Name != recoveryName {
			t.Fatal("incorrect session cookies")
		}
		for _, cookie := range cs {
			if !cookie.Secure || !cookie.HttpOnly || cookie.Domain != "" || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" ||
				(path == "/api/sign-in" && (cookie.MaxAge != 3600 || len(cookie.Value) != 43)) || (path != "/api/sign-in" && (cookie.MaxAge >= 0 || cookie.Value != "")) {
				t.Fatal("incorrect session cookie")
			}
		}
	} else if len(res.Cookies()) != 0 {
		t.Fatal("unexpected session cookie")
	}
	var out map[string]any
	if json.NewDecoder(res.Body).Decode(&out) != nil || out == nil {
		t.Fatal("expected JSON object")
	}
	if status != 200 && (len(out) != 1 || out["error"] == nil) {
		t.Fatal("expected opaque error")
	}
	return out
}

func TestHTTPSWorkspace(t *testing.T) {
	server := newHTTPSFixture(t)
	owner := signedClient(t, server, "first")
	member := signedClient(t, server, "second")
	type fields = map[string]string
	owner.post(t, "/api/sign-in", fields{"proof": "unknown"}, 403)
	owner.post(t, "/api/workspaces/create", fields{"name": "Example", "owner": "second"}, 400)
	a := owner.post(t, "/api/workspaces/create", fields{"name": "Example"}, 200)["workspaceID"].(string)
	b := member.post(t, "/api/workspaces/create", fields{"name": "Example"}, 200)["workspaceID"].(string)
	if a == b {
		t.Fatal("workspace collision")
	}
	record := fields{"workspaceID": a, "ticketID": "WNG-1"}
	read := func(c *apiClient, want string) {
		t.Helper()
		if c.post(t, "/api/tickets/read", record, 200)["body"] != want {
			t.Fatal("unexpected workspace contents")
		}
	}
	owner.post(t, "/api/tickets/create", fields{"workspaceID": a, "ticketID": "WNG-1", "body": "Private draft"}, 200)
	member.post(t, "/api/tickets/create", fields{"workspaceID": b, "ticketID": "WNG-1", "body": "Unrelated draft"}, 200)
	version := owner.post(t, "/api/tickets/read", record, 200)["version"].(string)
	member.post(t, "/api/tickets/read", record, 403)
	member.post(t, "/api/tickets/edit", fields{"workspaceID": a, "ticketID": "WNG-1", "body": "blocked", "version": version}, 403)
	member.post(t, "/api/tickets/read", fields{"workspaceID": a, "ticketID": "WNG-1", "userID": "first"}, 400)
	invitation := fields{"workspaceID": a, "recipientIssuer": "test.provider", "recipientID": "second", "role": "member"}
	invite := func() fields {
		id := owner.post(t, "/api/invites/create", invitation, 200)["inviteID"].(string)
		return fields{"workspaceID": a, "inviteID": id}
	}
	revoked := invite()
	owner.post(t, "/api/invites/revoke", revoked, 200)
	member.post(t, "/api/invites/accept", revoked, 403)
	join := invite()
	owner.post(t, "/api/invites/accept", join, 403)
	member.post(t, "/api/invites/accept", join, 200)
	member.post(t, "/api/invites/accept", join, 403)
	read(member, "Private draft")
	member.post(t, "/api/tickets/edit", fields{"workspaceID": a, "ticketID": "WNG-1", "body": "Edited together", "version": version}, 200)
	read(owner, "Edited together")
	if member.post(t, "/api/tickets/read", fields{"workspaceID": b, "ticketID": "WNG-1"}, 200)["body"] != "Unrelated draft" {
		t.Fatal("cross-workspace write")
	}
	remove := fields{"workspaceID": a, "recipientIssuer": "test.provider", "recipientID": "second"}
	member.post(t, "/api/members/remove", remove, 403)
	owner.post(t, "/api/members/remove", remove, 200)
	member.post(t, "/api/tickets/read", record, 403)
	invitation["role"] = "viewer"
	member.post(t, "/api/invites/accept", invite(), 200)
	read(member, "Edited together")
	member.post(t, "/api/tickets/edit", fields{"workspaceID": a, "ticketID": "WNG-1", "body": "blocked", "version": version}, 403)
	saved := owner.csrf
	owner.csrf = member.csrf
	owner.post(t, "/api/tickets/read", record, 403)
	owner.csrf = saved
	originURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal("invalid fixture address")
	}
	cookies := owner.client.Jar.Cookies(originURL)
	owner.post(t, "/api/sign-out", fields{}, 200)
	if len(owner.client.Jar.Cookies(originURL)) != 0 {
		t.Fatal("cookie retained")
	}
	owner.client.Jar.SetCookies(originURL, cookies)
	owner.post(t, "/api/tickets/read", record, 403)
	owner.post(t, "/api/workspaces/create", fields{"name": "Stale"}, 403)
	read(member, "Edited together")
}

func TestHTTPSBoundary(t *testing.T) {
	api := API{Gate: Gate{Host: "staging.invalid"}}
	const proof = `{"proof":"private-evidence"}`
	for _, tc := range []struct {
		name    string
		payload string
		status  int
		change  func(*http.Request)
	}{
		{"no verifier", proof, 503, nil},
		{"plaintext", proof, 403, func(r *http.Request) { r.TLS = nil }},
		{"wrong host", proof, 403, func(r *http.Request) { r.Host = "other.invalid" }},
		{"missing origin", proof, 403, func(r *http.Request) { r.Header.Del("Origin") }},
		{"duplicate origin", proof, 403, func(r *http.Request) { r.Header.Add("Origin", origin) }},
		{"foreign origin", proof, 403, func(r *http.Request) { r.Header.Set("Origin", "https://foreign.invalid") }},
		{"foreign site", proof, 403, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }},
		{"preflight", proof, 403, func(r *http.Request) { r.Method = http.MethodOptions }},
		{"get", proof, 403, func(r *http.Request) { r.Method = http.MethodGet }},
		{"query", proof, 400, func(r *http.Request) { r.URL.RawQuery = "x=1" }},
		{"alternate type", proof, 400, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }},
		{"duplicate type", proof, 400, func(r *http.Request) { r.Header.Add("Content-Type", "application/json") }},
		{"claim", `{"proof":"private-evidence","userID":"first"}`, 400, nil},
		{"duplicate key", `{"proof":"first","pr\u006fof":"second"}`, 400, nil},
		{"case", `{"Proof":"first"}`, 400, nil},
		{"null", `{"proof":null}`, 400, nil},
		{"object", `{"proof":{"ID":"first"}}`, 400, nil},
		{"trailing", proof + proof, 400, nil},
		{"oversized", proof + strings.Repeat(" ", 256<<10), 400, nil},
		{"malformed bytes", "{\"proof\":\"\xff\"}", 400, nil},
		{"missing session", `{}`, 403, func(r *http.Request) { r.URL.Path = "/api/sign-out" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, origin+"/api/sign-in", strings.NewReader(tc.payload))
			r.Header.Set("Content-Type", "application/json; charset=utf-8")
			r.Header.Set("Origin", origin)
			if tc.change != nil {
				tc.change(r)
			}
			w := httptest.NewRecorder()
			api.ServeHTTP(w, r)
			if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" ||
				w.Header().Get("Access-Control-Allow-Origin") != "" || w.Header().Get("Set-Cookie") != "" ||
				strings.Contains(w.Body.String(), "private-evidence") {
				t.Fatalf("unsafe response or wrong status %d", w.Code)
			}
		})
	}
}
