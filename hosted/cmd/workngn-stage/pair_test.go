package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/workngn/workngn-next/internal/hosted"
)

func TestApprovalLimitsAndExpiry(t *testing.T) {
	p := newPairing(io.Discard)
	now := time.Now()
	p.now = func() time.Time { return now }
	if p.decide("unknown", "person") {
		t.Fatal("accepted unknown request")
	}
	for i := range pendingLimit {
		if _, ok := p.reserve(string(rune('a' + i))); !ok {
			t.Fatal("too few slots")
		}
	}
	if _, ok := p.reserve("full"); ok {
		t.Fatal("unbounded pending requests")
	}
	now = now.Add(waitLimit)
	if p.decide("a", "person") {
		t.Fatal("accepted expired reference")
	}
	entry, ok := p.reserve("new")
	if !ok || p.decide("new", "wrong name") || !p.decide("new", "user") || p.decide("new", "user") {
		t.Fatal("invalid terminal approval state")
	}
	proof, ok := p.issue("new", entry)
	if !ok {
		t.Fatal("approval lost")
	}
	now = now.Add(proofLimit)
	if _, err := p.verify(context.Background(), proof); !errors.Is(err, hosted.ErrDenied) {
		t.Fatal("expired proof accepted")
	}
}

func TestProofConsumedOnce(t *testing.T) {
	p := newPairing(io.Discard)
	entry, _ := p.reserve("one")
	if !p.decide("one", "reader") {
		t.Fatal("not approved")
	}
	proof, ok := p.issue("one", entry)
	if !ok {
		t.Fatal("proof missing")
	}
	var wg sync.WaitGroup
	successful := make(chan bool, 10)
	for range 10 {
		wg.Go(func() {
			actor, err := p.verify(context.Background(), proof)
			if err == nil && actor.ID == "reader" {
				successful <- true
			}
		})
	}
	wg.Wait()
	if len(successful) != 1 {
		t.Fatal("not single use")
	}
	if _, err := p.verify(context.Background(), "reader"); !errors.Is(err, hosted.ErrDenied) {
		t.Fatal("alias accepted as proof")
	}
}

func TestPairBoundary(t *testing.T) {
	const origin = "https://local.invalid:1234"
	p := newPairing(io.Discard)
	handler := p.handler("local.invalid:1234")
	r := func(body string) *http.Request {
		req := httptest.NewRequest("POST", origin+"/stage/pair", strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("X-Workngn-Pair", "1")
		return req
	}
	for _, bad := range []func(*http.Request){
		func(req *http.Request) { req.TLS = nil },
		func(req *http.Request) { req.Host = "127.0.0.1:1234" },
		func(req *http.Request) { req.Header.Add("Origin", origin) },
		func(req *http.Request) { req.Header.Set("Origin", origin+"2") },
		func(req *http.Request) { req.Header.Set("Sec-Fetch-Site", "cross-site") },
		func(req *http.Request) { req.Header.Del("X-Workngn-Pair") },
		func(req *http.Request) { req.URL.RawQuery = "alias=owner" },
	} {
		req := r(strings.Repeat("x", 32))
		bad(req)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != 403 || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("unsafe bypass")
		}
	}
	for _, body := range []string{"person", strings.Repeat("x", 33)} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r(body))
		if w.Code != 400 {
			t.Fatal("accepted malformed challenge")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req := r(strings.Repeat("x", 32)).WithContext(ctx)
	handler.ServeHTTP(httptest.NewRecorder(), req)
	sum := sha256.Sum256([]byte(strings.Repeat("x", 32)))
	if p.decide(hex.EncodeToString(sum[:8]), "user") {
		t.Fatal("canceled request approved")
	}
}

func TestRequestLimitAndReset(t *testing.T) {
	p := newPairing(io.Discard)
	now := time.Now()
	p.now = func() time.Time { return now }
	for range 32 {
		a, ok := p.reserve("current")
		if !ok || !p.decide("current", "demo") {
			t.Fatal("unexpected refusal")
		}
		proof, ok := p.issue("current", a)
		if !ok {
			t.Fatal("proof missing")
		}
		if _, err := p.verify(t.Context(), proof); err != nil {
			t.Fatal("verification failed")
		}
	}
	if _, ok := p.reserve("one-more"); ok {
		t.Fatal("accepted too many requests")
	}
	now = now.Add(time.Minute)
	if _, ok := p.reserve("next"); !ok {
		t.Fatal("request limit never reset")
	}
}
