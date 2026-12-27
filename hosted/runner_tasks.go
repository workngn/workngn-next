package hosteddb

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"net/http"
	"time"

	"github.com/workngn/workngn-next/hosted/internal/runnerplan"
	"github.com/workngn/workngn-next/internal/hosted"
)

func (p *presence) offer(ctx context.Context, q *request, in map[string]string) error {
	if !p.Checklists || p.Task != nil || !fields(in, "workspaceID", "project", "reference", "ticketID", "version", "body", "action") {
		return hosted.ErrDenied
	}
	task := runnerplan.Offer{ID: rand.Text(), Ticket: in["ticketID"], Version: in["version"], Body: in["body"], Action: in["action"], Status: "offered", Until: time.Now().UTC().Add(2 * time.Minute)}
	if !task.Valid() {
		return errMalformed
	}
	if err := p.verifyTicket(ctx, q, task); err != nil {
		return err
	}
	p.Task = &task
	return nil
}

func (p *presence) verifyTicket(ctx context.Context, q *request, t runnerplan.Offer) error {
	target := hosted.Target{WorkspaceID: p.Workspace, TicketID: t.Ticket}
	if err := hosted.Authorize(ctx, q, hosted.ReadTicket, target); err != nil {
		return err
	}
	if q.current.Version != t.Version || q.current.Body != t.Body {
		return ErrTicketConflict
	}
	return nil
}

func (p *presence) finish(status string) {
	p.reviewed = nil
	p.Task = &runnerplan.Offer{ID: p.Task.ID, Action: p.Task.Action, Status: status}
}

// Only the original owner session sees the task. The stream has one
// irreversible offer. Another offer requires a new enrollment.
func (p *presence) validate(ctx context.Context, q *request) error {
	t := p.Task
	if p.reviewed != nil {
		t = p.reviewed
	}
	if t == nil || t.Body == "" {
		return nil
	}
	if !time.Now().Before(t.Until) {
		p.finish("expired")
		return nil
	}
	if err := p.verifyTicket(ctx, q, *t); err == ErrTicketConflict {
		p.finish("stale")
	} else if err != nil {
		return err
	}
	return nil
}

func (p *presence) review(ctx context.Context, q *request, in map[string]string) error {
	t := p.Task
	if !fields(in, "workspaceID", "project", "reference", "ticketID", "version", "requestID", "result", "decision") ||
		t == nil || t.Status != "review" || t.ID != in["requestID"] || t.Version != in["version"] || t.Ticket != in["ticketID"] ||
		t.Result != in["result"] || (in["decision"] != "reviewed" && in["decision"] != "discarded") {
		return hosted.ErrDenied
	}
	if err := p.validate(ctx, q); err != nil {
		return err
	}
	if p.Task != t {
		return ErrTicketConflict
	}
	p.finish(in["decision"])
	if in["decision"] == "reviewed" {
		copy := *t
		copy.Status = "reviewed"
		p.reviewed = &copy
	}
	return nil
}

func (p *presence) receive(in map[string]string) error {
	t := p.Task
	if t == nil || t.Body == "" || in["id"] != t.ID || in["action"] != runnerplan.Action || in["version"] != t.Version || in["ticketID"] != t.Ticket {
		return hosted.ErrDenied
	}
	next := *t
	switch in["decision"] {
	case "approve", "deny":
		if t.Status != "offered" || !fields(in, "id", "action", "ticketID", "version", "decision") {
			return hosted.ErrDenied
		}
		if in["decision"] == "deny" {
			p.finish("denied")
			return nil
		}
		next.Challenge = rand.Text()
		next.Status = "authorized"
		next.Until = time.Now().UTC().Add(10 * time.Second)
	case "result":
		if t.Status != "authorized" || !fields(in, "id", "action", "ticketID", "version", "decision", "result", "challenge") || in["challenge"] != t.Challenge ||
			in["result"] != t.Checklist() {
			return hosted.ErrDenied
		}
		next.Challenge = ""
		next.Status = "review"
		next.Result = in["result"]
		next.Until = time.Now().UTC().Add(5 * time.Minute)
	default:
		return hosted.ErrDenied
	}
	p.Task = &next
	return nil
}

// One bounded reader for the lifetime of the same pinned TLS stream.
// Disconnects, malformed frames or repeated decisions end the enrollment.
func runnerFrames(r *http.Request, reader *bufio.Scanner) (<-chan map[string]string, func()) {
	frames := make(chan map[string]string)
	ctx, cancel := context.WithCancel(r.Context())
	go func() {
		defer close(frames)
		for reader.Scan() {
			in, err := readFields(bytes.NewReader(reader.Bytes()))
			if err != nil {
				return
			}
			select {
			case frames <- in:
			case <-ctx.Done():
				return
			}
		}
	}()
	return frames, cancel
}
