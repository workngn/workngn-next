package hosteddb

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/workngn/workngn-next/internal/hosted"
)

type Triage struct {
	Status     string `json:"status"`
	Priority   string `json:"priority"`
	AssigneeID string `json:"assigneeID"`
}

func (v Triage) valid() bool {
	switch v.Status {
	case "backlog", "in_progress", "review", "done":
	default:
		return false
	}
	switch v.Priority {
	case "low", "normal", "high", "urgent":
	default:
		return false
	}
	return v.AssigneeID == "" || validUUID.MatchString(v.AssigneeID)
}

func (s Store) Triage(ctx context.Context, session Session, t hosted.Target, v Triage, version string) (Revision, error) {
	if !v.valid() {
		return Revision{}, hosted.ErrDenied
	}
	return s.request(ctx, session, hosted.EditTicket, t, "", version, &v)
}

type TicketChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

type TicketEvent struct {
	ID      string         `json:"id"`
	At      time.Time      `json:"at"`
	Created bool           `json:"created"`
	Changes []TicketChange `json:"changes"`
}

type TicketActivity struct {
	Triage
	Version string        `json:"version"`
	Events  []TicketEvent `json:"events"`
}

func (s Store) Activity(ctx context.Context, session Session, t hosted.Target, after int64, limit int) (TicketActivity, error) {
	if after < 0 || limit < 1 || limit > 100 || t.TicketID == "" {
		return TicketActivity{}, hosted.ErrDenied
	}
	return channelRequest(ctx, s, session, t.WorkspaceID, func(ctx context.Context, tx pgx.Tx, _ hosted.Role) (TicketActivity, error) {
		// A single snapshot keeps the version, fields and event page consistent.
		var page TicketActivity
		err := tx.QueryRow(ctx, `
 SELECT version::text,status,priority,coalesce(assignee_id::text,''),
 coalesce((SELECT jsonb_agg(jsonb_build_object(
    'id',position::text,'at',recorded_at,'created',created,'changes',changes
 ) ORDER BY position) FROM (
    SELECT position,recorded_at,created,changes FROM hosted.ticket_activity
    WHERE workspace_id=$1 AND ticket_id=$2 AND position>$3 ORDER BY position LIMIT $4
 ) events),'[]'::jsonb)
 FROM hosted.tickets WHERE workspace_id=$1 AND id=$2`, t.WorkspaceID, t.TicketID, after, limit).Scan(&page.Version, &page.Status, &page.Priority, &page.AssigneeID, &page.Events)
		return page, err
	})
}
