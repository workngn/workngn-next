package main

import (
	"net/http"
	"time"

	"github.com/workngn/workngn-next/internal/providers"
)

// Session counts live only in the helper. Nothing resets them on an account
// check. A missing limit leaves the existing uncapped flow unchanged.
type sessionRequests struct {
	Limit int
	Sent  int
}

func (s sessionRequests) disclose(out map[string]any) {
	if s.Limit > 0 {
		out["requestLimit"] = s.Limit
		out["remainingRequests"] = s.Limit - s.Sent
	}
}

// Both preview and approval hold the exclusive worker lease. Only one turn
// can pass this gate before its write is recorded or the run returns.
func (a *app) allowRequest(w http.ResponseWriter) bool {
	a.mu.RLock()
	s := a.codex.requests
	a.mu.RUnlock()
	if s.Limit > 0 && s.Sent >= s.Limit {
		problem(w, 409, "This Mac session has reached its Codex request limit. You can still review and accept saved work.")
		return false
	}
	return true
}

func (a *app) requestConsent(scope string, expires time.Time) providers.Consent {
	return providers.Consent{Scope: scope, Approved: true, ExpiresAt: expires, OnDispatch: func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.codex.requests.Limit > 0 {
			a.codex.requests.Sent++
			// Held confirmations showed the previous remaining count.
			clear(a.codex.tasks)
		}
	}}
}
