package hosteddb

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/workngn/workngn-next/internal/hosted"
)

type Ticket struct {
	Status     string `json:"status"`
	Priority   string `json:"priority"`
	AssigneeID string `json:"assigneeID"`
	Version    string `json:"version"`
	ID         string `json:"id"`
	Body       string `json:"body"`
	ChannelID  string `json:"channelID"`
	MessageID  string `json:"messageID"`
}

type Source struct {
	Channel Channel `json:"channel"`
	Message Message `json:"message"`
	Root    Message `json:"root"`
}

func validLinkedBody(body string) bool {
	return len(body) <= 32768 && utf8.ValidString(body) && strings.TrimSpace(body) != "" && !strings.ContainsFunc(body, func(r rune) bool { return unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r' })
}

// The user supplies the reviewed ticket text. Resolve its source directly
// inside the authorized workspace. A duplicate cannot overwrite a teammate.
func (s Store) TicketFromMessage(ctx context.Context, session Session, space, channel, message, body string) (Ticket, error) {
	if !validLinkedBody(body) || channel == "" || message == "" {
		return Ticket{}, hosted.ErrDenied
	}
	return channelRequest(ctx, s, session, space, func(ctx context.Context, tx pgx.Tx, role hosted.Role) (Ticket, error) {
		if role != hosted.Owner && role != hosted.Member {
			return Ticket{}, hosted.ErrDenied
		}
		var ticket Ticket
		err := tx.QueryRow(ctx, `
 INSERT INTO hosted.tickets (workspace_id,id,body,channel_id,message_id)
 SELECT workspace_id,gen_random_uuid()::text,$4,channel_id,id
 FROM hosted.messages WHERE workspace_id=$1 AND channel_id=$2 AND id=$3
 ON CONFLICT (workspace_id,channel_id,message_id) DO NOTHING
 RETURNING status,priority,coalesce(assignee_id::text,''),version::text,id,body,channel_id,message_id`, space, channel, message, body).Scan(&ticket.Status, &ticket.Priority, &ticket.AssigneeID, &ticket.Version, &ticket.ID, &ticket.Body, &ticket.ChannelID, &ticket.MessageID)
		return ticket, err
	})
}

func (s Store) Tickets(ctx context.Context, session Session, space, after string, limit int) ([]Ticket, error) {
	if limit < 1 || limit > 100 {
		return nil, hosted.ErrDenied
	}
	return channelRequest(ctx, s, session, space, func(ctx context.Context, tx pgx.Tx, _ hosted.Role) ([]Ticket, error) {
		var position int64
		if after != "" {
			if err := tx.QueryRow(ctx, "SELECT position FROM hosted.tickets WHERE workspace_id=$1 AND id=$2", space, after).Scan(&position); err != nil {
				return nil, err
			}
		}
		rows, err := tx.Query(ctx, `SELECT status,priority,coalesce(assignee_id::text,''),version::text,id,body,coalesce(channel_id,''),coalesce(message_id,'')
 FROM hosted.tickets WHERE workspace_id=$1 AND position>$2 ORDER BY position LIMIT $3`, space, position, limit)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[Ticket])
	})
}

func (s Store) TicketSource(ctx context.Context, session Session, target hosted.Target) (Source, error) {
	return channelRequest(ctx, s, session, target.WorkspaceID, func(ctx context.Context, tx pgx.Tx, _ hosted.Role) (Source, error) {
		var src Source
		c, m, r := &src.Channel, &src.Message, &src.Root
		err := tx.QueryRow(ctx, `
 SELECT c.id,c.name,m.id,coalesce(m.parent_id,''),m.author_id,m.body,m.created_at,array_to_string(m.mention_ids,','),
        r.id,r.author_id,r.body,r.created_at,array_to_string(r.mention_ids,',')
 FROM hosted.tickets t
 JOIN hosted.channels c ON c.workspace_id=t.workspace_id AND c.id=t.channel_id
 JOIN hosted.messages m ON m.workspace_id=t.workspace_id AND m.channel_id=t.channel_id AND m.id=t.message_id
 JOIN hosted.messages r ON r.workspace_id=t.workspace_id AND r.channel_id=t.channel_id
     AND r.id=coalesce(m.parent_id,m.id) AND r.parent_id IS NULL
 WHERE t.workspace_id=$1 AND t.id=$2`, target.WorkspaceID, target.TicketID).Scan(
			&c.ID, &c.Name, &m.ID, &m.ParentID, &m.AuthorID, &m.Body, &m.CreatedAt, &m.MentionIDs,
			&r.ID, &r.AuthorID, &r.Body, &r.CreatedAt, &r.MentionIDs)
		return src, err
	})
}

// ChannelTicket is the small, read-only summary shown beside a source post.
type ChannelTicket struct {
	ID        string `json:"id"`
	MessageID string `json:"messageID"`
	Status    string `json:"status"`
	Excerpt   string `json:"excerpt"`
}

func (s Store) ChannelTickets(ctx context.Context, session Session, space, channel, after string, limit int) ([]ChannelTicket, error) {
	if channel == "" || limit < 1 || limit > 100 {
		return nil, hosted.ErrDenied
	}
	return channelRequest(ctx, s, session, space, func(ctx context.Context, tx pgx.Tx, _ hosted.Role) ([]ChannelTicket, error) {
		var position int64
		if after == "" {
			if err := tx.QueryRow(ctx, "SELECT 0 FROM hosted.channels WHERE workspace_id=$1 AND id=$2", space, channel).Scan(&position); err != nil {
				return nil, err
			}
		} else if err := tx.QueryRow(ctx, "SELECT position FROM hosted.tickets WHERE workspace_id=$1 AND channel_id=$2 AND id=$3", space, channel, after).Scan(&position); err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT id,message_id,status,left(body,96)
 FROM hosted.tickets WHERE workspace_id=$1 AND channel_id=$2 AND position>$3 ORDER BY position LIMIT $4`, space, channel, position, limit)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[ChannelTicket])
	})
}
