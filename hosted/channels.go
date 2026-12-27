package hosteddb

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/workngn/workngn-next/internal/hosted"
)

type Channel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Message struct {
	ID         string    `json:"id"`
	ParentID   string    `json:"parentID"`
	AuthorID   string    `json:"authorID"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"createdAt"`
	MentionIDs string    `json:"mentionIDs,omitempty"`
}

// Hold current session and membership locks until commit, including for empty
// pages. Return no data if the session expires during a wait or commit fails.
func channelRequest[T any](ctx context.Context, s Store, session Session, space string, op func(context.Context, pgx.Tx, hosted.Role) (T, error)) (T, error) {
	var zero, result T
	if s.DB == nil {
		return zero, hosted.ErrUnavailable
	}
	if session.ref == "" || space == "" {
		return zero, hosted.ErrDenied
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err := pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if err := bind(ctx, tx, session.ref); err != nil {
			return err
		}
		req := request{tx: tx}
		actor, err := req.CurrentSession(ctx)
		if err != nil {
			return err
		}
		if !actor.Active {
			return hosted.ErrDenied
		}
		member, err := req.Membership(ctx, space, actor.UserID)
		if err != nil {
			return err
		}
		if !member.Active || (member.Role != hosted.Viewer && member.Role != hosted.Member && member.Role != hosted.Owner) || !time.Now().Before(actor.ExpiresAt) {
			return hosted.ErrDenied
		}
		result, err = op(ctx, tx, member.Role)
		if !time.Now().Before(actor.ExpiresAt) {
			return hosted.ErrDenied
		}
		return err
	})
	if errors.Is(err, ErrNameConflict) {
		return zero, ErrNameConflict
	}
	if errors.Is(err, hosted.ErrDenied) || errors.Is(err, pgx.ErrNoRows) {
		return zero, hosted.ErrDenied
	}
	if err != nil {
		return zero, hosted.ErrUnavailable
	}
	return result, nil
}

func (s Store) CreateChannel(ctx context.Context, session Session, space, name string) (Channel, error) {
	if name == "" || strings.TrimSpace(name) != name || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 60 || strings.ContainsFunc(name, unicode.IsControl) {
		return Channel{}, hosted.ErrDenied
	}
	return channelRequest(ctx, s, session, space, func(ctx context.Context, tx pgx.Tx, role hosted.Role) (Channel, error) {
		if role != hosted.Owner {
			return Channel{}, hosted.ErrDenied
		}
		var id *string
		if err := tx.QueryRow(ctx, "SELECT hosted.create_channel($1,$2)", space, name).Scan(&id); err != nil {
			return Channel{}, err
		}
		if id == nil {
			return Channel{}, hosted.ErrDenied
		}
		return Channel{*id, name}, nil
	})
}

func (s Store) Channels(ctx context.Context, session Session, space, after string, limit int) ([]Channel, error) {
	if limit < 1 || limit > 100 {
		return nil, hosted.ErrDenied
	}
	return channelRequest(ctx, s, session, space, func(ctx context.Context, tx pgx.Tx, _ hosted.Role) ([]Channel, error) {
		var position int64
		if after != "" {
			if err := tx.QueryRow(ctx, "SELECT position FROM hosted.channels WHERE workspace_id=$1 AND id=$2", space, after).Scan(&position); err != nil {
				return nil, err
			}
		}
		rows, err := tx.Query(ctx, "SELECT id,name FROM hosted.channels WHERE workspace_id=$1 AND position>$2 ORDER BY position LIMIT $3", space, position, limit)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[Channel])
	})
}

const messageFields = `id,coalesce(parent_id,''),author_id,body,created_at,array_to_string(mention_ids,',')`

func validMessageBody(body string) bool {
	return strings.TrimSpace(body) != "" && utf8.ValidString(body) && utf8.RuneCountInString(body) <= 16000 &&
		!strings.ContainsFunc(body, func(r rune) bool { return unicode.IsControl(r) && r != '\t' && r != '\r' && r != '\n' })
}

func (s Store) PostMessage(ctx context.Context, session Session, space, channel, parent, body string) (Message, error) {
	return s.postMessage(ctx, session, space, channel, parent, body, "")
}

func (s Store) postMessage(ctx context.Context, session Session, space, channel, parent, body, mentions string) (Message, error) {
	if mentions != "" {
		ids := strings.Split(mentions, ",")
		if len(ids) > 10 {
			return Message{}, hosted.ErrDenied
		}
		for _, id := range ids {
			if !validUUID.MatchString(id) {
				return Message{}, hosted.ErrDenied
			}
		}
	}
	if !validMessageBody(body) {
		return Message{}, hosted.ErrDenied
	}
	return channelRequest(ctx, s, session, space, func(ctx context.Context, tx pgx.Tx, role hosted.Role) (Message, error) {
		if role != hosted.Owner && role != hosted.Member {
			return Message{}, hosted.ErrDenied
		}
		var id *string
		query := "SELECT hosted.post_message($1,$2,$3,$4)"
		args := []any{space, channel, parent, body}
		if mentions != "" {
			query = "SELECT hosted.post_mentioned_message($1,$2,$3,$4,string_to_array($5,',')::uuid[])"
			args = append(args, mentions)
		}
		if err := tx.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			return Message{}, err
		}
		if id == nil {
			return Message{}, hosted.ErrDenied
		}
		var m Message
		err := tx.QueryRow(ctx, "SELECT "+messageFields+" FROM hosted.messages WHERE workspace_id=$1 AND channel_id=$2 AND id=$3", space, channel, *id).Scan(&m.ID, &m.ParentID, &m.AuthorID, &m.Body, &m.CreatedAt, &m.MentionIDs)
		return m, err
	})
}

func (s Store) Messages(ctx context.Context, session Session, space, channel, after string, limit int) ([]Message, error) {
	if limit < 1 || limit > 100 {
		return nil, hosted.ErrDenied
	}
	return channelRequest(ctx, s, session, space, func(ctx context.Context, tx pgx.Tx, _ hosted.Role) ([]Message, error) {
		position, err := messagePosition(ctx, tx, space, channel, after)
		if err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, "SELECT "+messageFields+" FROM hosted.messages WHERE workspace_id=$1 AND channel_id=$2 AND position>$3 ORDER BY position LIMIT $4", space, channel, position, limit)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[Message])
	})
}

// Mention locates a shared message or reply in the current workspace.
type Mention struct {
	ChannelID string    `json:"channelID"`
	ID        string    `json:"id"`
	ParentID  string    `json:"parentID"`
	AuthorID  string    `json:"authorID"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s Store) Mentions(ctx context.Context, session Session, space, after string, limit int) ([]Mention, error) {
	if limit < 1 || limit > 100 {
		return nil, hosted.ErrDenied
	}
	return channelRequest(ctx, s, session, space, func(ctx context.Context, tx pgx.Tx, _ hosted.Role) ([]Mention, error) {
		var self string
		if err := tx.QueryRow(ctx, "SELECT id FROM hosted.export_self($1)", space).Scan(&self); err != nil {
			return nil, err
		}
		const filter = `workspace_id=$1 AND cardinality(mention_ids)>0 AND mention_ids @> ARRAY[$2::uuid]`
		args := []any{space, self, limit}
		query := `SELECT channel_id,id,coalesce(parent_id,''),author_id,body,created_at FROM hosted.messages WHERE ` + filter
		if after != "" {
			ch, id, _ := strings.Cut(after, "/")
			if !validUUID.MatchString(ch) || !validUUID.MatchString(id) {
				return nil, hosted.ErrDenied
			}
			var at time.Time
			if err := tx.QueryRow(ctx, "SELECT created_at FROM hosted.messages WHERE "+filter+" AND channel_id=$3 AND id=$4", space, self, ch, id).Scan(&at); err != nil {
				return nil, err
			}
			query += " AND (created_at,channel_id,id)<($4,$5,$6)"
			args = append(args, at, ch, id)
		}
		rows, err := tx.Query(ctx, query+" ORDER BY created_at DESC,channel_id DESC,id DESC LIMIT $3", args...)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[Mention])
	})
}

// Each member can set each kind once. Retries specify the desired state.
func (s Store) setReaction(ctx context.Context, session Session, space, channel, message, kind string, active bool) error {
	_, err := channelRequest(ctx, s, session, space, func(ctx context.Context, tx pgx.Tx, role hosted.Role) (bool, error) {
		if role == hosted.Viewer {
			return false, hosted.ErrDenied
		}
		var ok bool
		err := tx.QueryRow(ctx, "SELECT hosted.set_reaction($1,$2,$3,$4,$5)", space, channel, message, kind, active).Scan(&ok)
		if err == nil && !ok {
			return false, hosted.ErrDenied
		}
		return ok, err
	})
	return err
}

type reactionGroup struct {
	ID        string   `json:"id"`
	Like      []string `json:"like"`
	Celebrate []string `json:"celebrate"`
	Eyes      []string `json:"eyes"`
}

func (s Store) reactions(ctx context.Context, session Session, space, channel, after string, limit int) ([]reactionGroup, error) {
	return channelRequest(ctx, s, session, space, func(ctx context.Context, tx pgx.Tx, _ hosted.Role) ([]reactionGroup, error) {
		position, err := messagePosition(ctx, tx, space, channel, after)
		if err != nil {
			return nil, err
		}
		rows, err := tx.Query(ctx, `SELECT m.id,
            coalesce(array_agg(r.member_id::text ORDER BY r.member_id) FILTER (WHERE reaction='like'),'{}'),
            coalesce(array_agg(r.member_id::text ORDER BY r.member_id) FILTER (WHERE reaction='celebrate'),'{}'),
            coalesce(array_agg(r.member_id::text ORDER BY r.member_id) FILTER (WHERE reaction='eyes'),'{}')
            FROM hosted.message_reactions r JOIN hosted.messages m
              ON (r.workspace_id,r.channel_id,r.message_id)=(m.workspace_id,m.channel_id,m.id)
            WHERE m.workspace_id=$1 AND m.channel_id=$2 AND m.position>$3
            GROUP BY m.position,m.id ORDER BY m.position LIMIT $4`, space, channel, position, limit)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[reactionGroup])
	})
}

func messagePosition(ctx context.Context, tx pgx.Tx, space, channel, after string) (int64, error) {
	var position int64
	if after == "" {
		if err := tx.QueryRow(ctx, "SELECT 0 FROM hosted.channels WHERE workspace_id=$1 AND id=$2", space, channel).Scan(&position); err != nil {
			return 0, err
		}
	} else {
		if err := tx.QueryRow(ctx, "SELECT position FROM hosted.messages WHERE workspace_id=$1 AND channel_id=$2 AND id=$3", space, channel, after).Scan(&position); err != nil {
			return 0, err
		}
	}
	return position, nil
}
