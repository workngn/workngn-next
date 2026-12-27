package main

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"time"

	"github.com/workngn/workngn-next/hosted/internal/runnerplan"
)

type localTask struct {
	offer runnerplan.Offer
	state string
	send  *json.Encoder
	out   io.Writer
}

var requestID = regexp.MustCompile("^[A-Z2-7]{26}$")

func (t *localTask) decide(line string) error {
	if t.state != "offered" || !time.Now().Before(t.offer.Until) {
		return denied
	}
	switch line {
	case "approve " + t.offer.ID:
		t.state = "approve"
	case "deny " + t.offer.ID:
		t.state = "deny"
	default:
		fmt.Fprintln(t.out, "No action. Match the full request ID or press Return to disconnect.")
		return nil
	}
	return t.send.Encode(t.frame(t.state))
}

func (t *localTask) frame(decision string) map[string]string {
	return map[string]string{"id": t.offer.ID, "ticketID": t.offer.Ticket, "action": runnerplan.Action, "version": t.offer.Version, "decision": decision}
}

func (t *localTask) update(next runnerplan.Offer) error {
	if next.Action != runnerplan.Action || !requestID.MatchString(next.ID) || (t.offer.ID != "" && next.ID != t.offer.ID) {
		return denied
	}
	if next.Status == "saved" || next.Status == "stale" || next.Status == "expired" || next.Status == "denied" || next.Status == "reviewed" || next.Status == "discarded" {
		if t.state != next.Status {
			fmt.Fprintln(t.out, "Request ended:", next.Status)
		}
		t.state = next.Status
		t.offer = next
		return nil
	}
	if !next.Valid() || !workspaceID.MatchString(next.Version) || !time.Now().Before(next.Until) {
		return denied
	}
	if t.state == "" && next.Status == "offered" {
		t.offer = next
		t.state = "offered"
		// Encode control characters and bidi controls before writing untrusted
		// ticket data to a terminal. No ticket text is treated as a command.
		fmt.Fprintf(t.out, "Ticket ID %q\nVersion %s\nTicket text %q\n", next.Ticket, next.Version, next.Body)
		fmt.Fprintln(t.out, "Offline checklist only. Return one checkbox per nonblank line plus scope and review steps to the workspace owner. No repository reads, shell or providers.")
		fmt.Fprintln(t.out, "The owner may save this checklist in ticket history for current and future ticket readers.")
		fmt.Fprintln(t.out, "Request ID", next.ID)
		fmt.Fprintln(t.out, "Type approve", next.ID, "or deny", next.ID)
		return nil
	}
	if next.Ticket != t.offer.Ticket || next.Version != t.offer.Version || next.Body != t.offer.Body {
		return denied
	}
	switch next.Status {
	case "offered":
		if t.state != "offered" && t.state != "approve" && t.state != "deny" {
			return denied
		}
	case "authorized":
		if t.state == "sent" {
			return nil
		}
		if t.state != "approve" || !requestID.MatchString(next.Challenge) || !time.Now().Before(t.offer.Until) {
			return denied
		}
		result := t.frame("result")
		result["result"] = t.offer.Checklist()
		result["challenge"] = next.Challenge
		t.state = "sent"
		return t.send.Encode(result)
	case "review":
		if (t.state != "sent" && t.state != "review") || next.Result != t.offer.Checklist() {
			return denied
		}
		if t.state != "review" {
			fmt.Fprintln(t.out, "Checklist ready for owner review.")
		}
		t.state = "review"
	default:
		return denied
	}
	return nil
}
