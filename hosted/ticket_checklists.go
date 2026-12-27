package hosteddb

import (
	"context"
	"crypto/sha256"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/workngn/workngn-next/internal/hosted"
)

type checklistReceipt struct {
	ticket, version string
	result          [32]byte
}

// Only this active connection may retry an acknowledged save. The receipt
// keeps no ticket or checklist text. PostgreSQL deduplicates across sessions.
func (p *presence) save(ctx context.Context, q *request, in map[string]string) error {
	if !fields(in, "workspaceID", "project", "reference", "ticketID", "version", "requestID", "result", "decision") ||
		in["decision"] != "save-to-ticket" || p.Task == nil || in["requestID"] != p.Task.ID {
		return hosted.ErrDenied
	}
	receipt := checklistReceipt{in["ticketID"], in["version"], sha256.Sum256([]byte(in["result"]))}
	switch p.Task.Status {
	case "reviewed":
		t := p.reviewed
		if t == nil || t.Ticket != receipt.ticket || t.Version != receipt.version || t.Result != in["result"] {
			return hosted.ErrDenied
		}
		if err := p.validate(ctx, q); err != nil {
			return err
		}
		if p.reviewed != t {
			return ErrTicketConflict
		}
	case "saved":
		if p.receipt != receipt {
			return hosted.ErrDenied
		}
	default:
		return hosted.ErrDenied
	}
	var saved bool
	err := q.tx.QueryRow(ctx, "SELECT hosted.save_checklist($1,$2,$3,$4)", p.Workspace, receipt.ticket, receipt.version, in["result"]).Scan(&saved)
	if err != nil {
		return err
	}
	if !saved {
		return hosted.ErrDenied
	}
	// A cancellation while waiting for a row lock must roll back this write.
	if !p.live() || p.reviewed != nil && !time.Now().Before(p.reviewed.Until) {
		return hosted.ErrDenied
	}
	p.finish("saved")
	p.receipt = receipt
	return nil
}

type SavedChecklist struct {
	ID       string    `json:"id"`
	Version  string    `json:"version"`
	At       time.Time `json:"at"`
	MemberID string    `json:"memberID"`
	Result   string    `json:"result"`
}
type ChecklistPage struct {
	Version string           `json:"version"`
	Entries []SavedChecklist `json:"entries"`
}

// Return newest first. A later save cannot shift a page cursor.
func (s Store) Checklists(ctx context.Context, session Session, t hosted.Target, before int64) (ChecklistPage, error) {
	if before < 0 || t.TicketID == "" {
		return ChecklistPage{}, hosted.ErrDenied
	}
	return channelRequest(ctx, s, session, t.WorkspaceID, func(ctx context.Context, tx pgx.Tx, _ hosted.Role) (ChecklistPage, error) {
		var page ChecklistPage
		err := tx.QueryRow(ctx, `
 SELECT version::text,coalesce((SELECT jsonb_agg(jsonb_build_object(
   'id',position::text,'version',ticket_version::text,'at',saved_at,'memberID',saved_by::text,'result',result
 ) ORDER BY position DESC) FROM (
   SELECT position,ticket_version,saved_at,saved_by,result FROM hosted.ticket_checklists
   WHERE workspace_id=$1 AND ticket_id=$2 AND ($3::bigint=0 OR position<$3)
   ORDER BY position DESC LIMIT 5
 ) history),'[]'::jsonb)
 FROM hosted.tickets WHERE workspace_id=$1 AND id=$2`, t.WorkspaceID, t.TicketID, before).Scan(&page.Version, &page.Entries)
		return page, err
	})
}
