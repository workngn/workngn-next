package hosteddb

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/workngn/workngn-next/internal/hosted"
)

const cookieName = "__Host-workngn"
const recoveryName = "__Host-workngn-recovery"

func sessionCookie(name, value string, age int) *http.Cookie {
	return &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: age}
}

// Neither cookie is the request proof. A separate random recovery value
// lets the server reproduce that proof without retaining it in storage.
func requestProof(recovery string) string {
	sum := sha256.Sum256([]byte("workngn/request/v1\x00" + recovery))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Subject must come from a trusted verifier after it validates the issuer,
// audience, signature, expiry and replay protections for the sign-in exchange.
type Subject struct{ Issuer, ID string }

// Issuer uses a dedicated identity pool. The ordinary ticket runtime cannot
// create an identity or issue a new session.
type Issuer struct {
	DB     *pgxpool.Pool
	Verify func(context.Context, string) (Subject, error)
}

// Session carries only the server-side digest. All access checks still require
// a live database lookup in the same transaction as the protected operation.
type Session struct{ ref string }

func reference(cookie, csrf string) Session {
	hash := sha256.Sum256([]byte(cookie + "." + csrf))
	return Session{base64.RawURLEncoding.EncodeToString(hash[:])}
}

func nonce() string {
	var data [32]byte
	rand.Read(data[:])
	return base64.RawURLEncoding.EncodeToString(data[:])
}

// SignIn returns a host-bound cookie and a separate value the client must
// keep in memory and supply with every request. Never put either in a URL.
func (i Issuer) SignIn(ctx context.Context, proof string) (*http.Cookie, string, error) {
	csrf := nonce()
	cookie, err := i.issue(ctx, proof, csrf)
	if err != nil {
		return nil, "", err
	}
	return cookie, csrf, nil
}

func (i Issuer) issue(ctx context.Context, proof, csrf string) (*http.Cookie, error) {
	if i.DB == nil || i.Verify == nil {
		return nil, hosted.ErrUnavailable
	}
	subject, err := i.Verify(ctx, proof)
	if err != nil || strings.TrimSpace(subject.Issuer) == "" || strings.TrimSpace(subject.ID) == "" {
		return nil, hosted.ErrDenied
	}
	return i.issueSubject(ctx, subject, csrf)
}

func (i Issuer) issueSubject(ctx context.Context, subject Subject, csrf string) (*http.Cookie, error) {
	cookie := sessionCookie(cookieName, nonce(), 3600)
	if _, err := i.DB.Exec(ctx, "SELECT hosted.issue($1,$2,$3)", subject.Issuer, subject.ID, reference(cookie.Value, csrf).ref); err != nil {
		var failure *pgconn.PgError
		if errors.As(err, &failure) && failure.Code == "P1003" {
			return nil, hosted.ErrDenied
		}
		return nil, hosted.ErrUnavailable
	}
	return cookie, nil
}

// Gate requires an explicitly configured HTTPS host and same-origin POSTs,
// including for reads. A structurally valid request alone grants no access.
type Gate struct{ Host string }

func (g Gate) Resolve(r *http.Request) (Session, error) {
	if g.Host == "" || r == nil || r.Method != http.MethodPost || r.TLS == nil || r.Host != g.Host {
		return Session{}, hosted.ErrDenied
	}
	origins := r.Header.Values("Origin")
	csrf := r.Header.Values("X-Workngn-CSRF")
	cookies := r.CookiesNamed(cookieName)
	if len(origins) != 1 || origins[0] != "https://"+g.Host || len(csrf) != 1 || len(csrf[0]) != 43 || len(cookies) != 1 || len(cookies[0].Value) != 43 {
		return Session{}, hosted.ErrDenied
	}
	return reference(cookies[0].Value, csrf[0]), nil
}

// SignOut invalidates the current session on the server. On success the
// caller can expire the cookie and discard the in-memory request value.
func (s Store) SignOut(ctx context.Context, session Session) error {
	if s.DB == nil {
		return hosted.ErrUnavailable
	}
	if session.ref == "" {
		return hosted.ErrDenied
	}
	var revoked bool
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := bind(ctx, tx, session.ref); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "SELECT hosted.revoke_session()").Scan(&revoked)
	})
	if err != nil {
		return hosted.ErrUnavailable
	}
	if !revoked {
		return hosted.ErrDenied
	}
	return nil
}
