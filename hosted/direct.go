package hosteddb

import (
	"context"
	"encoding/json"
	"time"

	"github.com/workngn/workngn-next/internal/hosted"
)

type DirectConversation struct {
	ID       string `json:"id"`
	MemberID string `json:"memberID"`
}

type DirectMessage struct {
	ID        string    `json:"id"`
	AuthorID  string    `json:"authorID"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

func directResult[T any](ctx context.Context, s Store, session Session, query string, args ...any) (T, error) {
	var zero, result T
	raw, err := s.membershipAction(ctx, session, query, args...)
	if err != nil {
		return zero, err
	}
	if raw == "null" || json.Unmarshal([]byte(raw), &result) != nil {
		return zero, hosted.ErrUnavailable
	}
	return result, nil
}

func (s Store) OpenDirect(ctx context.Context, session Session, workspace, peer string) (DirectConversation, error) {
	if !validUUID.MatchString(peer) {
		return DirectConversation{}, hosted.ErrDenied
	}
	return directResult[DirectConversation](ctx, s, session, "SELECT hosted.open_direct($1,$2)", workspace, peer)
}

func validDirectPage(after string, limit int) bool {
	return limit >= 1 && limit <= 100 && (after == "" || validUUID.MatchString(after))
}

func (s Store) DirectList(ctx context.Context, session Session, workspace, after string, limit int) ([]DirectConversation, error) {
	if !validDirectPage(after, limit) {
		return nil, hosted.ErrDenied
	}
	return directResult[[]DirectConversation](ctx, s, session, "SELECT hosted.list_direct($1,nullif($2,'')::uuid,$3)", workspace, after, limit)
}

func (s Store) SendDirect(ctx context.Context, session Session, workspace, pair, body string) (DirectMessage, error) {
	if !validUUID.MatchString(pair) || !validMessageBody(body) {
		return DirectMessage{}, hosted.ErrDenied
	}
	return directResult[DirectMessage](ctx, s, session, "SELECT hosted.send_direct($1,$2,$3)", workspace, pair, body)
}

func (s Store) DirectMessages(ctx context.Context, session Session, workspace, pair, after string, limit int) ([]DirectMessage, error) {
	if !validUUID.MatchString(pair) || !validDirectPage(after, limit) {
		return nil, hosted.ErrDenied
	}
	return directResult[[]DirectMessage](ctx, s, session, "SELECT hosted.read_direct($1,$2,nullif($3,'')::uuid,$4)", workspace, pair, after, limit)
}
