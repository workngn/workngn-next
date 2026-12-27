package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sync"
	"time"

	hosteddb "github.com/workngn/workngn-next/hosted"
	"github.com/workngn/workngn-next/internal/hosted"
)

//go:embed identity.js
var identityModule string

const (
	pendingLimit = 8
	waitLimit    = 2 * time.Minute
	proofLimit   = 30 * time.Second
)

var validAlias = regexp.MustCompile(`^[a-z][a-z0-9-]{0,23}$`)

type approval struct {
	deadline time.Time
	decided  chan struct{}
	alias    string
}

type pairing struct {
	accounts map[string]string // immutable after startup; nil only for disposable runs
	mu       sync.Mutex
	pending  map[string]*approval
	proofs   map[[32]byte]approval
	terminal io.Writer
	now      func() time.Time
	reset    time.Time
	requests int
}

func newPairing(terminal io.Writer) *pairing {
	return &pairing{pending: make(map[string]*approval), proofs: make(map[[32]byte]approval), terminal: terminal, now: time.Now}
}

func (p *pairing) reserve(ref string) (*approval, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	for k, v := range p.pending {
		if !now.Before(v.deadline) {
			delete(p.pending, k)
		}
	}
	for k, v := range p.proofs {
		if !now.Before(v.deadline) {
			delete(p.proofs, k)
		}
	}
	if !now.Before(p.reset) {
		p.reset = now.Add(time.Minute)
		p.requests = 0
	}
	if p.requests >= 32 || len(p.pending)+len(p.proofs) >= pendingLimit || p.pending[ref] != nil {
		return nil, false
	}
	p.requests++
	a := &approval{deadline: now.Add(waitLimit), decided: make(chan struct{})}
	p.pending[ref] = a
	return a, true
}

// Only the local operator supplies a name. An empty name means deny.
func (p *pairing) decide(ref, alias string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	a := p.pending[ref]
	if a == nil || !p.now().Before(a.deadline) || (alias != "" && (!validAlias.MatchString(alias) || p.accounts != nil && p.accounts[alias] == "")) {
		return false
	}
	select {
	case <-a.decided:
		return false
	default:
	}
	a.alias = alias
	close(a.decided)
	return true
}

func (p *pairing) issue(ref string, a *approval) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pending[ref] != a || a.alias == "" || !p.now().Before(a.deadline) {
		return "", false
	}
	delete(p.pending, ref)
	proof := rand.Text()
	p.proofs[sha256.Sum256([]byte(proof))] = approval{alias: a.alias, deadline: p.now().Add(proofLimit)}
	return proof, true
}

func (p *pairing) verify(ctx context.Context, proof string) (hosteddb.Subject, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := sha256.Sum256([]byte(proof))
	a, ok := p.proofs[key]
	delete(p.proofs, key)
	if !ok || ctx.Err() != nil || !p.now().Before(a.deadline) {
		return hosteddb.Subject{}, hosted.ErrDenied
	}
	if p.accounts != nil {
		subject := p.accounts[a.alias]
		if subject == "" {
			return hosteddb.Subject{}, hosted.ErrDenied
		}
		return hosteddb.Subject{Issuer: localIssuer, ID: subject}, nil
	}
	return hosteddb.Subject{Issuer: "local.staging", ID: a.alias}, nil
}

func (p *pairing) handler(host string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		exact := func(name, want string) bool { v := r.Header.Values(name); return len(v) == 1 && v[0] == want }
		if r.Method != "POST" || r.TLS == nil || r.Host != host || r.URL.RequestURI() != "/stage/pair" ||
			!exact("Origin", "https://"+host) || !exact("Content-Type", "application/octet-stream") ||
			!exact("X-Workngn-Pair", "1") || len(r.Header.Values("Content-Encoding")) != 0 ||
			(len(r.Header.Values("Sec-Fetch-Site")) != 0 && !exact("Sec-Fetch-Site", "same-origin")) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		challenge, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32))
		if err != nil || len(challenge) != 32 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		sum := sha256.Sum256(challenge)
		ref := hex.EncodeToString(sum[:8])
		a, ok := p.reserve(ref)
		if !ok {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		defer func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.pending[ref] == a {
				delete(p.pending, ref)
			}
		}()
		fmt.Fprintln(p.terminal, "Browser reference", ref, "· compare before approving")
		timer := time.NewTimer(waitLimit)
		defer timer.Stop()
		select {
		case <-r.Context().Done():
			return
		case <-timer.C:
			w.WriteHeader(http.StatusRequestTimeout)
			return
		case <-a.decided:
		}
		if r.Context().Err() != nil {
			return
		}
		proof, ok := p.issue(ref, a)
		if !ok {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"proof": proof})
	})
}
