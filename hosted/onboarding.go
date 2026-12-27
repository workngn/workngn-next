package hosteddb

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/workngn/workngn-next/internal/hosted"
)

// CreateWorkspace creates a fresh tenant and assigns the signed-in user as
// its initial owner. Neither identifier is selected by the browser.
func (s Store) CreateWorkspace(ctx context.Context, session Session, name string) (string, error) {
	name = strings.TrimSpace(name)
	if session.ref == "" || name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 120 || strings.ContainsRune(name, 0) {
		return "", hosted.ErrDenied
	}
	if s.DB == nil {
		return "", hosted.ErrUnavailable
	}
	var workspace *string
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := bind(ctx, tx, session.ref); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "SELECT hosted.create_workspace($1)", name).Scan(&workspace)
	})
	if err != nil {
		return "", hosted.ErrUnavailable
	}
	if workspace == nil {
		return "", hosted.ErrDenied
	}
	return *workspace, nil
}
