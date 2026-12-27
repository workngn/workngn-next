// Package hosteddb persists hosted tickets independently of the local app.
package hosteddb

import (
	"context"
	_ "embed"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/workngn/workngn-next/internal/hosted"
)

//go:embed migrations/001_tickets.sql
var firstMigration string

//go:embed migrations/002_runtime.sql
var runtimeMigration string

//go:embed migrations/003_invitations.sql
var invitationMigration string

//go:embed migrations/004_channels.sql
var channelMigration string

//go:embed migrations/005_invitation_preview.sql
var invitationPreviewMigration string

//go:embed migrations/006_ticket_sources.sql
var sourceMigration string

//go:embed migrations/007_workspace_directory.sql
var directoryMigration string

//go:embed migrations/008_ticket_versions.sql
var versionMigration string

//go:embed migrations/009_workspace_usage.sql
var usageMigration string

//go:embed migrations/010_ticket_activity.sql
var activityMigration string

//go:embed migrations/011_member_names.sql
var nameMigration string

//go:embed migrations/012_contributions.sql
var contributionMigration string

//go:embed migrations/013_invite_requests.sql
var inviteRequestMigration string

//go:embed migrations/014_direct.sql
var directMigration string

//go:embed migrations/015_ticket_checklists.sql
var checklistMigration string

//go:embed migrations/016_account_closure.sql
var closureMigration string

//go:embed migrations/017_ownership.sql
var ownershipMigration string

//go:embed migrations/018_mentions.sql
var mentionMigration string

//go:embed migrations/019_reactions.sql
var reactionMigration string

func schemaMigrations() []string {
	return []string{firstMigration, runtimeMigration, invitationMigration, channelMigration, invitationPreviewMigration, sourceMigration, directoryMigration, versionMigration, usageMigration, activityMigration, nameMigration, contributionMigration, inviteRequestMigration, directMigration, checklistMigration, closureMigration, ownershipMigration, mentionMigration, reactionMigration}
}

// Migrate initializes an empty staging database once. Never run at request time.
func Migrate(ctx context.Context, db *pgxpool.Pool) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		for _, sql := range schemaMigrations() {
			if _, err := tx.Exec(ctx, sql); err != nil {
				return err
			}
		}
		return nil
	})
}

// Store requires a server-resolved session for every operation.
// Identity, workspace role and session validity always come from PostgreSQL.
type Store struct{ DB *pgxpool.Pool }

var ErrTicketConflict = errors.New("ticket changed")

type Revision struct {
	Triage
	Body    string `json:"body"`
	Version string `json:"version"`
}

func (s Store) Read(ctx context.Context, session Session, t hosted.Target) (Revision, error) {
	return s.request(ctx, session, hosted.ReadTicket, t, "", "", nil)
}

func (s Store) Create(ctx context.Context, session Session, t hosted.Target, body string) error {
	_, err := s.request(ctx, session, hosted.CreateTicket, t, body, "", nil)
	return err
}

func (s Store) Edit(ctx context.Context, session Session, t hosted.Target, body, version string) (Revision, error) {
	return s.request(ctx, session, hosted.EditTicket, t, body, version, nil)
}

func (s Store) request(ctx context.Context, session Session, op hosted.Operation, t hosted.Target, body, version string, triage *Triage) (Revision, error) {
	if s.DB == nil {
		return Revision{}, hosted.ErrUnavailable
	}
	if session.ref == "" || t.TicketID == "" || strings.TrimSpace(t.TicketID) != t.TicketID {
		return Revision{}, hosted.ErrDenied
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Revision{}, hosted.ErrUnavailable
	}
	defer tx.Rollback(ctx)
	if err := bind(ctx, tx, session.ref); err != nil {
		return Revision{}, hosted.ErrUnavailable
	}

	// Creation checks workspace authority before a ticket exists. Only the
	// explicit INSERT may choose a new ID within that authorized workspace.
	target := t
	if op == hosted.CreateTicket {
		target.TicketID = ""
	}
	req := &request{tx: tx, writing: op == hosted.EditTicket}
	if err := hosted.Authorize(ctx, req, op, target); err != nil {
		return Revision{}, err
	}
	var result Revision
	switch op {
	case hosted.ReadTicket:
		result = req.current
	case hosted.CreateTicket:
		err = tx.QueryRow(ctx, `INSERT INTO hosted.tickets (workspace_id,id,body) VALUES ($1,$2,$3) RETURNING id`, t.WorkspaceID, t.TicketID, body).Scan(new(string))
	case hosted.EditTicket:
		// Authorize holds session and membership locks and reads the latest
		// ticket FOR UPDATE. Never disclose a stale version before these checks.
		if req.current.Version != version {
			return Revision{}, ErrTicketConflict
		}
		var row pgx.Row
		if triage == nil {
			row = tx.QueryRow(ctx, `UPDATE hosted.tickets SET body=$3
 WHERE workspace_id=$1 AND id=$2 AND version=$4::uuid RETURNING `+revisionFields,
				t.WorkspaceID, t.TicketID, body, version)
		} else {
			row = tx.QueryRow(ctx, `UPDATE hosted.tickets SET status=$3,priority=$4,assignee_id=nullif($5,'')::uuid
 WHERE workspace_id=$1 AND id=$2 AND version=$6::uuid RETURNING `+revisionFields,
				t.WorkspaceID, t.TicketID, triage.Status, triage.Priority, triage.AssigneeID, version)
		}
		err = row.Scan(&result.Body, &result.Version, &result.Status, &result.Priority, &result.AssigneeID)
		var dbErr *pgconn.PgError
		if errors.As(err, &dbErr) && dbErr.Code == "P1001" {
			return Revision{}, hosted.ErrDenied
		}
	default:
		return Revision{}, hosted.ErrDenied
	}
	if err != nil {
		return Revision{}, hosted.ErrUnavailable
	}
	if !time.Now().Before(req.expires) {
		return Revision{}, hosted.ErrDenied
	}
	if err := tx.Commit(ctx); err != nil {
		return Revision{}, hosted.ErrUnavailable
	}
	return result, nil
}

// Hold shared row locks through commit to serialize revocation and role
// changes with reads and writes. Lock in session, membership, ticket order.
type request struct {
	tx      pgx.Tx
	current Revision
	expires time.Time
	writing bool
}

func (r *request) CurrentSession(ctx context.Context) (hosted.Session, error) {
	var s hosted.Session
	err := r.tx.QueryRow(ctx, `SELECT user_id,expires_at FROM hosted.resolve_session()`).Scan(&s.UserID, &s.ExpiresAt)
	s.Active = err == nil
	r.expires = s.ExpiresAt
	return s, lookupError(err)
}

func (r *request) Membership(ctx context.Context, workspace, user string) (hosted.Membership, error) {
	var m hosted.Membership
	err := r.tx.QueryRow(ctx, `SELECT user_id,role FROM hosted.resolve_membership($1) WHERE user_id=$2`, workspace, user).Scan(&m.UserID, &m.Role)
	if err == nil {
		m.WorkspaceID = workspace
		m.Active = true
	}
	return m, lookupError(err)
}

const revisionFields = `body,version::text,status,priority,coalesce(assignee_id::text,'')`

func (r *request) Ticket(ctx context.Context, workspace, id string) (hosted.Target, error) {
	query := `SELECT workspace_id,id,` + revisionFields + ` FROM hosted.tickets WHERE workspace_id=$1 AND id=$2`
	if r.writing {
		query += " FOR UPDATE"
	}
	var t hosted.Target
	err := r.tx.QueryRow(ctx, query, workspace, id).Scan(&t.WorkspaceID, &t.TicketID, &r.current.Body, &r.current.Version, &r.current.Status, &r.current.Priority, &r.current.AssigneeID)
	return t, lookupError(err)
}

func lookupError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

func bind(ctx context.Context, tx pgx.Tx, ref string) error {
	_, err := tx.Exec(ctx, "SELECT set_config('workngn.session',$1,true)", ref)
	return err
}
