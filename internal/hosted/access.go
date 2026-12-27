// Package hosted defines access to hosted workspaces. It has no HTTP routes
// and is independent of the local app and the computer that runs an agent.
package hosted

import (
	"context"
	"errors"
	"strings"
	"time"
)

var (
	ErrDenied      = errors.New("access denied")
	ErrUnavailable = errors.New("access check unavailable")
)

type Role string

const (
	Viewer Role = "viewer"
	Member Role = "member"
	Owner  Role = "owner"
)

type Operation string

const (
	ReadWorkspace Operation = "workspace.read"
	ManageMembers Operation = "members.manage"
	CreateTicket  Operation = "ticket.create"
	ReadTicket    Operation = "ticket.read"
	EditTicket    Operation = "ticket.edit"
)

// Target contains the only identifiers a client can select. TicketID is
// required for a specific ticket and must be empty for a workspace operation.
type Target struct {
	WorkspaceID string
	TicketID    string
}

type Session struct {
	UserID    string
	Active    bool
	ExpiresAt time.Time
}

type Membership struct {
	WorkspaceID string
	UserID      string
	Role        Role
	Active      bool
}

// Transaction belongs to one authenticated request. CurrentSession resolves
// the server's verified session reference and checks revocation. No lookup
// may take identity or permissions from client-supplied fields. Return the
// zero value without an error for missing rows. Errors mean storage failed.
type Transaction interface {
	CurrentSession(ctx context.Context) (Session, error)
	Membership(ctx context.Context, workspaceID, userID string) (Membership, error)
	Ticket(ctx context.Context, workspaceID, ticketID string) (Target, error)
}

// Authorize permits an operation only on a nil result. Perform the protected
// operation in the same transaction with the exact same target. Never cache
// the decision or use it for actions such as starting a run or publishing.
func Authorize(ctx context.Context, tx Transaction, op Operation, target Target) error {
	if !validID(target.WorkspaceID) {
		return ErrDenied
	}
	switch op {
	case ReadWorkspace, ManageMembers, CreateTicket:
		if target.TicketID != "" {
			return ErrDenied
		}
	case ReadTicket, EditTicket:
		if !validID(target.TicketID) {
			return ErrDenied
		}
	default:
		return ErrDenied
	}
	if tx == nil || ctx.Err() != nil {
		return ErrUnavailable
	}
	session, err := tx.CurrentSession(ctx)
	if err != nil {
		return ErrUnavailable
	}
	if !session.Active || !validID(session.UserID) || !time.Now().Before(session.ExpiresAt) {
		return ErrDenied
	}
	m, err := tx.Membership(ctx, target.WorkspaceID, session.UserID)
	if err != nil {
		return ErrUnavailable
	}
	if !m.Active || m.WorkspaceID != target.WorkspaceID || m.UserID != session.UserID || !permitted(m.Role, op) {
		return ErrDenied
	}
	// Query tickets only after checking membership. Two workspaces may have
	// the same ticket number. Check both parts even on a successful lookup.
	if target.TicketID != "" {
		got, err := tx.Ticket(ctx, target.WorkspaceID, target.TicketID)
		if err != nil {
			return ErrUnavailable
		}
		if got != target {
			return ErrDenied
		}
	}
	if ctx.Err() != nil {
		return ErrUnavailable
	}
	if !time.Now().Before(session.ExpiresAt) {
		return ErrDenied
	}
	return nil
}

func validID(id string) bool { return id != "" && strings.TrimSpace(id) == id }

func permitted(role Role, op Operation) bool {
	switch op {
	case ReadWorkspace, ReadTicket:
		return role == Viewer || role == Member || role == Owner
	case CreateTicket, EditTicket:
		return role == Member || role == Owner
	case ManageMembers:
		return role == Owner
	default:
		return false
	}
}
