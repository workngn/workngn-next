package main

import (
	"bytes"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	hosteddb "github.com/workngn/workngn-next/hosted"
)

var badConfig = errors.New("check private configuration, certificate, provider key and database settings")
var identifier = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

type settings struct {
	host, socket, database, runtime, identity, roots string
	port                                             uint16
	oidc                                             hosteddb.OIDCConfig
	certificate                                      tls.Certificate
}

func port(raw string) uint16 {
	n, err := strconv.ParseUint(raw, 10, 16)
	if err != nil || strconv.FormatUint(n, 10) != raw {
		return 0
	}
	return uint16(n)
}

func validHost(host string) bool {
	name, raw, err := net.SplitHostPort(host)
	if err != nil || len(name) > 253 || port(raw) < 1024 || !strings.Contains(name, ".") || net.ParseIP(name) != nil || net.JoinHostPort(name, raw) != host {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

// Flat strings only. Reject aliases, case folding, unknown fields,
// duplicate keys, nulls and trailing input.
func parse(raw []byte) (settings, error) {
	var c settings
	d := json.NewDecoder(bytes.NewReader(raw))
	if token, err := d.Token(); err != nil || token != json.Delim('{') || !utf8.Valid(raw) {
		return c, badConfig
	}
	fields := map[string]string{}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] != "" {
			return c, badConfig
		}
		var val string
		if d.Decode(&val) != nil || val == "" || strings.TrimSpace(val) != val || strings.ContainsAny(val, "\r\n\x00") {
			return c, badConfig
		}
		fields[name] = val
	}
	if end, err := d.Token(); err != nil || end != json.Delim('}') {
		return c, badConfig
	}
	if _, err := d.Token(); err != io.EOF {
		return c, badConfig
	}
	required := []string{"host", "socket", "port", "database", "runtime", "identity", "issuer", "authorize", "token", "client", "roots"}
	if len(fields) != len(required) {
		return c, badConfig
	}
	for _, key := range required {
		if fields[key] == "" {
			return c, badConfig
		}
	}
	c = settings{host: fields["host"], socket: fields["socket"], port: port(fields["port"]), database: fields["database"], runtime: fields["runtime"], identity: fields["identity"], roots: fields["roots"],
		oidc: hosteddb.OIDCConfig{Issuer: fields["issuer"], AuthorizationURL: fields["authorize"], TokenURL: fields["token"], ClientID: fields["client"]}}
	if !validHost(c.host) || !filepath.IsAbs(c.socket) || filepath.Clean(c.socket) != c.socket || c.port == 0 ||
		!identifier.MatchString(c.database) || !identifier.MatchString(c.runtime) || !identifier.MatchString(c.identity) || c.runtime == c.identity ||
		(c.roots != "private" && c.roots != "system") {
		return c, badConfig
	}
	return c, nil
}

func owned(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid() && fi.Mode().Perm()&0077 == 0 && (fi.IsDir() || fi.Mode().IsRegular() && st.Nlink == 1)
}

func readPrivate(d *os.Root, name string) ([]byte, error) {
	initial, err := d.Lstat(name)
	if err != nil || !owned(initial) || !initial.Mode().IsRegular() {
		return nil, badConfig
	}
	f, err := d.Open(name)
	if err != nil {
		return nil, badConfig
	}
	defer f.Close()
	final, err := f.Stat()
	if err != nil || !os.SameFile(initial, final) || !owned(final) {
		return nil, badConfig
	}
	const limit = 128 << 10
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) == 0 || len(data) > limit {
		return nil, badConfig
	}
	return data, nil
}

func load(path string) (*os.Root, settings, error) {
	var c settings
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || !filepath.IsAbs(path) || resolved != path || os.Geteuid() == 0 {
		return nil, c, badConfig
	}
	d, err := os.OpenRoot(path)
	if err != nil {
		return nil, c, badConfig
	}
	fail := func() (*os.Root, settings, error) { d.Close(); return nil, settings{}, badConfig }
	fi, err := d.Stat(".")
	if err != nil || !owned(fi) {
		return fail()
	}
	raw, err := readPrivate(d, "team.json")
	if err != nil {
		return fail()
	}
	c, err = parse(raw)
	if err != nil {
		return fail()
	}
	cert, e1 := readPrivate(d, "server.pem")
	key, e2 := readPrivate(d, "server-key.pem")
	if e1 != nil || e2 != nil {
		return fail()
	}
	c.certificate, err = tls.X509KeyPair(cert, key)
	clear(key)
	if err != nil {
		return fail()
	}
	name, _, _ := net.SplitHostPort(c.host)
	leaf, err := x509.ParseCertificate(c.certificate.Certificate[0])
	if err != nil || leaf.VerifyHostname(name) != nil || time.Now().Before(leaf.NotBefore) || !time.Now().Before(leaf.NotAfter) {
		return fail()
	}
	c.certificate.Leaf = leaf
	data, err := readPrivate(d, "issuer-key.pem")
	if err != nil {
		return fail()
	}
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "PUBLIC KEY" || len(bytes.TrimSpace(rest)) > 0 {
		return fail()
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return fail()
	}
	c.oidc.PublicKey, _ = pub.(*rsa.PublicKey)
	if c.oidc.PublicKey == nil || c.oidc.PublicKey.N.BitLen() < 2048 {
		return fail()
	}
	if c.roots == "private" {
		ca, err := readPrivate(d, "issuer-ca.pem")
		c.oidc.ProviderRoots = x509.NewCertPool()
		if err != nil || !c.oidc.ProviderRoots.AppendCertsFromPEM(ca) {
			return fail()
		}
	}
	return d, c, nil
}
