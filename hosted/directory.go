package hosteddb

import (
	"context"
	"encoding/json"

	"github.com/workngn/workngn-next/internal/hosted"
)

type Workspace struct {
	ID   string      `json:"id"`
	Name string      `json:"name"`
	Role hosted.Role `json:"role"`
}

// Workspaces returns current memberships without accepting a user ID from the caller.
func (s Store) Workspaces(ctx context.Context, session Session) ([]Workspace, error) {
	raw, err := s.membershipAction(ctx, session, "SELECT hosted.list_workspaces()")
	if err != nil {
		return nil, err
	}
	var entries []Workspace
	if json.Unmarshal([]byte(raw), &entries) != nil || entries == nil {
		return nil, hosted.ErrUnavailable
	}
	for _, e := range entries {
		if e.ID == "" || e.Name == "" || (e.Role != hosted.Viewer && e.Role != hosted.Member && e.Role != hosted.Owner) {
			return nil, hosted.ErrUnavailable
		}
	}
	return entries, nil
}
