package hosteddb

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/workngn/workngn-next/internal/hosted"
)

// The recipient is the exact identity to invite. It never identifies the actor.
func validRecipient(subject Subject) bool {
	for _, field := range []string{subject.Issuer, subject.ID} {
		if field == "" || !utf8.ValidString(field) || len(field) > 512 || strings.TrimSpace(field) != field || strings.ContainsRune(field, 0) {
			return false
		}
	}
	return true
}

// Invite supersedes a pending invitation to this identity. The returned ID
// identifies the invitation but cannot grant access without matching sign-in.
func (s Store) Invite(ctx context.Context, session Session, workspace string, recipient Subject, role hosted.Role) (string, error) {
	if !validRecipient(recipient) || (role != hosted.Viewer && role != hosted.Member) {
		return "", hosted.ErrDenied
	}
	return s.membershipAction(ctx, session, `SELECT hosted.invite($1,$2,$3,$4)`, workspace, recipient.Issuer, recipient.ID, string(role))
}

type InvitationPreview struct {
	Name string      `json:"name"`
	Role hosted.Role `json:"role"`
}

// PreviewInvite reveals only a current offer. AcceptInvite checks the
// invitation again, including any revocation since this read.
func (s Store) PreviewInvite(ctx context.Context, session Session, workspace, id string) (InvitationPreview, error) {
	raw, err := s.membershipAction(ctx, session, "SELECT hosted.preview_invite($1,$2)", workspace, id)
	if err != nil {
		return InvitationPreview{}, err
	}
	var preview InvitationPreview
	if json.Unmarshal([]byte(raw), &preview) != nil || preview.Name == "" ||
		(preview.Role != hosted.Viewer && preview.Role != hosted.Member) {
		return InvitationPreview{}, hosted.ErrUnavailable
	}
	return preview, nil
}

func (s Store) RevokeInvite(ctx context.Context, session Session, workspace, id string) error {
	_, err := s.membershipAction(ctx, session, `SELECT hosted.revoke_invite($1,$2)`, workspace, id)
	return err
}

func (s Store) AcceptInvite(ctx context.Context, session Session, workspace, id string) error {
	_, err := s.membershipAction(ctx, session, `SELECT hosted.accept_invite($1,$2)`, workspace, id)
	return err
}

func (s Store) ChangeRole(ctx context.Context, session Session, workspace string, member Subject, role hosted.Role) error {
	if !validRecipient(member) || (role != hosted.Member && role != hosted.Viewer && role != hosted.Owner) {
		return hosted.ErrDenied
	}
	_, err := s.membershipAction(ctx, session, `SELECT hosted.change_member($1,$2,$3,$4)`, workspace, member.Issuer, member.ID, string(role))
	return err
}

func (s Store) RemoveMember(ctx context.Context, session Session, workspace string, member Subject) error {
	if !validRecipient(member) {
		return hosted.ErrDenied
	}
	_, err := s.membershipAction(ctx, session, `SELECT hosted.change_member($1,$2,$3,NULL)`, workspace, member.Issuer, member.ID)
	return err
}

// The database locks the workspace before checking current owner permissions.
// This prevents two owners from concurrently removing the last owner.
func (s Store) membershipAction(ctx context.Context, session Session, query string, args ...any) (string, error) {
	var result *string
	err := s.withSession(ctx, session, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, query, args...).Scan(&result); err != nil {
			return err
		}
		if result == nil {
			return hosted.ErrDenied
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return *result, nil
}

// A resume only checks the existing session. Other callers may run an
// operation while holding the same session lock through commit.
func (s Store) withSession(ctx context.Context, session Session, operation func(context.Context, pgx.Tx) error) error {
	if s.DB == nil {
		return hosted.ErrUnavailable
	}
	if session.ref == "" {
		return hosted.ErrDenied
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	err := pgx.BeginTxFunc(ctx, s.DB, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if err := bind(ctx, tx, session.ref); err != nil {
			return err
		}
		user, err := (&request{tx: tx}).CurrentSession(ctx)
		if err != nil {
			return err
		}
		if !user.Active {
			return hosted.ErrDenied
		}
		if operation != nil {
			if err := operation(ctx, tx); err != nil {
				return err
			}
		}
		if !time.Now().Before(user.ExpiresAt) {
			return hosted.ErrDenied
		}
		return nil
	})
	if errors.Is(err, hosted.ErrDenied) {
		return hosted.ErrDenied
	}
	if err != nil {
		return hosted.ErrUnavailable
	}
	return nil
}
