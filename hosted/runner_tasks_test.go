package hosteddb

import (
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/workngn/workngn-next/hosted/internal/runnerplan"
	"github.com/workngn/workngn-next/internal/hosted"
)

func TestRunnerChecklistScope(t *testing.T) {
	dir, _, _, runtime := stagingDB(t)
	ctx := t.Context()
	issuer := Issuer{DB: pool(t, dir, "staging", "auth"), Verify: fixtureVerify}
	sign := func(proof string) Session {
		cookie, csrf, err := issuer.SignIn(ctx, proof)
		if err != nil {
			t.Fatal(err)
		}
		return reference(cookie.Value, csrf)
	}
	owner, anotherTab, outsider := sign("first"), sign("first"), sign("second")
	store := Store{DB: runtime}
	hub := NewRunnerHub("stage.invalid", store)
	space := func(s Session) hosted.Target {
		w, err := store.CreateWorkspace(ctx, s, "Workshop")
		if err != nil {
			t.Fatal(err)
		}
		tgt := hosted.Target{WorkspaceID: w, TicketID: "UX-1"}
		if err = store.Create(ctx, s, tgt, "Check focus\nTest mobile"); err != nil {
			t.Fatal(err)
		}
		return tgt
	}
	a, b := space(owner), space(outsider)
	read := func() Revision {
		rev, err := store.Read(ctx, owner, a)
		if err != nil {
			t.Fatal(err)
		}
		return rev
	}
	type fields = map[string]string
	action := func(s Session, path string, in fields, want error) {
		t.Helper()
		_, err := hub.control(ctx, s, "/api/runners/"+path, in)
		if !errors.Is(err, want) {
			t.Fatalf("unexpected %s error %v", path, err)
		}
	}
	var p *presence
	var target, offer fields
	connect := func() {
		p = hub.start(ctx, a.WorkspaceID, "studio")
		if p == nil {
			t.Fatal("no slot")
		}
		p.Checklists = true
		target = fields{"workspaceID": a.WorkspaceID, "project": p.Project, "reference": p.Reference}
		action(owner, "approve", target, nil)
		offer = maps.Clone(target)
		current := read()
		offer["ticketID"], offer["version"], offer["body"], offer["action"] = a.TicketID, current.Version, current.Body, runnerplan.Action
	}
	offerTask := func() {
		action(owner, "offer", offer, nil)
		task := hub.current(p, nil).Task
		if task == nil || task.Status != "offered" || task.Result != "" || task.Challenge != "" {
			t.Fatal("premature authorization")
		}
	}
	decide := func() fields {
		return fields{"id": p.Task.ID, "version": offer["version"], "action": runnerplan.Action, "ticketID": a.TicketID, "decision": "approve"}
	}
	authorize := func() fields {
		in := decide()
		grant := hub.current(p, in).Task
		if grant == nil || grant.Status != "authorized" || grant.Challenge == "" {
			t.Fatal("missing fresh check")
		}
		rows, err := hub.control(ctx, owner, "/api/runners/list", fields{"workspaceID": a.WorkspaceID})
		if err != nil || rows.(map[string]any)["runners"].([]runnerStatus)[0].Task.Challenge != "" {
			t.Fatal("challenge disclosed to browser")
		}
		in["decision"], in["challenge"], in["result"] = "result", grant.Challenge, grant.Checklist()
		return in
	}
	submit := func() fields {
		result := hub.current(p, authorize()).Task
		if result == nil || result.Status != "review" || result.Result == "" {
			t.Fatal("missing review")
		}
		review := maps.Clone(target)
		review["decision"], review["version"], review["ticketID"], review["requestID"], review["result"] = "reviewed", result.Version, result.Ticket, result.ID, result.Result
		return review
	}
	edit := func() {
		rev := read()
		if _, err := store.Edit(ctx, owner, a, rev.Body+" updated", rev.Version); err != nil {
			t.Fatal(err)
		}
	}
	baseline := read()
	connect()
	action(anotherTab, "offer", offer, hosted.ErrDenied)
	action(outsider, "offer", offer, hosted.ErrDenied)
	wrong := maps.Clone(offer)
	wrong["workspaceID"] = b.WorkspaceID
	action(outsider, "offer", wrong, hosted.ErrDenied)
	for key, value := range map[string]string{"project": "other", "body": "substituted", "version": "stale", "ticketID": "unknown", "action": "shell"} {
		bad := maps.Clone(offer)
		bad[key] = value
		if _, err := hub.control(ctx, owner, "/api/runners/offer", bad); err == nil || p.Task != nil {
			t.Fatal("scope changed", key)
		}
	}
	offerTask()
	action(owner, "offer", offer, hosted.ErrDenied)
	review := submit()
	action(anotherTab, "review", review, hosted.ErrDenied)
	rows, err := hub.control(ctx, anotherTab, "/api/runners/list", fields{"workspaceID": a.WorkspaceID})
	if err != nil || rows.(map[string]any)["runners"].([]runnerStatus)[0].Task != nil {
		t.Fatal("different owner session saw task")
	}
	mismatch := maps.Clone(review)
	mismatch["result"] += "!"
	action(owner, "review", mismatch, hosted.ErrDenied)
	action(owner, "review", review, nil)
	action(owner, "review", review, hosted.ErrDenied)
	if p.Task.Status != "reviewed" || p.Task.Body != "" || p.Task.Result != "" || read() != baseline {
		t.Fatal("review retained data or changed ticket")
	}
	action(owner, "revoke", target, nil)
	for _, key := range []string{"id", "version", "challenge", "result", "ticketID", "action"} {
		connect()
		offerTask()
		frame := authorize()
		frame[key] += "!"
		if result := hub.current(p, frame); result.Status != "ended" || result.Task != nil {
			t.Fatal("tampered result accepted", key)
		}
	}
	connect()
	offerTask()
	frame := decide()
	hub.current(p, frame)
	if hub.current(p, frame).Status != "ended" {
		t.Fatal("approval replayed")
	}
	connect()
	offerTask()
	frame = decide()
	action(owner, "revoke", target, nil)
	if hub.current(p, frame).Status != "ended" {
		t.Fatal("revoked approval")
	}
	connect()
	offerTask()
	p.Task.Until = time.Now()
	if hub.current(p, nil).Task.Status != "expired" {
		t.Fatal("request did not expire")
	}
	action(owner, "revoke", target, nil)
	connect()
	edit()
	action(owner, "offer", offer, ErrTicketConflict)
	action(owner, "revoke", target, nil)
	connect()
	offerTask()
	frame = decide()
	edit()
	if hub.current(p, frame).Status != "ended" {
		t.Fatal("approved changed ticket")
	}
	connect()
	offerTask()
	frame = authorize()
	edit()
	if hub.current(p, frame).Status != "ended" {
		t.Fatal("accepted stale result")
	}
	connect()
	offerTask()
	review = submit()
	edit()
	if _, err := hub.control(ctx, owner, "/api/runners/review", review); err == nil || p.Task.Status != "stale" || p.Task.Result != "" {
		t.Fatal("stale review")
	}
}
