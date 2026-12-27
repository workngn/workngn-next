package hosteddb

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/workngn/workngn-next/internal/hosted"
)

const maxContributions = 25

// A contribution omits linked tickets, parent text, other
// participants and every identifier used for sign-in or authorization.
type Contribution struct {
	ChannelID string    `json:"channelID"`
	ID        string    `json:"id"`
	ParentID  string    `json:"parentID"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

type ContributionPage struct {
	Name     string         `json:"name"`
	Messages []Contribution `json:"messages"`
}

func (s Store) Contributions(ctx context.Context, session Session, workspace, channel, message string, limit int) (ContributionPage, error) {
	if limit < 1 || limit > maxContributions || (channel == "") != (message == "") {
		return ContributionPage{}, hosted.ErrDenied
	}
	return channelRequest(ctx, s, session, workspace, func(ctx context.Context, tx pgx.Tx, _ hosted.Role) (ContributionPage, error) {
		var page ContributionPage
		var author string
		if err := tx.QueryRow(ctx, "SELECT id,name FROM hosted.export_self($1)", workspace).Scan(&author, &page.Name); err != nil {
			return ContributionPage{}, err
		}

		// Positions are local to a channel. Resolve both cursor fields under
		// the same author filter, including when requesting an empty final page.
		var position int64
		if channel != "" {
			err := tx.QueryRow(ctx, `SELECT position FROM hosted.messages
 WHERE workspace_id=$1 AND author_id=$2 AND channel_id=$3 AND id=$4`, workspace, author, channel, message).Scan(&position)
			if err != nil {
				return ContributionPage{}, err
			}
		}
		rows, err := tx.Query(ctx, `
 SELECT channel_id,id,coalesce(parent_id,''),body,created_at FROM hosted.messages
 WHERE workspace_id=$1 AND author_id=$2 AND (channel_id,position)>($3,$4)
 ORDER BY channel_id,position LIMIT $5`, workspace, author, channel, position, limit)
		if err != nil {
			return ContributionPage{}, err
		}
		page.Messages, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Contribution])
		return page, err
	})
}
