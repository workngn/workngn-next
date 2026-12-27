package hosteddb

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/workngn/workngn-next/internal/hosted"
)

type Member struct {
	ID   string      `json:"id"`
	Name string      `json:"name"`
	Role hosted.Role `json:"role"`
	Self bool        `json:"self"`
}

var ErrNameConflict = errors.New("name changed")

func validMemberName(name string) bool {
	return utf8.ValidString(name) && utf8.RuneCountInString(name) <= 60 && name == strings.TrimSpace(name) && !strings.ContainsFunc(name, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029'
	})
}

func (s Store) Choices(ctx context.Context, session Session, workspace, after string, limit int) ([]Member, error) {
	return s.members(ctx, session, workspace, after, limit, true)
}

func (s Store) members(ctx context.Context, session Session, workspace, after string, limit int, assignable bool) ([]Member, error) {
	if limit < 1 || limit > 100 || (after != "" && !validUUID.MatchString(after)) {
		return nil, hosted.ErrDenied
	}
	return channelRequest(ctx, s, session, workspace, func(ctx context.Context, tx pgx.Tx, _ hosted.Role) ([]Member, error) {
		rows, err := tx.Query(ctx, `SELECT id,name,role,self FROM hosted.member_directory($1,nullif($2,'')::uuid,$3,$4)`, workspace, after, limit, assignable)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowToStructByPos[Member])
	})
}

func (s Store) SetMemberName(ctx context.Context, session Session, workspace, expected, name string) (Member, error) {
	if !validMemberName(expected) || !validMemberName(name) {
		return Member{}, hosted.ErrDenied
	}
	return channelRequest(ctx, s, session, workspace, func(ctx context.Context, tx pgx.Tx, _ hosted.Role) (Member, error) {
		var m Member
		err := tx.QueryRow(ctx, `SELECT id,name,role,self FROM hosted.set_member_name($1,$2,$3)`, workspace, expected, name).Scan(&m.ID, &m.Name, &m.Role, &m.Self)
		if errors.Is(err, pgx.ErrNoRows) {
			return Member{}, ErrNameConflict
		}
		return m, err
	})
}
