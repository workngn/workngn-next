package hosteddb

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"
)

// A test-only public client and provider. No discovery, credentials,
// provider calls or account selection are available in the local CLI.
type providerFixture struct {
	server  *httptest.Server
	key     *rsa.PrivateKey
	origin  string
	mu      sync.Mutex
	codes   map[string]fixtureCode
	invalid string
	calls   int
}
type fixtureCode struct{ subject, challenge, nonce string }

func newProviderFixture(t *testing.T, origin string) *providerFixture {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &providerFixture{key: key, origin: origin, codes: map[string]fixtureCode{}}
	p.server = httptest.NewUnstartedServer(p)
	p.server.Config.ErrorLog = log.New(io.Discard, "", 0)
	p.server.StartTLS()
	t.Cleanup(p.server.Close)
	return p
}
func (p *providerFixture) config() OIDCConfig {
	return OIDCConfig{Issuer: p.server.URL, ClientID: "team-staging", AuthorizationURL: p.server.URL + "/authorize", TokenURL: p.server.URL + "/token", PublicKey: &p.key.PublicKey}
}
func (p *providerFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	p.mu.Lock()
	defer p.mu.Unlock()
	if r.URL.Path == "/authorize" {
		q := r.URL.Query()
		if q.Get("redirect_uri") != p.origin+"/auth/callback" || q.Get("scope") != "openid" || q.Get("client_id") != "team-staging" || q.Get("code_challenge_method") != "S256" || q.Get("response_type") != "code" || q.Get("nonce") == "" || q.Get("state") == "" {
			w.WriteHeader(400)
			return
		}
		if r.Method == "GET" {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<form method="post"><button name="as" value="first">First test user</button><button name="as" value="second">Second test user</button></form>`)
			return
		}
		subject := r.PostFormValue("as")
		if subject != "first" && subject != "second" {
			w.WriteHeader(400)
			return
		}
		code := nonce()
		p.codes[code] = fixtureCode{subject, q.Get("code_challenge"), q.Get("nonce")}
		w.Header().Set("Location", p.origin+"/auth/callback?"+url.Values{"code": {code}, "state": {q.Get("state")}, "iss": {p.server.URL}}.Encode())
		w.WriteHeader(http.StatusSeeOther)
		return
	}
	if r.URL.Path != "/token" || r.Method != "POST" {
		w.WriteHeader(404)
		return
	}
	p.calls++
	code := r.PostFormValue("code")
	req, ok := p.codes[code]
	delete(p.codes, code)
	if !ok || r.Header.Get("Authorization") != "" || r.PostFormValue("client_id") != "team-staging" || r.PostFormValue("grant_type") != "authorization_code" || r.PostFormValue("redirect_uri") != p.origin+"/auth/callback" ||
		req.challenge != oauth2.S256ChallengeFromVerifier(r.PostFormValue("code_verifier")) {
		w.WriteHeader(400)
		return
	}
	claims := map[string]any{"iss": p.server.URL, "sub": req.subject, "aud": "team-staging", "nonce": req.nonce, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(), "email": "same@example.invalid"}
	signerKey := p.key
	alg := jose.RS256
	switch p.invalid {
	case "wrong-key":
		signerKey, _ = rsa.GenerateKey(rand.Reader, 2048)
	case "alg":
		alg = jose.RS512
	case "expired":
		claims["exp"] = time.Now().Add(-time.Minute).Unix()
	case "other-audience":
		claims["aud"] = []string{"team-staging", "elsewhere"}
	case "redirect":
		w.Header().Set("Location", p.server.URL+"/other")
		w.WriteHeader(307)
		return
	case "":
	default:
		claims[p.invalid] = ""
	}
	data, _ := json.Marshal(claims)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: alg, Key: signerKey}, nil)
	if err != nil {
		w.WriteHeader(500)
		return
	}
	signed, err := signer.Sign(data)
	if err != nil {
		w.WriteHeader(500)
		return
	}
	id, err := signed.CompactSerialize()
	if err != nil {
		w.WriteHeader(500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"access_token": nonce(), "token_type": "Bearer", "expires_in": 60, "id_token": id})
}

func oidcServer(t *testing.T) (*httptest.Server, *providerFixture, *pgxpool.Pool) {
	dir, _, migrate, runtime := stagingDB(t)
	s := httptest.NewUnstartedServer(nil)
	host := strings.Replace(s.Listener.Addr().String(), "127.0.0.1", "localhost", 1)
	p := newProviderFixture(t, "https://"+host)
	handler, err := OIDCTeam(API{Gate: Gate{Host: host}, Store: Store{DB: runtime}, Issuer: Issuer{DB: pool(t, dir, "staging", "auth")}}, p.config())
	if err != nil {
		t.Fatal(err)
	}
	handler.(*oidcTeam).client.Transport = p.server.Client().Transport
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.Config.Handler = handler
	s.StartTLS()
	t.Cleanup(s.Close)
	return s, p, migrate
}

func TestOIDCCallback(t *testing.T) {
	s, p, migration := oidcServer(t)
	app := s.Config.Handler.(*oidcTeam)
	send := func(method, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, p.origin+path, nil)
		if method == "POST" {
			r.Header.Set("Origin", p.origin)
			r.Header.Set("X-Workngn-Login", "1")
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	begin := func() (*http.Cookie, string) {
		t.Helper()
		r := send("POST", "/auth/start")
		var out struct{ URL string }
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &out) != nil || !strings.HasPrefix(out.URL, p.server.URL+"/authorize?") {
			t.Fatal("cannot begin")
		}
		cookie := r.Result().Cookies()[0]
		if cookie.SameSite != http.SameSiteLaxMode || !cookie.HttpOnly || !cookie.Secure || cookie.Path != "/" || cookie.MaxAge != 120 {
			t.Fatal("wrong cookie")
		}
		req, _ := http.NewRequestWithContext(t.Context(), "POST", out.URL, strings.NewReader("as=first"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		client := *p.server.Client()
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		res, err := client.Do(req)
		if err != nil {
			t.Fatal("provider unavailable")
		}
		res.Body.Close()
		if res.StatusCode != 303 {
			t.Fatal("provider rejected request")
		}
		return cookie, strings.TrimPrefix(res.Header.Get("Location"), p.origin)
	}
	denied := func(r *httptest.ResponseRecorder) {
		t.Helper()
		if r.Code != 303 || r.Header().Get("Location") != "/auth/failed" || r.Header().Get("Referrer-Policy") != "no-referrer" || r.Body.Len() != 0 {
			t.Fatal("callback did not fail closed")
		}
		for _, c := range r.Result().Cookies() {
			if c.MaxAge >= 0 {
				t.Fatal("granted session")
			}
		}
	}
	for _, invalid := range []string{"wrong-key", "expired", "iss", "aud", "other-audience", "alg", "nonce", "sub", "azp", "redirect"} {
		p.mu.Lock()
		p.invalid = invalid
		p.mu.Unlock()
		cookie, path := begin()
		denied(send("GET", path, cookie))
		denied(send("GET", path, cookie))
	}
	p.mu.Lock()
	p.invalid = ""
	p.mu.Unlock()
	for _, path := range []string{"/api/sign-in", "/auth/start?next=untrusted"} {
		if send("POST", path).Code < 400 {
			t.Fatal("unexpected alternative sign-in")
		}
	}
	for _, header := range []string{"Origin", "Sec-Fetch-Site", "X-Workngn-Login"} {
		r := httptest.NewRequest("POST", p.origin+"/auth/start", nil)
		r.Header.Set("Origin", p.origin)
		r.Header.Set("X-Workngn-Login", "1")
		r.Header.Set(header, "cross-site")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != 403 || len(w.Result().Cookies()) > 0 {
			t.Fatal("unbound initiation")
		}
	}
	p.mu.Lock()
	before := p.calls
	p.mu.Unlock()
	first, path := begin()
	second, _ := begin()
	denied(send("GET", path))
	denied(send("GET", path, second))
	denied(send("GET", path, first, first))
	denied(send("GET", path+"&code=duplicate", first))
	expired, old := begin()
	app.mu.Lock()
	v := app.pending[expired.Value]
	v.expires = time.Now().Add(-time.Second)
	app.pending[expired.Value] = v
	app.mu.Unlock()
	denied(send("GET", old, expired))
	cancelled, cancelPath := begin()
	denied(send("GET", cancelPath+"&error=access_denied", cancelled))
	denied(send("GET", cancelPath, cancelled))
	wrong, wrongPath := begin()
	denied(send("GET", wrongPath+"&iss=another", wrong))
	p.mu.Lock()
	if p.calls != before {
		t.Fatal("exchanged code without a bound login")
	}
	p.mu.Unlock()
	var n int
	if err := migration.QueryRow(t.Context(), "SELECT count(*) FROM hosted.sessions").Scan(&n); err != nil || n != 0 {
		t.Fatal("unexpected session")
	}
	// Reuse the subject at another issuer. No global identity linking.
	executeSQL(t, migration, "SELECT hosted.issue('https://other.invalid','first','synthetic-reference'); UPDATE hosted.sessions SET active=false")
	first, path = begin()
	ok := send("GET", path, first)
	if ok.Code != 303 || ok.Header().Get("Location") != "/team/" || ok.Body.Len() != 0 {
		t.Fatal("no clean redirect")
	}
	denied(send("GET", path, first))
	if send("POST", "/auth/start", ok.Result().Cookies()...).Code != 403 {
		t.Fatal("replaced an active account")
	}
	if err := migration.QueryRow(t.Context(), "SELECT count(DISTINCT user_id) FROM hosted.identities WHERE subject='first'").Scan(&n); err != nil || n != 2 {
		t.Fatal("linked different issuers")
	}
	if err := migration.QueryRow(t.Context(), "SELECT count(*) FROM hosted.sessions WHERE active").Scan(&n); err != nil || n != 1 {
		t.Fatal("callback replay")
	}
}

func TestOIDCConfiguration(t *testing.T) {
	s, p, _ := oidcServer(t)
	app := s.Config.Handler.(*oidcTeam)
	for _, mutate := range []func(*OIDCConfig){
		func(c *OIDCConfig) { c.Issuer = "http://issuer.invalid" },
		func(c *OIDCConfig) { c.PublicKey = nil },
		func(c *OIDCConfig) { c.AuthorizationURL = "https://unrelated.invalid/login" },
		func(c *OIDCConfig) { c.TokenURL += "?extra=value" },
		func(c *OIDCConfig) { c.ClientID = "" },
		func(c *OIDCConfig) {
			c.Issuer = p.origin
			c.AuthorizationURL = p.origin + "/authorize"
			c.TokenURL = p.origin + "/token"
		},
	} {
		cfg := p.config()
		mutate(&cfg)
		if _, err := OIDCTeam(app.api, cfg); err == nil {
			t.Fatal("unexpected issuer configuration accepted")
		}
	}
	api := app.api
	api.Issuer.Verify = fixtureVerify
	if _, err := OIDCTeam(api, p.config()); err == nil {
		t.Fatal("alternative verifier accepted")
	}
}
