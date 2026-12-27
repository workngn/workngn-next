// Command workngn-team-bridge provides one isolated Mac team window's private
// transport. No personal workspace, filesystem credentials or proxy settings.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"regexp"
	"strconv"
	"sync"
	"time"
)

type server struct{ Address, Fingerprint string }
type request struct {
	ID               int
	Path, Body, CSRF string
	Cancel           bool
}
type reply struct {
	ID, Status int
	Body       string
}
type connection struct {
	expires time.Time
	origin  string
	client  *http.Client
}

var address = regexp.MustCompile(`^https://(stage-[a-z2-7]{26}\.localhost):([1-9][0-9]{3,4})/team/$`)
var fingerprint = regexp.MustCompile(`^[a-f0-9]{64}$`)
var csrf = regexp.MustCompile(`^[a-zA-Z0-9_-]{43}$`)
var routes = regexp.MustCompile(`^/api/(sign-in|sign-out|session/resume|workspaces/(create|list|usage)|invite-requests/(create|read|revoke|confirm)|invites/(create|read|revoke|accept)|members/(directory|list|name|remove)|channels/(create|list)|messages/(create|list)|reactions/(list|set)|direct/(open|send|list|messages)|tickets/(list|activity|checklists|create|edit|from-message|read|source|triage))$`)
var unavailable = errors.New("cannot verify this local team server")

func connect(ctx context.Context, s server) (*connection, error) {
	m := address.FindStringSubmatch(s.Address)
	if m == nil || !fingerprint.MatchString(s.Fingerprint) {
		return nil, unavailable
	}
	port, _ := strconv.Atoi(m[2])
	if port < 1024 || port > 65535 {
		return nil, unavailable
	}
	endpoint := "127.0.0.1:" + m[2]
	authority := m[1] + ":" + m[2]
	dial := net.Dialer{Timeout: 5 * time.Second}
	// The first handshake MUST fail verification against an empty trust
	// store. No HTTP request or account data is sent during discovery.
	config := &tls.Config{MinVersion: tls.VersionTLS13, ServerName: m[1], RootCAs: x509.NewCertPool()}
	probe, err := (&tls.Dialer{NetDialer: &dial, Config: config}).DialContext(ctx, "tcp4", endpoint)
	if probe != nil {
		probe.Close()
	}
	var failure *tls.CertificateVerificationError
	if !errors.As(err, &failure) || len(failure.UnverifiedCertificates) != 1 {
		return nil, unavailable
	}
	leaf := failure.UnverifiedCertificates[0]
	if fmt.Sprintf("%x", sha256.Sum256(leaf.Raw)) != s.Fingerprint || leaf.IsCA || len(leaf.DNSNames) != 1 || leaf.DNSNames[0] != m[1] || leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature) != nil {
		return nil, unavailable
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	if _, err = leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: m[1]}); err != nil {
		return nil, unavailable
	}
	trusted := &tls.Config{MinVersion: tls.VersionTLS13, ServerName: m[1], RootCAs: roots, VerifyConnection: func(c tls.ConnectionState) error {
		if len(c.VerifiedChains) == 0 || len(c.PeerCertificates) != 1 || !c.PeerCertificates[0].Equal(leaf) {
			return unavailable
		}
		return nil
	}}
	// Verify possession of the pinned key in a complete handshake before
	// showing the team sign-in page, including when the first request is idle.
	verified, err := (&tls.Dialer{NetDialer: &dial, Config: trusted}).DialContext(ctx, "tcp4", endpoint)
	if err != nil {
		return nil, unavailable
	}
	verified.Close()
	transport := &http.Transport{TLSClientConfig: trusted, DisableCompression: true, TLSHandshakeTimeout: 5 * time.Second, MaxResponseHeaderBytes: 32 << 10,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != authority {
				return nil, unavailable
			}
			return dial.DialContext(ctx, "tcp4", endpoint)
		}}
	jar, _ := cookiejar.New(nil)
	return &connection{expires: leaf.NotAfter, origin: "https://" + authority, client: &http.Client{Transport: transport, Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return unavailable }}}, nil
}

func (c *connection) post(ctx context.Context, in request) (out reply) {
	out = reply{in.ID, 503, "{}"}
	if !time.Now().Before(c.expires) {
		return
	}
	pair := in.Path == "/stage/pair"
	body := []byte(in.Body)
	headers := http.Header{}
	if pair {
		decoded, err := base64.StdEncoding.DecodeString(in.Body)
		if err != nil || len(decoded) != 32 || in.CSRF != "" {
			return
		}
		body = decoded
		headers.Set("Content-Type", "application/octet-stream")
		headers.Set("X-Workngn-Pair", "1")
	} else {
		if !routes.MatchString(in.Path) || len(body) > 256<<10 || !json.Valid(body) {
			return
		}
		headers.Set("Content-Type", "application/json")
		switch in.Path {
		case "/api/session/resume":
			headers.Set("X-Workngn-Resume", "1")
		case "/api/sign-in":
		default:
			if !csrf.MatchString(in.CSRF) {
				return
			}
			headers.Set("X-Workngn-CSRF", in.CSRF)
		}
	}
	headers.Set("Origin", c.origin)
	headers.Set("Sec-Fetch-Site", "same-origin")
	req, err := http.NewRequestWithContext(ctx, "POST", c.origin+in.Path, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header = headers
	res, err := c.client.Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		switch res.StatusCode {
		case 400, 403, 408, 409, 429:
			out.Status = res.StatusCode
		}
		return
	}
	if res.Header.Get("Content-Type") != "application/json" {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, (8<<20)+1))
	if err != nil || len(raw) > 8<<20 || !json.Valid(raw) {
		return
	}
	return reply{in.ID, 200, string(raw)}
}

func run(in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	var s server
	if !scanner.Scan() || json.Unmarshal(scanner.Bytes(), &s) != nil {
		return unavailable
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 7*time.Second)
	client, err := connect(startup, s)
	cancel()
	if err != nil {
		return err
	}
	defer client.client.CloseIdleConnections()
	enc := json.NewEncoder(out)
	if enc.Encode(reply{Status: 200}) != nil {
		return unavailable
	}
	var mu sync.Mutex
	pending := map[int]context.CancelFunc{}
	for scanner.Scan() {
		var r request
		if json.Unmarshal(scanner.Bytes(), &r) != nil || r.ID <= 0 {
			return unavailable
		}
		mu.Lock()
		if r.Cancel {
			if cancel := pending[r.ID]; cancel != nil {
				cancel()
			}
			mu.Unlock()
			continue
		}
		if pending[r.ID] != nil || len(pending) >= 16 {
			mu.Unlock()
			return unavailable
		}
		timeout := 16 * time.Second
		if r.Path == "/stage/pair" {
			timeout = 125 * time.Second
		}
		active, cancel := context.WithTimeout(ctx, timeout)
		pending[r.ID] = cancel
		mu.Unlock()
		go func() {
			defer cancel()
			result := client.post(active, r)
			mu.Lock()
			defer mu.Unlock()
			delete(pending, r.ID)
			if enc.Encode(result) != nil {
				stop()
			}
		}()
	}
	return scanner.Err()
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "-bundle" {
		if bundle() != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) != 1 || run(os.Stdin, os.Stdout) != nil {
		os.Exit(1)
	}
}
