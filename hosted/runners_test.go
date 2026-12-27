package hosteddb

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRunnerOwnershipAndRevocation(t *testing.T) {
	dir, _, admin, runtime := stagingDB(t)
	store := Store{DB: runtime}
	srv := httptest.NewUnstartedServer(nil)
	host := srv.Listener.Addr().String()
	hub := NewRunnerHub(host, store)
	api := API{Gate: Gate{Host: host}, Issuer: Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}, Store: store, Runners: hub}
	mux := http.NewServeMux()
	mux.Handle("/stage/runner", hub)
	mux.Handle("/api/", api)
	srv.Config.Handler = mux
	srv.StartTLS()
	t.Cleanup(srv.Close)
	type body = map[string]string
	owner := signedClient(t, srv, "first")
	other := signedClient(t, srv, "second")
	a := owner.post(t, "/api/workspaces/create", body{"name": "Studio"}, 200)["workspaceID"].(string)
	b := other.post(t, "/api/workspaces/create", body{"name": "Studio"}, 200)["workspaceID"].(string)
	other.post(t, "/api/runners/list", body{"workspaceID": a}, 403)
	// A runner never supplies a browser cookie, nor can an owner attach a
	// checkout path or substitute their own comparison reference.
	owner.post(t, "/api/runners/approve", body{"workspaceID": a, "project": "design", "reference": "invented", "path": "local"}, 400)
	connect := func() (body, func(string)) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		t.Cleanup(cancel)
		req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+"/stage/runner", strings.NewReader(`{"workspaceID":"`+a+`","project":"design"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Workngn-Runner", "1")
		res, err := srv.Client().Do(req)
		if err != nil || res.StatusCode != 200 {
			t.Fatal("stream unavailable")
		}
		t.Cleanup(func() { res.Body.Close() })
		dec := json.NewDecoder(res.Body)
		var row runnerStatus
		if dec.Decode(&row) != nil || row.Status != "pending" || row.Reference == "" || row.Workspace != a || row.Project != "design" {
			t.Fatal("initial scope")
		}
		scope := body{"workspaceID": a, "project": "design", "reference": row.Reference}
		return scope, func(want string) {
			t.Helper()
			for {
				if dec.Decode(&row) != nil || row.Reference != scope["reference"] {
					t.Fatal("stream closed without expected event")
				}
				if row.Status == want {
					return
				}
				if row.Status == "ended" {
					t.Fatal("unexpected termination")
				}
			}
		}
	}
	const approve = "/api/runners/approve"
	const revoke = "/api/runners/revoke"
	scope, event := connect()
	if len(other.post(t, "/api/runners/list", body{"workspaceID": b}, 200)["runners"].([]any)) != 0 {
		t.Fatal("tenant leak")
	}
	wrong := body{"workspaceID": b, "project": "design", "reference": scope["reference"]}
	wrongProject := body{"workspaceID": a, "project": "another", "reference": scope["reference"]}
	owner.post(t, approve, wrongProject, 403)
	t.Run("concurrent", func(t *testing.T) {
		for range 3 {
			t.Run("other-tenant", func(t *testing.T) {
				t.Parallel()
				other.post(t, approve, wrong, 403)
				other.post(t, approve, scope, 403)
			})
		}
		t.Run("owner", func(t *testing.T) { t.Parallel(); owner.post(t, approve, scope, 200) })
	})
	event("enrolled")
	owner.post(t, approve, scope, 403)
	other.post(t, revoke, scope, 403)
	owner.post(t, revoke, wrongProject, 403)
	owner.post(t, revoke, scope, 200)
	event("ended")
	owner.post(t, approve, scope, 403)
	scope, event = connect()
	owner.post(t, approve, scope, 200)
	event("enrolled")
	if _, err := admin.Exec(t.Context(), "UPDATE hosted.memberships SET role='member' WHERE workspace_id=$1", a); err != nil {
		t.Fatal(err)
	}
	event("ended")
	owner.post(t, "/api/runners/list", body{"workspaceID": a}, 403)
	if _, err := admin.Exec(t.Context(), "UPDATE hosted.memberships SET role='owner' WHERE workspace_id=$1", a); err != nil {
		t.Fatal(err)
	}
	owner.post(t, approve, scope, 403)
	scope, event = connect()
	owner.post(t, approve, scope, 200)
	event("enrolled")
	owner.post(t, "/api/sign-out", body{}, 200)
	event("ended")
}

func TestRunnerBoundaryAndLimits(t *testing.T) {
	const url = "https://local.invalid/stage/runner"
	hub := NewRunnerHub("local.invalid", Store{})
	const valid = `{"workspaceID":"12345678-1234-1234-1234-123456789abc","project":"demo"}`
	for _, tc := range []struct {
		body, key string
		status    int
	}{
		{valid, "Cookie", 403}, {valid, "Origin", 403}, {valid, "Authorization", 403}, {valid, "Sec-Fetch-Site", 403},
		{strings.Replace(valid, "demo", "a/b", 1), "", 400}, {strings.Replace(valid, "demo", "https://private.invalid", 1), "", 400},
		{strings.Replace(valid, "demo", "../project", 1), "", 400}, {valid + "{}", "", 400},
	} {
		r := httptest.NewRequest("POST", url, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Workngn-Runner", "1")
		if tc.key != "" {
			r.Header.Set(tc.key, "sample")
		}
		w := httptest.NewRecorder()
		hub.ServeHTTP(w, r)
		if w.Code != tc.status || w.Body.Len() != 0 {
			t.Fatal("unsafe input accepted")
		}
	}
	var first *presence
	for i := range 8 {
		p := hub.start(t.Context(), "tenant", "project")
		if p == nil {
			t.Fatal("missing slot")
		}
		if i == 0 {
			first = p
		}
	}
	if hub.start(t.Context(), "tenant", "project") != nil {
		t.Fatal("unbounded connections")
	}
	first.Until = time.Now()
	if hub.current(first, nil).Status != "ended" {
		t.Fatal("expired request still active")
	}
}
