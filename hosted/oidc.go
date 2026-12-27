package hosteddb

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/workngn/workngn-next/internal/hosted"
	"golang.org/x/oauth2"
)

// OIDCConfig is trusted operator configuration for a single HTTPS issuer.
// Register a public client with an exact /auth/callback redirect and PKCE.
// The signing key is supplied out of band. No discovery or key fetching.
type OIDCConfig struct {
	Issuer, ClientID, AuthorizationURL, TokenURL string
	PublicKey                                    *rsa.PublicKey
	// ProviderRoots optionally replaces system TLS roots for this token endpoint only.
	ProviderRoots *x509.CertPool
}

type loginFlow struct {
	state, nonce, verifier string
	expires                time.Time
}
type oidcTeam struct {
	api      API
	browser  http.Handler
	issuer   string
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	client   *http.Client
	mu       sync.Mutex
	pending  map[string]loginFlow
}

const flowCookie = "__Host-workngn-login"
const loginLifetime = 2 * time.Minute
const oidcModule = `export default async function identify() {
  const response = await fetch("/auth/start", {
    method: "POST", headers: {"X-Workngn-Login":"1"}, mode: "same-origin",
    credentials: "same-origin", cache: "no-store", redirect: "error"
  });
  if (!response.ok) throw response.status;
  const {url} = await response.json();
  location.replace(url);
}`

func trustedEndpoint(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.String() != raw || strings.HasSuffix(u.Hostname(), ".") || strings.ContainsAny(raw, "\\\r\n\t ") {
		return nil
	}
	return u
}

// OIDCTeam serves /team/, /api/ and /auth/ on one dedicated HTTPS host.
// It never listens. Use separate runtime and identity pools. No additional
// proof verifier, runner backend or local staging routes may be installed.
func OIDCTeam(api API, c OIDCConfig) (http.Handler, error) {
	origin := "https://" + api.Gate.Host
	rp, provider, auth, token := trustedEndpoint(origin), trustedEndpoint(c.Issuer), trustedEndpoint(c.AuthorizationURL), trustedEndpoint(c.TokenURL)
	if api.Issuer.DB == nil || api.Store.DB == nil || api.Issuer.DB == api.Store.DB || api.Issuer.Verify != nil || api.Runners != nil ||
		rp == nil || rp.Host != api.Gate.Host || provider == nil || auth == nil || token == nil || strings.EqualFold(rp.Hostname(), provider.Hostname()) ||
		provider.Host != auth.Host || provider.Host != token.Host || auth.Path == token.Path || auth.Path == "" || token.Path == "" ||
		c.ClientID == "" || strings.TrimSpace(c.ClientID) != c.ClientID || c.PublicKey == nil || c.PublicKey.N == nil || c.PublicKey.N.BitLen() < 2048 {
		return nil, errors.New("invalid staging OIDC configuration")
	}
	keys := &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{c.PublicKey}}
	return &oidcTeam{api: api, browser: TeamBrowser(api.Gate.Host, oidcModule), issuer: c.Issuer,
		oauth: oauth2.Config{ClientID: c.ClientID, RedirectURL: origin + "/auth/callback", Scopes: []string{oidc.ScopeOpenID},
			Endpoint: oauth2.Endpoint{AuthURL: c.AuthorizationURL, TokenURL: c.TokenURL, AuthStyle: oauth2.AuthStyleInParams}},
		verifier: oidc.NewVerifier(c.Issuer, keys, &oidc.Config{ClientID: c.ClientID, SupportedSigningAlgs: []string{oidc.RS256}}),
		client: &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: c.ProviderRoots}},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		pending: map[string]loginFlow{}}, nil
}

func (s *oidcTeam) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	if r.Host != s.api.Gate.Host || r.TLS == nil || r.URL.EscapedPath() != r.URL.Path {
		w.WriteHeader(403)
		return
	}
	switch {
	case strings.HasPrefix(r.URL.Path, "/team/"):
		s.browser.ServeHTTP(w, r)
		return
	case strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/sign-in":
		s.api.ServeHTTP(w, r)
		return
	}
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
	switch {
	case r.URL.Path == "/auth/start" && r.Method == "POST":
		s.start(w, r)
	case r.URL.Path == "/auth/callback" && r.Method == "GET":
		target := "/auth/failed"
		if s.callback(w, r) {
			target = "/team/"
		}
		h.Set("Location", target)
		w.WriteHeader(http.StatusSeeOther)
	case r.URL.RequestURI() == "/auth/failed" && r.Method == "GET":
		h.Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<!doctype html><html lang="en"><title>Sign-in stopped</title><h1>Sign-in stopped</h1><p>Return to the <a href="/team/">team workspace</a> to try again.</p></html>`)
	default:
		w.WriteHeader(404)
	}
}

func loginCookie(value string, age int) *http.Cookie {
	c := sessionCookie(flowCookie, value, age)
	c.SameSite = http.SameSiteLaxMode
	return c
}

func (s *oidcTeam) start(w http.ResponseWriter, r *http.Request) {
	exact := func(name, want string) bool { v := r.Header.Values(name); return len(v) == 1 && v[0] == want }
	old := r.CookiesNamed(flowCookie)
	if r.URL.RequestURI() != "/auth/start" || r.ContentLength != 0 || len(old) > 1 || !exact("Origin", "https://"+s.api.Gate.Host) ||
		!exact("X-Workngn-Login", "1") || len(r.Header.Values("Sec-Fetch-Site")) != 0 && !exact("Sec-Fetch-Site", "same-origin") {
		w.WriteHeader(403)
		return
	}
	// Another tab may have established a session since this tab last loaded.
	// Require sign-out first, but let an expired session start over.
	sid, recovery := r.CookiesNamed(cookieName), r.CookiesNamed(recoveryName)
	if len(sid) > 1 || len(recovery) > 1 {
		w.WriteHeader(403)
		return
	}
	if len(sid) == 1 && len(recovery) == 1 {
		err := s.api.Store.withSession(r.Context(), reference(sid[0].Value, requestProof(recovery[0].Value)), nil)
		if !errors.Is(err, hosted.ErrDenied) {
			w.WriteHeader(403)
			return
		}
	}
	now := time.Now()
	key := nonce()
	flow := loginFlow{state: nonce(), nonce: nonce(), verifier: oauth2.GenerateVerifier(), expires: now.Add(loginLifetime)}
	s.mu.Lock()
	for k, v := range s.pending {
		if !now.Before(v.expires) {
			delete(s.pending, k)
		}
	}
	if len(old) == 1 {
		delete(s.pending, old[0].Value)
	}
	if len(s.pending) >= 64 {
		s.mu.Unlock()
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	s.pending[key] = flow
	s.mu.Unlock()
	http.SetCookie(w, loginCookie(key, int(loginLifetime/time.Second)))
	w.Header().Set("Content-Type", "application/json")
	location := s.oauth.AuthCodeURL(flow.state, oidc.Nonce(flow.nonce), oauth2.S256ChallengeOption(flow.verifier))
	json.NewEncoder(w).Encode(map[string]string{"url": location})
}

func (s *oidcTeam) callback(w http.ResponseWriter, r *http.Request) bool {
	cookies := r.CookiesNamed(flowCookie)
	if len(cookies) != 1 || len(r.URL.RawQuery) > 8192 {
		return false
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q["state"]) != 1 {
		return false
	}
	key := cookies[0].Value
	s.mu.Lock()
	flow, ok := s.pending[key]
	if !ok || q.Get("state") != flow.state {
		s.mu.Unlock()
		return false
	}
	delete(s.pending, key)
	s.mu.Unlock()
	http.SetCookie(w, loginCookie("", -1))
	if !time.Now().Before(flow.expires) || len(q["code"]) != 1 || q.Get("code") == "" || q.Has("error") ||
		q.Has("iss") && (len(q["iss"]) != 1 || q.Get("iss") != s.issuer) {
		return false
	}
	ctx, cancel := context.WithDeadline(r.Context(), flow.expires)
	defer cancel()
	ctx = context.WithValue(ctx, oauth2.HTTPClient, s.client)
	tok, err := s.oauth.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(flow.verifier))
	if err != nil {
		return false
	}
	raw, _ := tok.Extra("id_token").(string)
	id, err := s.verifier.Verify(ctx, raw)
	if err != nil || id.Issuer != s.issuer || len(id.Audience) != 1 || id.Audience[0] != s.oauth.ClientID ||
		id.Nonce != flow.nonce || id.Subject == "" || strings.TrimSpace(id.Subject) != id.Subject || len(id.Subject) > 255 ||
		id.IssuedAt.Before(flow.expires.Add(-loginLifetime-time.Minute)) || id.IssuedAt.After(time.Now().Add(time.Minute)) ||
		!id.Expiry.After(id.IssuedAt) || id.AccessTokenHash != "" && id.VerifyAccessToken(tok.AccessToken) != nil {
		return false
	}
	var claims struct {
		AuthorizedParty *string `json:"azp"`
	}
	if id.Claims(&claims) != nil || claims.AuthorizedParty != nil && *claims.AuthorizedParty != s.oauth.ClientID {
		return false
	}
	recovery := nonce()
	cookie, err := s.api.Issuer.issueSubject(ctx, Subject{Issuer: id.Issuer, ID: id.Subject}, requestProof(recovery))
	if err != nil {
		return false
	}
	http.SetCookie(w, cookie)
	http.SetCookie(w, sessionCookie(recoveryName, recovery, cookie.MaxAge))
	return true
}
