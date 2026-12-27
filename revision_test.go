package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const second = "tickets/WNG-2/"
const feedback = "Add a visible focus outline for keyboard users."

func reviewInput(t ticket, comment string) string {
	data := map[string]string{"commit": t.Commit, "patchDigest": fmt.Sprintf("%x", sha256.Sum256([]byte(t.Patch)))}
	if comment != "" {
		data["feedback"] = comment
	}
	b, _ := json.Marshal(data)
	return string(b)
}

func TestLinkedRevision(t *testing.T) {
	f := editFixture(t)
	firstApproval := f.preview(t)
	original := f.call(t, f.owner, first+"run", firstApproval, 200).Tickets[0]
	input := reviewInput(original, feedback)
	f.call(t, "", first+"revise", input, 403)
	f.call(t, f.owner, first+"revise", reviewInput(original, ""), 400)
	f.call(t, f.owner, first+"revise", strings.Replace(input, original.Commit, original.Base, 1), 409)
	f.call(t, f.owner, first+"revise", strings.Replace(input, "patchDigest\":\"", "patchDigest\":\"bad", 1), 409)
	marker := filepath.Join(f.app.codex.cli.Home, "called")
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	linked := f.call(t, f.owner, first+"revise", input, 200).Tickets
	if len(linked) != 2 || linked[0].Commit != original.Commit || linked[0].Patch != original.Patch || linked[0].RevisedBy != "WNG-2" || linked[1].RevisionOf != "WNG-1" || linked[1].Feedback != feedback || linked[1].Status != "backlog" {
		t.Fatal("incorrect review history")
	}
	f.call(t, f.owner, first+"revise", input, 409)
	f.call(t, f.owner, first+"accept", reviewInput(original, ""), 409)
	f.call(t, f.owner, second+"run", firstApproval, 409)
	p := f.call(t, f.owner, second+"preview", "{}", 200)
	if p.Base != original.Base || p.Source.Base != original.Commit || p.Source.Blob != linked[1].PreviousBlob || !strings.Contains(p.Source.Content, "overflow-wrap") || strings.Contains(p.Prompt, "480px") || !strings.Contains(p.Prompt, feedback) {
		t.Fatal("wrong revision preview")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("submitted without approval")
	}
	f.mode(t, "revision")
	nextApproval := `{"approval":"` + p.Approval + `","approved":true}`
	revised := f.call(t, f.owner, second+"run", nextApproval, 200).Tickets[1]
	if revised.Status != "review" || revised.Commit == original.Commit || !strings.Contains(revised.Patch, "outline") || !strings.Contains(revised.Patch, "480px") {
		t.Fatal("missing final diff from original base")
	}
	f.call(t, f.owner, second+"run", nextApproval, 409)
	f.call(t, f.owner, second+"accept", reviewInput(original, ""), 409)
	accepted := f.call(t, f.owner, second+"accept", reviewInput(revised, ""), 200).Tickets[1]
	if accepted.Status != "accepted" || accepted.Commit != revised.Commit {
		t.Fatal("wrong revision accepted")
	}
	f.call(t, f.owner, second+"revise", reviewInput(revised, feedback), 409)
	anon := f.call(t, "", "state", "", 200).Tickets
	if anon[0].RevisedBy != "" || anon[1].RevisionOf != "" || anon[1].Feedback != "" || anon[1].Patch != "" {
		t.Fatal("exposed private history")
	}
	saved, err := f.app.root.ReadFile("state.json")
	if err != nil || strings.Contains(string(saved), "overflow-wrap") || strings.Contains(string(saved), "480px") {
		t.Fatal("persisted source")
	}
	if b, err := os.ReadFile(filepath.Join(f.app.repo, "web/layout.css")); err != nil || string(b) != "unsaved local change" {
		t.Fatal("altered checkout")
	}
}

func TestInterruptedRevision(t *testing.T) {
	f := editFixture(t)
	original := f.call(t, f.owner, first+"run", f.preview(t), 200).Tickets[0]
	f.call(t, f.owner, first+"revise", reviewInput(original, feedback), 200)
	p := f.call(t, f.owner, second+"preview", "{}", 200)
	stale := `{"approval":"` + p.Approval + `","approved":true}`
	f.server.Close()
	// Last durable snapshot before an interrupted provider call. No prompt or
	// approval is persisted, and restart must never submit a replacement.
	interrupted := append([]ticket(nil), f.app.tickets...)
	interrupted[1].Status, interrupted[1].RunID = "running", "interrupted"
	if err := f.app.save(interrupted); err != nil {
		t.Fatal(err)
	}
	repo, data, cli := f.app.repo, f.app.root.Name(), f.app.codex.cli
	f.app.close()
	marker := filepath.Join(cli.Home, "called")
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	reopened, err := openApp(repo, data)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.close()
	if err = reopened.configure(cli); err != nil {
		t.Fatal(err)
	}
	reopened.refresh(t.Context())
	server := httptest.NewUnstartedServer(nil)
	server.Config.Handler = reopened.handler(server.Listener.Addr().String())
	server.Start()
	defer server.Close()
	g := &codexTest{reopened, server, reopened.newLaunch(), rand.Text() + rand.Text()}
	items := g.call(t, g.owner, "codex/unlock", `{"code":"`+g.code+`"}`, 200).Tickets
	if items[1].Status != "failed" || items[1].RunID != "" || items[1].Feedback != feedback || items[0].Patch != original.Patch || items[0].Commit != original.Commit {
		t.Fatal("lost review on restart")
	}
	g.call(t, g.owner, second+"run", stale, 409)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("automatic provider retry")
	}
	g.mode(t, "revision")
	fresh := g.call(t, g.owner, second+"preview", "{}", 200)
	acceptedRequest := `{"approval":"` + fresh.Approval + `","approved":true}`
	if g.call(t, g.owner, second+"run", acceptedRequest, 200).Tickets[1].Status != "review" {
		t.Fatal("cannot resume")
	}
}

func TestIndependentTicketCannotReplaceAcceptedEdit(t *testing.T) {
	f := editFixture(t)
	proposal := f.call(t, f.owner, first+"run", f.preview(t), 200).Tickets[0]
	firstAccepted := f.call(t, f.owner, first+"accept", reviewInput(proposal, ""), 200).Tickets[0]
	f.call(t, f.owner, "tickets", editBody, 200)
	p := f.call(t, f.owner, second+"preview", "{}", 200)
	f.mode(t, "revision")
	next := f.call(t, f.owner, second+"run", `{"approval":"`+p.Approval+`","approved":true}`, 200).Tickets[1]
	f.call(t, f.owner, second+"accept", reviewInput(firstAccepted, ""), 409)
	f.call(t, f.owner, first+"revise", reviewInput(firstAccepted, feedback), 409)
	after := f.call(t, f.owner, second+"accept", reviewInput(next, ""), 200).Tickets
	if after[0] != firstAccepted || after[1].Commit == firstAccepted.Commit || after[1].Status != "accepted" {
		t.Fatal("another ticket replaced the first change")
	}
	if err := after[0].verify(t.Context(), f.app.repo, true); err != nil {
		t.Fatal("first branch no longer matches", err)
	}
}

func TestStaleRevisionCandidate(t *testing.T) {
	f := editFixture(t)
	original := f.call(t, f.owner, first+"run", f.preview(t), 200).Tickets[0]
	f.call(t, f.owner, first+"revise", reviewInput(original, feedback), 200)
	consent := f.call(t, f.owner, second+"preview", "{}", 200)
	marker := filepath.Join(f.app.codex.cli.Home, "called")
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	branch, err := git(t.Context(), f.app.repo, "branch", "--list", "--format=%(refname)", "workngn/WNG-1-*")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := git(t.Context(), f.app.repo, "update-ref", branch, original.Base); err != nil {
		t.Fatal(err)
	}
	f.call(t, f.owner, second+"run", `{"approval":"`+consent.Approval+`","approved":true}`, 409)
	f.call(t, f.owner, second+"preview", "{}", 409)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("sent stale candidate")
	}
}
