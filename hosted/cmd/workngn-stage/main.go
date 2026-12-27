// Command workngn-stage runs operator-approved team exercises on loopback.
package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	hosteddb "github.com/workngn/workngn-next/hosted"
)

func certificate(host string) (tls.Certificate, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	now := time.Now()
	template := x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: host}, DNSNames: []string{host},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	sum := sha256.Sum256(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, hex.EncodeToString(sum[:]), nil
}

func commands(in io.Reader, out io.Writer, p *pairing) {
	scanner := bufio.NewScanner(in)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		switch {
		case len(fields) == 1 && fields[0] == "quit":
			return
		case len(fields) == 3 && fields[0] == "approve" && p.decide(fields[1], fields[2]):
			fmt.Fprintln(out, "Approved local account", fields[2])
		case len(fields) == 2 && fields[0] == "deny" && p.decide(fields[1], ""):
			fmt.Fprintln(out, "Declined")
		default:
			fmt.Fprintln(out, "No change. Use approve REFERENCE ALIAS, deny REFERENCE or quit.")
		}
	}
}

func serve(ctx context.Context, c *cluster) error {
	// Cookies have no port scope. Never share the raw loopback hostname
	// with other local tools or an earlier run of this service.
	name := "stage-" + strings.ToLower(rand.Text()) + ".localhost"
	cert, fingerprint, err := certificate(name)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	host := fmt.Sprintf("%s:%d", name, listener.Addr().(*net.TCPAddr).Port)
	p := newPairing(os.Stdout)
	p.accounts = c.accounts
	mux := http.NewServeMux()
	module := identityModule
	if c.local != "" {
		module = strings.Replace(module, "Use only a disposable account and invented data.", "This local server retains team content across restarts. Use only invented data.", 1)
	}
	mux.Handle("/team/", hosteddb.TeamBrowser(host, module))
	mux.Handle("/stage/pair", p.handler(host))
	store := hosteddb.Store{DB: c.runtime}
	runners := hosteddb.NewRunnerHub(host, store)
	mux.Handle("/stage/runner", runners)
	mux.Handle("/runners/", runnerPage(host))
	mux.Handle("/api/", hosteddb.API{Gate: hosteddb.Gate{Host: host}, Store: store, Runners: runners,
		Issuer: hosteddb.Issuer{DB: c.identity, Verify: p.verify}})
	server := http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host != host || r.TLS == nil || r.TLS.ServerName != name {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			mux.ServeHTTP(w, r)
		}),
		ErrorLog: log.New(io.Discard, "", 0), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: waitLimit + 20*time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
			if h.ServerName != name {
				return nil, errors.New("unknown staging host")
			}
			return &cert, nil
		}},
	}
	done := make(chan error, 1)
	go func() { done <- server.ServeTLS(listener, "", "") }()
	defer server.Close()
	if c.local != "" {
		fmt.Println("Persistent local staging. Invented data only. Data stays on this Mac after exit.")
	} else {
		fmt.Println("Disposable local staging. Invented data only. All work is removed on exit.")
	}
	fmt.Println("Certificate SHA-256", fingerprint)
	fmt.Println("Compare each reference with your own browser. Use approve REFERENCE ALIAS, deny REFERENCE or quit.")
	fmt.Printf("https://%s/team/\n", host)
	eof := make(chan struct{})
	go func() { commands(os.Stdin, os.Stdout, p); close(eof) }()
	select {
	case <-ctx.Done():
	case <-eof:
	case err := <-done:
		return err
	}
	return nil
}

func run(bin string, opt localOptions) (err error) {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	if opt.mode != "" {
		return runLocal(ctx, bin, opt)
	}
	c := &cluster{bin: bin}
	defer func() {
		if closeErr := c.close(); closeErr != nil {
			fmt.Fprintln(os.Stderr, "Check the private staging directory before removal", c.dir)
			err = errors.New("staging cleanup failed")
		}
	}()
	setup, stop := context.WithTimeout(ctx, 90*time.Second)
	defer stop()
	if err = c.init(setup); err != nil {
		return errors.New("could not start isolated PostgreSQL. Check the trusted binary directory and run as a non-root user")
	}
	if err = serve(ctx, c); err != nil {
		return errors.New("could not serve local staging")
	}
	return nil
}

func main() {
	bin := flag.String("pg-bin", "", "absolute path to trusted PostgreSQL server tools")
	var opt localOptions
	flag.StringVar(&opt.mode, "local", "", "Mac only: init, open, disable, enable, backup or restore")
	flag.StringVar(&opt.dir, "dir", "", "private absolute local cluster folder")
	flag.StringVar(&opt.accounts, "accounts", "", "comma-separated synthetic aliases (init), or one alias (enable or disable)")
	flag.StringVar(&opt.archive, "archive", "", "private absolute backup folder (new for backup)")
	flag.StringVar(&opt.closed, "closed", "", "independently verified closed aliases for restore, comma-separated or - for none")
	flag.StringVar(&opt.grants, "grants", "", "independently verified workspace:alias:role entries, comma-separated for restore")
	flag.Parse()
	if *bin == "" || flag.NArg() != 0 || !opt.valid() {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*bin, opt); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
