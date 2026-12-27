package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/workngn/workngn-next/hosted/internal/runnerplan"
)

func TestApprovalPrecedesChecklist(t *testing.T) {
	var terminal, wire bytes.Buffer
	local := localTask{out: &terminal, send: json.NewEncoder(&wire)}
	job := runnerplan.Offer{ID: strings.Repeat("A", 26), Ticket: "UX-1", Version: localOptions().workspace, Action: runnerplan.Action,
		Body: "Review\n\x1b[31mHidden\u202e", Status: "offered", Until: time.Now().Add(time.Minute)}
	if local.update(job) != nil || strings.ContainsAny(terminal.String(), "\x1b\u202e") || wire.Len() != 0 {
		t.Fatal("unsafe preview")
	}
	grant := job
	grant.Status = "authorized"
	grant.Challenge = strings.Repeat("B", 26)
	if local.update(grant) == nil || wire.Len() != 0 {
		t.Fatal("executed without approval")
	}
	if local.decide("approve wrong") != nil || wire.Len() != 0 {
		t.Fatal("wrong reference")
	}
	if local.decide("approve "+job.ID) != nil || strings.Contains(wire.String(), "result") {
		t.Fatal("result before recheck")
	}
	altered := grant
	altered.Body = "changed"
	if local.update(altered) == nil {
		t.Fatal("approved replacement")
	}
	wire.Reset()
	if local.update(grant) != nil || !strings.Contains(wire.String(), "result") {
		t.Fatal("no result")
	}
	wire.Reset()
	if local.update(grant) != nil || wire.Len() != 0 {
		t.Fatal("duplicate execution")
	}
}
