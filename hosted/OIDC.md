# Sign in to a staging team with OpenID Connect

This is an optional HTTPS handler in the hosted Go module. It starts no
service. The Mac app, [disposable stage](STAGING.md) and [restartable
local exercise](LOCAL.md) keep their existing sign-in paths. They never
contact an identity provider. The rehearsal below uses two synthetic
accounts in a test-only provider on loopback.

## Run the rehearsal

Start in `hosted` on a development Mac with PostgreSQL 19 tools on PATH
and the project's headless Playwright setup. No identity provider account,
credentials or registration are needed. Once dependencies are installed,
the tests work offline.

```sh
go mod verify
go test -race -count=1 -tags teamsmoke -run '^TestOIDC' .
```

The browser test runs independent Chromium and WebKit sessions. Both
identities claim the same email address. Only the first can see its
workspace. After forced database expiry and then revocation, a fresh
sign-in returns that person to the saved workspace. Changing accounts
after sign-out hides the first person's work. The fixture has no listener
outside the test. Never install the test certificate on the Mac.

## Integration boundary

Use one dedicated HTTPS host for the application and a **different
hostname** for the issuer. Keep all ports of the application host under
the same control. The handler below owns the complete application origin.
It includes the browser, API and callback. It rejects an additional
proof verifier and disables `/api/sign-in`. Do not combine it with an
operator pairing service, a test sign-in module or local runner endpoints.

```go
handler, err := hosteddb.OIDCTeam(hosteddb.API{
    Gate:   hosteddb.Gate{Host: appHost},
    Store:  hosteddb.Store{DB: runtimePool},
    Issuer: hosteddb.Issuer{DB: identityPool},
}, hosteddb.OIDCConfig{
    Issuer:           issuerURL,
    ClientID:         publicClientID,
    AuthorizationURL: authorizationEndpoint,
    TokenURL:         tokenEndpoint,
    PublicKey:        pinnedRSAKey,
})
```

Supply trusted configuration at startup. Stop on any error. Keep the
[identity and runtime roles separate](README.md#database-roles-and-migration).
Use a separate database from local exercises. The application host
includes any non-default port. Never construct the host, issuer,
endpoints or signing key from request data, forwarded headers or a token.
Both HTTPS endpoints must use the issuer's exact host and port.
There is no discovery, dynamic key lookup or alternate sign-in fallback.

This narrow profile needs an OpenID Connect public client supporting
authorization code flow, S256 PKCE and a query response to exactly
`https://APP_HOST/auth/callback`. It requests only `openid`. It uses
a pinned RS256 signing key of at least 2048 bits. Pinning and rotation
are operator responsibilities. Rotate by replacing the verified public
key and restarting the handler. Outstanding sign-ins must start over.

## How a session starts

1. **Sign in** sends a same-origin POST to `/auth/start` with the
   `X-Workngn-Login` marker. A current session must sign out first. The
   handler holds at most 64 pending requests for two minutes each. A
   host-only Secure, HttpOnly, SameSite=Lax cookie binds the browser to
   one pending exchange. It carries no workspace access.
2. The browser visits the configured authorization endpoint. The
   [OAuth 2.0 package](https://pkg.go.dev/golang.org/x/oauth2#S256ChallengeOption)
   generates the verifier and S256 challenge. The verifier stays on the
   server. The callback checks browser binding and state, consumes the
   request once, then exchanges the code server-side without redirects.
3. [go-oidc](https://pkg.go.dev/github.com/coreos/go-oidc/v3/oidc#StaticKeySet)
   verifies the ID token against the configured signing key. The handler
   requires the exact issuer, one client audience, a matching authorized
   party if present, a fresh issuance time, valid expiry, the same nonce
   and a subject. Only issuer and subject identify an account. Roles come
   from the workspace database. Email and display names grant no access.
4. Success redirects to `/team/` with the usual [one-hour session
   cookies](HTTP.md#browser-session). The team browser obtains its
   request proof through session resume. Failure goes to a fixed retry
   page. Neither redirect includes the code or provider response.
   Never log request URLs, cookies, response headers or token exchange
   errors. Authorization codes and state can appear in callback queries.

## Limits

Workngn sign-out revokes the application session. It does not sign out
the identity provider. The handler discards provider tokens after
verification. It has no refresh, provider logout notification or
continuous account check. Revoking access at the provider alone cannot
end an existing application session. Database session expiry, revocation
and workspace removal still apply to each protected request.

The pending state lives in one process. Restarting clears that state and
does not invalidate already issued hosted sessions. Production identity
configuration, proxy and log controls, distributed coordination, external
provider interoperability, key rotation operations and abuse controls
still need independent review. No real provider has been tested here.
