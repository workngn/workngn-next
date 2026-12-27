package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const name = "stage-abcdefghijklmnopqrstuvwxyz.localhost"

func fixture(t *testing.T, dns string, lifetime time.Duration, handler http.HandlerFunc) server {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{dns}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(lifetime), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	raw, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(handler)
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.TLS = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{raw}, PrivateKey: key}}}
	s.StartTLS()
	t.Cleanup(s.Close)
	return server{fmt.Sprintf("https://%s:%d/team/", name, s.Listener.Addr().(*net.TCPAddr).Port), fmt.Sprintf("%x", sha256.Sum256(raw))}
}

func TestDestination(t *testing.T) {
	fail := func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected HTTP request") }
	config := fixture(t, name, time.Hour, fail)
	for _, bad := range []server{
		{config.Address, strings.Repeat("0", 64)},
		{config.Address + "?x", config.Fingerprint},
		{strings.Replace(config.Address, "https", "http", 1), config.Fingerprint},
		{strings.Replace(config.Address, ".localhost", ".localhost.test", 1), config.Fingerprint},
		{"https://" + name + ":65536/team/", config.Fingerprint},
		{"https://" + name + ":1023/team/", config.Fingerprint},
		{"https://user@" + name + ":8888/team/", config.Fingerprint},
		fixture(t, "other.localhost", time.Hour, fail),
		fixture(t, name, -time.Minute, fail),
	} {
		if _, err := connect(t.Context(), bad); err == nil {
			t.Fatal("accepted invalid endpoint")
		}
	}
	c, err := connect(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer c.client.CloseIdleConnections()
	for _, path := range []string{"/api/workspaces/list?x", "/api/runners/approve", "/api/account/export", "/api/account/review", "/api/account/close", "/api/ownership/review", "/api/ownership/accept", "/api/ownership/offer", "/api/ownership/decline", "/api/ownership/cancel", "/stage/pair", "/api/workspace", "//other.invalid", "/api/../api/workspaces/list"} {
		if c.post(t.Context(), request{Path: path, Body: "{}", CSRF: strings.Repeat("a", 43)}).Status != 503 {
			t.Fatal("accepted invalid request")
		}
	}
	c.expires = time.Now().Add(-time.Minute)
	if c.post(t.Context(), request{Path: "/api/session/resume", Body: "{}"}).Status != 503 {
		t.Fatal("used expired connection")
	}
}

func TestSessionIsolation(t *testing.T) {
	var expired atomic.Bool
	redirect := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed redirect") }))
	defer redirect.Close()
	t.Setenv("HTTPS_PROXY", redirect.URL)
	config := fixture(t, name, time.Hour, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "https://"+r.Host || r.TLS.ServerName != name || r.Method != "POST" || !strings.HasPrefix(r.RemoteAddr, "127.0.0.1:") {
			t.Error("wrong origin")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/sign-in":
			http.SetCookie(w, &http.Cookie{Name: "__Host-workngn", Value: "test-only", Secure: true, HttpOnly: true, Path: "/"})
		case "/api/session/resume":
			if _, err := r.Cookie("__Host-workngn"); err != nil || expired.Load() {
				w.WriteHeader(403)
				return
			}
		case "/api/workspaces/list":
			http.Redirect(w, r, redirect.URL, 307)
			return
		default:
			t.Error("unexpected path")
		}
		io.WriteString(w, "{}")
	})
	open := func() *connection {
		c, err := connect(t.Context(), config)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.client.CloseIdleConnections)
		return c
	}
	a, b := open(), open()
	status := func(c *connection, path string) int {
		result := c.post(t.Context(), request{Path: "/api/" + path, Body: "{}", CSRF: strings.Repeat("a", 43)})
		if result.Body != "{}" {
			t.Fatal("unexpected body")
		}
		return result.Status
	}
	if status(a, "sign-in") != 200 || status(a, "session/resume") != 200 || status(b, "session/resume") != 403 || status(a, "workspaces/list") != 503 {
		t.Fatal("isolation failed")
	}
	expired.Store(true)
	if status(a, "session/resume") != 403 {
		t.Fatal("expired account retained access")
	}
}
