package hosteddb

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/workngn/workngn-next/internal/hosted"
)

var ErrClosureChanged = errors.New("review account memberships again")

type ClosureReview struct {
	Memberships int `json:"memberships"`
	Blocking    []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"blocking"`
	ExpiresAt    time.Time `json:"expiresAt"`
	Confirmation string    `json:"confirmation,omitempty"`
}

func (s Store) PrepareClosure(ctx context.Context, session Session) (ClosureReview, error) {
	raw, err := s.exclusiveAction(ctx, session, "SELECT hosted.prepare_closure()")
	if err != nil {
		return ClosureReview{}, err
	}
	var v ClosureReview
	if json.Unmarshal([]byte(raw), &v) != nil || v.Blocking == nil || v.ExpiresAt.IsZero() ||
		(len(v.Blocking) == 0) != validUUID.MatchString(v.Confirmation) {
		return ClosureReview{}, hosted.ErrUnavailable
	}
	return v, nil
}

func (s Store) CloseAccount(ctx context.Context, session Session, confirmation string) error {
	if !validUUID.MatchString(confirmation) {
		return hosted.ErrDenied
	}
	result, err := s.exclusiveAction(ctx, session, "SELECT hosted.close_account($1)", confirmation)
	if err != nil {
		return err
	}
	switch result {
	case "changed":
		return ErrClosureChanged
	case "closed":
		return nil
	default:
		return hosted.ErrUnavailable
	}
}

// These operations acquire their own exclusive session locks. A shared lock
// before close_account would invert its user/session ordering.
func (s Store) exclusiveAction(ctx context.Context, session Session, query string, args ...any) (string, error) {
	if s.DB == nil {
		return "", hosted.ErrUnavailable
	}
	if session.ref == "" {
		return "", hosted.ErrDenied
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var result *string
	err := pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if err := bind(ctx, tx, session.ref); err != nil {
			return err
		}
		return tx.QueryRow(ctx, query, args...).Scan(&result)
	})
	if err != nil {
		return "", hosted.ErrUnavailable
	}
	if result == nil {
		return "", hosted.ErrDenied
	}
	return *result, nil
}
