// Command workngn-team serves one preconfigured, loopback-only HTTPS stage.
// It never initializes a database, changes grants or runs a migration.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	hosteddb "github.com/workngn/workngn-next/hosted"
)

var errDatabase = errors.New("database unavailable or not approved. Check the private socket, SCRAM logins, schema, roles and recovery approval")

func pool(ctx context.Context, d *os.Root, c settings, role, file string) (*pgxpool.Pool, error) {
	dir, err := os.Stat(c.socket)
	resolved, problem := filepath.EvalSymlinks(c.socket)
	if err != nil || problem != nil || resolved != c.socket || !dir.IsDir() || dir.Mode().Perm()&0027 != 0 {
		return nil, errDatabase
	}
	b, err := readPrivate(d, file)
	if err != nil {
		return nil, badConfig
	}
	defer clear(b)
	password := strings.TrimSuffix(string(b), "\n")
	if password == "" || strings.ContainsAny(password, "\r\n\x00") {
		return nil, badConfig
	}
	// Parse only a constant. The actual settings never enter a DSN.
	cfg, err := pgxpool.ParseConfig("host=/var/empty user=unconfigured dbname=unconfigured sslmode=disable require_auth=scram-sha-256")
	if err != nil {
		return nil, errDatabase
	}
	pg := cfg.ConnConfig
	pg.Host, pg.Port, pg.Database, pg.User, pg.Password = c.socket, c.port, c.database, role, password
	pg.ConnectTimeout = 3 * time.Second
	cfg.MaxConns = 8
	pg.RuntimeParams = map[string]string{"search_path": "pg_catalog", "statement_timeout": "10000", "lock_timeout": "3000"}
	if pg.TLSConfig != nil || len(pg.Fallbacks) != 0 || pg.RequireAuth != "scram-sha-256" {
		return nil, errDatabase
	}
	cfg.PrepareConn = func(ctx context.Context, conn *pgx.Conn) (bool, error) {
		probe, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		var ok bool
		err := conn.QueryRow(probe, `SELECT current_user=session_user AND session_user=$1::name
   AND current_setting('row_security')='on'
   AND workngn_service.ready_v18($2,$3,$4,$5,$6)`, role, c.host, c.oidc.Issuer, c.oidc.ClientID, c.runtime, c.identity).Scan(&ok)
		if err != nil || !ok {
			return false, errDatabase
		}
		return true, nil
	}
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errDatabase
	}
	return p, nil
}

func run(ctx context.Context, dir string) error {
	d, c, err := load(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	app, err := pool(ctx, d, c, c.runtime, "runtime.pass")
	if err != nil {
		return err
	}
	defer app.Close()
	auth, err := pool(ctx, d, c, c.identity, "identity.pass")
	if err != nil {
		return err
	}
	defer auth.Close()
	handler, err := hosteddb.OIDCTeam(hosteddb.API{Gate: hosteddb.Gate{Host: c.host}, Store: hosteddb.Store{DB: app}, Issuer: hosteddb.Issuer{DB: auth}}, c.oidc)
	if err != nil {
		return badConfig
	}
	ready := func(parent context.Context) bool {
		probe, cancel := context.WithTimeout(parent, 4*time.Second)
		defer cancel()
		return ctx.Err() == nil && time.Now().Before(c.certificate.Leaf.NotAfter) && app.Ping(probe) == nil && auth.Ping(probe) == nil
	}
	if !ready(ctx) {
		return errDatabase
	}
	name, port, _ := net.SplitHostPort(c.host)
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return errors.New("cannot bind private HTTPS listener")
	}
	defer listener.Close()
	server := http.Server{ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 12 * time.Second, WriteTimeout: 25 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384,
		ErrorLog: log.New(io.Discard, "", 0),
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
			if h.ServerName != name {
				return nil, badConfig
			}
			return &c.certificate, nil
		}},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			if r.Host != c.host || r.TLS == nil || r.TLS.ServerName != name {
				w.WriteHeader(403)
				return
			}
			if r.URL.Path == "/readyz" {
				if r.Method != "GET" || r.URL.RequestURI() != "/readyz" {
					w.WriteHeader(404)
					return
				}
				if !ready(r.Context()) {
					w.WriteHeader(503)
					return
				}
				w.WriteHeader(204)
				return
			}
			// Active requests recheck on every pool acquisition. Also guard
			// static assets and identity redirects when the service is paused.
			if !ready(r.Context()) {
				w.WriteHeader(503)
				return
			}
			handler.ServeHTTP(w, r)
		})}
	done := make(chan error, 1)
	go func() { done <- server.ServeTLS(listener, "", "") }()
	defer server.Close()
	fmt.Println("Team staging ready on loopback. Open the configured HTTPS host at /team/.")
	select {
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if server.Shutdown(stop) != nil {
			return errors.New("shutdown timed out. Check pending operations")
		}
		return nil
	case <-done:
		return errors.New("HTTPS listener stopped unexpectedly")
	}
}

func main() {
	if len(os.Args) != 3 || os.Args[1] != "-config" {
		fmt.Fprintln(os.Stderr, "Usage: workngn-team -config /absolute/private/directory")
		os.Exit(2)
	}
	// Do not inherit database destinations, credentials, proxies or CA overrides.
	os.Clearenv()
	os.Setenv("HOME", "/var/empty")
	os.Setenv("PGPASSFILE", os.DevNull)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	err := run(ctx, os.Args[2])
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
