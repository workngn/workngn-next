package hosteddb

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/workngn/workngn-next/internal/hosted"
)

func TestSessionResume(t *testing.T) {
	dir, _, db, runtime := stagingDB(t)
	calls := 0
	api := API{Gate: Gate{Host: "staging.invalid"}, Issuer: Issuer{DB: pool(t, dir, "staging", "auth"), Verify: func(ctx context.Context, proof string) (Subject, error) {
		calls++
		return fixtureVerify(ctx, proof)
	}}, Store: Store{DB: runtime}}
	request := func(path, body string, cookies ...*http.Cookie) *http.Request {
		r := httptest.NewRequest(http.MethodPost, origin+"/api/"+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		return r
	}
	check := func(r *http.Request, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatal("unexpected session status", w.Code, want)
		}
		if r.URL.Path == "/api/session/resume" && len(w.Header().Values("Set-Cookie")) != 0 {
			t.Fatal("resume rewrote cookies")
		}
		if want != 200 {
			var data map[string]string
			if json.Unmarshal(w.Body.Bytes(), &data) != nil || len(data) != 1 || data["error"] == "" {
				t.Fatal("non-opaque error")
			}
		}
		return w
	}
	token := func(w *httptest.ResponseRecorder) string {
		t.Helper()
		var data map[string]string
		if json.Unmarshal(w.Body.Bytes(), &data) != nil || len(data) != 1 || len(data["csrf"]) != 43 {
			t.Fatal("expected only in-memory proof")
		}
		return data["csrf"]
	}
	first := check(request("sign-in", `{"proof":"first"}`), 200)
	second := check(request("sign-in", `{"proof":"second"}`), 200)
	a, b := first.Result().Cookies(), second.Result().Cookies()
	if len(a) != 2 || len(b) != 2 {
		t.Fatal("expected independent recovery cookie")
	}
	resume := func(cookies ...*http.Cookie) *http.Request {
		r := request("session/resume", "{}", cookies...)
		r.Header.Set("X-Workngn-Resume", "1")
		return r
	}
	for _, cookies := range [][]*http.Cookie{nil, {a[0]}, {a[1]}, {a[0], b[1]}, {b[0], a[1]}, {a[0], a[1], a[1]}, {a[0], a[0], a[1]}} {
		check(resume(cookies...), 403)
	}
	for _, alter := range []func(*http.Request){
		func(r *http.Request) { r.TLS = nil },
		func(r *http.Request) { r.Method = "GET" },
		func(r *http.Request) { r.Host = "other.invalid" },
		func(r *http.Request) { r.Header.Del("Origin") },
		func(r *http.Request) { r.Header.Add("Origin", origin) },
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") },
		func(r *http.Request) { r.Header.Del("X-Workngn-Resume") },
		func(r *http.Request) { r.Header.Add("X-Workngn-Resume", "1") },
		func(r *http.Request) { r.Header.Set("X-Workngn-Resume", "other") },
		func(r *http.Request) { r.Header.Set("X-Workngn-CSRF", token(first)) },
	} {
		r := resume(a...)
		alter(r)
		check(r, 403)
	}
	invalid := request("session/resume", `{"id":"foreign"}`, a...)
	invalid.Header.Set("X-Workngn-Resume", "1")
	check(invalid, 400)
	expiry := func() time.Time {
		var expires time.Time
		if err := db.QueryRow(t.Context(), "SELECT expires_at FROM hosted.sessions WHERE id=$1", reference(a[0].Value, token(first)).ref).Scan(&expires); err != nil {
			t.Fatal("missing session")
		}
		return expires
	}
	before := expiry()
	for range 2 {
		if token(check(resume(a...), 200)) != token(first) || !before.Equal(expiry()) || calls != 2 {
			t.Fatal("resume rotated proof, extended expiry or verified again")
		}
	}
	for _, proof := range []string{"", token(second)} {
		write := request("workspaces/create", `{"name":"denied"}`, a...)
		write.Header.Set("X-Workngn-Resume", "1")
		if proof != "" {
			write.Header.Set("X-Workngn-CSRF", proof)
		}
		check(write, 403)
	}
	out := request("sign-out", "{}", a...)
	out.Header.Set("X-Workngn-CSRF", token(first))
	check(out, 200)
	check(resume(a...), 403)
	check(resume(b...), 200)
	executeSQL(t, db, "UPDATE hosted.sessions SET expires_at=now()-interval '1 minute'")
	check(resume(b...), 403)
	third := check(request("sign-in", `{"proof":"first"}`), 200).Result().Cookies()
	api.Store.DB = nil
	check(resume(third...), 503)
	api.Store.DB = runtime
	blocked(t, db, nil, "UPDATE hosted.sessions SET active=false", func() error {
		w := httptest.NewRecorder()
		api.ServeHTTP(w, resume(third...))
		if w.Code == 403 && !strings.Contains(w.Body.String(), "csrf") {
			return hosted.ErrDenied
		}
		return hosted.ErrUnavailable
	})
}
