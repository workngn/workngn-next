package hosteddb

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/workngn/workngn-next/internal/hosted"
)

const origin = "https://staging.invalid"

func fixtureVerify(_ context.Context, proof string) (Subject, error) {
	switch proof {
	case "first", "second", "third":
		return Subject{"test.provider", proof}, nil
	default:
		return Subject{}, errors.New("unverified")
	}
}

func protectedRequest(t *testing.T, cookie *http.Cookie, csrf string) *http.Request {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, origin+"/ticket", nil)
	req.Header.Set("Origin", origin)
	req.Header.Set("X-Workngn-CSRF", csrf)
	req.AddCookie(cookie)
	return req
}

func TestIdentity(t *testing.T) {
	ctx := t.Context()
	dir, _, admin, app := stagingDB(t)
	identity := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	gate := Gate{Host: "staging.invalid"}
	s := Store{DB: app}
	if _, _, err := identity.SignIn(ctx, "alice"); err != hosted.ErrDenied {
		t.Fatal("accepted unverified identity")
	}
	cookie, csrf, err := identity.SignIn(ctx, "first")
	if err != nil {
		t.Fatal(err)
	}
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.Domain != "" {
		t.Fatal("unsafe cookie scope")
	}
	req := protectedRequest(t, cookie, csrf)
	session, err := gate.Resolve(req)
	if err != nil {
		t.Fatal(err)
	}
	var matches int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM hosted.sessions WHERE id IN ($1,$2)", cookie.Value, csrf).Scan(&matches); err != nil || matches != 0 {
		t.Fatal("stored browser credentials")
	}
	for _, bad := range []func(*http.Request){
		func(r *http.Request) { r.TLS = nil },
		func(r *http.Request) { r.Method = http.MethodGet },
		func(r *http.Request) { r.Host = "other.invalid" },
		func(r *http.Request) { r.Header.Set("Origin", origin+".other.invalid") },
		func(r *http.Request) { r.Header.Add("Origin", origin) },
		func(r *http.Request) { r.Header.Del("X-Workngn-CSRF") },
		func(r *http.Request) { r.Header.Del("Cookie") },
		func(r *http.Request) { r.AddCookie(cookie) },
	} {
		invalid := req.Clone(ctx)
		bad(invalid)
		if _, err := gate.Resolve(invalid); err != hosted.ErrDenied {
			t.Fatal("invalid request accepted", err)
		}
	}
	executeSQL(t, admin, `INSERT INTO hosted.workspaces VALUES ('a');
 INSERT INTO hosted.memberships SELECT 'a',user_id,'member',true FROM hosted.identities WHERE subject='first'`)
	a := hosted.Target{WorkspaceID: "a", TicketID: "WNG-1"}
	if err := s.Create(ctx, session, a, "test"); err != nil {
		t.Fatal(err)
	}
	otherCookie, otherCSRF, err := identity.SignIn(ctx, "second")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []*http.Request{protectedRequest(t, otherCookie, otherCSRF), protectedRequest(t, cookie, otherCSRF)} {
		r.Header.Set("X-User-ID", "first")
		r.Header.Set("X-Role", "owner")
		wrong, err := gate.Resolve(r)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Read(ctx, wrong, a); err != hosted.ErrDenied {
			t.Fatal("read without valid session and membership", err)
		}
	}
	mixed, err := gate.Resolve(protectedRequest(t, cookie, otherCSRF))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SignOut(ctx, mixed); err != hosted.ErrDenied {
		t.Fatal("invalid request reported successful sign-out", err)
	}
	if err := s.SignOut(ctx, session); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Read(ctx, session, a); err != hosted.ErrDenied {
		t.Fatal("revoked session read a ticket")
	}
	cookie, csrf, err = identity.SignIn(ctx, "first")
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := gate.Resolve(protectedRequest(t, cookie, csrf))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.Read(ctx, fresh, a); err != nil || got.Body != "test" {
		t.Fatal("verified identity lost membership", err)
	}
	executeSQL(t, admin, "UPDATE hosted.memberships SET active=false")
	if _, err := s.Read(ctx, fresh, a); err != hosted.ErrDenied {
		t.Fatal("revoked membership read a ticket")
	}
}

func TestConcurrentSignIn(t *testing.T) {
	ctx := t.Context()
	dir, _, admin, _ := stagingDB(t)
	issuer := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	start := make(chan struct{})
	results := make(chan error, 8)
	for range 8 {
		go func() {
			<-start
			_, _, err := issuer.SignIn(ctx, "first")
			results <- err
		}()
	}
	close(start)
	for range 8 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	var users, sessions, identities int
	if err := admin.QueryRow(ctx, `SELECT (SELECT count(*) FROM hosted.users),
 (SELECT count(*) FROM hosted.sessions),(SELECT count(*) FROM hosted.identities)`).Scan(&users, &sessions, &identities); err != nil || users != 1 || sessions != 8 || identities != 1 {
		t.Fatal("concurrent sign-in duplicated accounts", err)
	}
}
