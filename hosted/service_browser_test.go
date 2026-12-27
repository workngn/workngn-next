//go:build teamsmoke

package hosteddb

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestOIDCServiceBrowser(t *testing.T) {
	ctx := t.Context()

	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil || os.Chmod(root, 0700) != nil {
		t.Fatal("private directory")
	}
	save := func(name string, body []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(root, "workngn-team")
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/workngn-team").CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	socket, admin, owner, _ := stagingDB(t)
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	const name = "team-oidc.localhost"
	host := strings.Replace(addr, "127.0.0.1", name, 1)
	p := newProviderFixture(t, "https://"+host)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{name}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	fixtureKey, _ := x509.MarshalPKCS8PrivateKey(key)
	providerKey, _ := x509.MarshalPKIXPublicKey(&p.key.PublicKey)
	save("server-key.pem", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: fixtureKey}))
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	save("server.pem", cert)
	save("issuer-key.pem", pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: providerKey}))
	save("issuer-ca.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: p.server.Certificate().Raw}))
	dir, err := filepath.EvalSymlinks(socket)
	if err != nil {
		t.Fatal(err)
	}
	settings, _ := json.Marshal(map[string]string{
		"host": host, "socket": dir, "port": "5432", "database": "staging", "runtime": "app", "identity": "auth",
		"issuer": p.config().Issuer, "client": p.config().ClientID, "authorize": p.config().AuthorizationURL, "token": p.config().TokenURL, "roots": "private"})
	save("team.json", settings)
	// Test-only random SCRAM credentials. Never log the SQL, values or client output.
	runtimeSecret, identitySecret := nonce(), nonce()
	save("runtime.pass", []byte(runtimeSecret))
	save("identity.pass", []byte(identitySecret))
	if _, err := admin.Exec(ctx, "SET password_encryption='scram-sha-256'; ALTER ROLE app PASSWORD '"+runtimeSecret+"'; ALTER ROLE auth PASSWORD '"+identitySecret+"'"); err != nil {
		t.Fatal("synthetic login setup")
	}
	bootstrap := pool(t, socket, "staging", "fixture")
	executeSQL(t, bootstrap, "GRANT EXECUTE ON FUNCTION pg_catalog.pg_control_system() TO migrator")
	guard, err := os.ReadFile("service/guard.sql")
	if err != nil {
		t.Fatal(err)
	}
	executeSQL(t, owner, string(guard))
	command := func(lifetime context.Context) *exec.Cmd {
		cmd := exec.CommandContext(lifetime, bin, "-config", root)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "PGHOST=invalid.invalid", "PGUSER=fixture", "PGPORT=1", "PGPASSWORD=ignored", "HTTPS_PROXY=http://invalid.invalid", "HOME=" + root}
		return cmd
	}
	reject := func(what string) {
		t.Helper()
		stop, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		cmd := command(stop)
		text, err := cmd.CombinedOutput()
		if err == nil || stop.Err() != nil || !strings.HasPrefix(string(text), "database unavailable or not approved.") || bytes.Contains(text, []byte(runtimeSecret)) || bytes.Contains(text, []byte(identitySecret)) {
			t.Fatal("expected clean startup refusal for", what)
		}
	}
	// The operator must approve the binding, and the service must use SCRAM.
	if _, err := owner.Exec(ctx, `INSERT INTO workngn_service.approval(cluster_id,database_id,host,issuer,client_id,runtime_login,identity_login,enabled)
 SELECT system_identifier,(SELECT oid FROM pg_database WHERE datname=current_database()),$1,$2,$3,'app','auth',true FROM pg_control_system()`, host, p.config().Issuer, p.config().ClientID); err != nil {
		t.Fatal(err)
	}
	reject("trust authentication")
	hba := filepath.Join(socket, "cluster", "pg_hba.conf")
	old, err := os.ReadFile(hba)
	if err != nil {
		t.Fatal(err)
	}
	if os.WriteFile(hba, append([]byte("local staging app,auth scram-sha-256\n"), old...), 0600) != nil {
		t.Fatal("fixture login configuration")
	}
	executeSQL(t, admin, "SELECT pg_reload_conf()")
	executeSQL(t, owner, "UPDATE workngn_service.approval SET enabled=false")
	reject("inactive installation")
	executeSQL(t, owner, "UPDATE workngn_service.approval SET enabled=true")
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(cert)
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, target string) (net.Conn, error) {
			if target != host {
				return nil, errors.New("unexpected address")
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp4", addr)
		},
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13}}}
	defer client.CloseIdleConnections()
	status := func(path string) int {
		res, err := client.Get(p.origin + path)
		if err != nil {
			return 0
		}
		defer res.Body.Close()
		return res.StatusCode
	}
	start := func() func() {
		t.Helper()
		cmd := command(ctx)
		var out bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &out
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		running := true
		stop := func() {
			if !running {
				return
			}
			running = false
			cmd.Process.Signal(syscall.SIGTERM)
			select {
			case err := <-done:
				if err != nil || !strings.HasPrefix(out.String(), "Team staging ready") || strings.Count(out.String(), "\n") != 1 {
					t.Error("unexpected shutdown or diagnostic")
				}
			case <-time.After(20 * time.Second):
				cmd.Process.Kill()
				t.Error("shutdown timed out")
			}
		}
		t.Cleanup(stop)
		for range 150 {
			select {
			case <-done:
				running = false
				t.Fatal("service rejected valid configuration")
			default:
			}
			if status("/readyz") == 204 {
				return stop
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatal("no readiness")
		return nil
	}
	stop := start()
	exerciseOIDCBrowser(t, p, owner)
	executeSQL(t, owner, "UPDATE workngn_service.approval SET enabled=false")
	if status("/team/") != 503 || status("/readyz") != 503 {
		t.Fatal("continued after maintenance pause")
	}
	stop()
	executeSQL(t, owner, "UPDATE workngn_service.approval SET enabled=true,cluster_id=cluster_id+1")
	reject("historical cluster approval")
	executeSQL(t, owner, "UPDATE workngn_service.approval SET cluster_id=cluster_id-1; INSERT INTO hosted.schema_version VALUES (19)")
	reject("unexpected schema")
	executeSQL(t, owner, "DELETE FROM hosted.schema_version WHERE version=19")
	executeSQL(t, admin, "GRANT workngn_identity TO app")
	reject("overlapping roles")
	executeSQL(t, admin, "REVOKE workngn_identity FROM app")
	stop = start()
	if status("/team/") != 200 {
		t.Fatal("restart")
	}
	stop()
	executeSQL(t, owner, "UPDATE workngn_service.approval SET simulate=true")
	reject("missing simulation")
	if _, err := owner.Exec(ctx, subscriptionFixture); err == nil {
		t.Fatal("installed while approved")
	}
	executeSQL(t, owner, "UPDATE workngn_service.approval SET enabled=false")
	executeSQL(t, owner, subscriptionFixture)
	executeSQL(t, owner, "UPDATE workngn_service.approval SET enabled=true,simulate=false")
	reject("unapproved simulation")
	executeSQL(t, owner, "UPDATE workngn_service.approval SET simulate=true")
	var space string
	if err := owner.QueryRow(ctx, "SELECT id FROM hosted.workspaces LIMIT 1").Scan(&space); err != nil {
		t.Fatal(err)
	}
	fixtureEvent{space, "e1", 1, "paid", "i1", "Test 3"}.expect(t, owner, "applied")
	stop = start()
	executeSQL(t, owner, "GRANT SELECT ON sandbox.events TO app")
	if status("/readyz") != 503 {
		t.Fatal("ledger grant accepted")
	}
	stop()
	executeSQL(t, owner, "REVOKE SELECT ON sandbox.events FROM app; ALTER TABLE hosted.workspaces DISABLE TRIGGER simulation_limit")
	reject("missing seat guard")
	executeSQL(t, owner, "UPDATE hosted.workspaces SET seat_limit=100 WHERE plan_name='Test 3'; ALTER TABLE hosted.workspaces ENABLE TRIGGER simulation_limit")
	reject("seat drift")
	executeSQL(t, owner, "UPDATE hosted.workspaces SET seat_limit=3 WHERE plan_name='Test 3'")
	stop = start()
	stop()
}
