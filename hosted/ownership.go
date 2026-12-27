package hosteddb

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/workngn/workngn-next/internal/hosted"
)

type ownershipDetails struct {
	State         string     `json:"state"`
	Name          string     `json:"name"`
	WorkspaceID   string     `json:"workspaceID"`
	OwnerID       string     `json:"ownerID"`
	OwnerName     string     `json:"ownerName"`
	MemberID      string     `json:"memberID"`
	MemberName    string     `json:"memberName"`
	ConfirmBefore time.Time  `json:"confirmBefore"`
	Confirmation  string     `json:"confirmation"`
	ExpiresAt     *time.Time `json:"expiresAt,omitempty"`
}

func (s Store) ownership(ctx context.Context, session Session, path string, in map[string]string) (any, error) {
	operation := strings.TrimPrefix(path, "/api/ownership/")
	var target, confirmation *string
	if !validUUID.MatchString(in["workspaceID"]) {
		return nil, errMalformed
	}
	if operation == "review" {
		if !fields(in, "workspaceID", "memberID") {
			return nil, errMalformed
		}
		if ref := in["memberID"]; ref != "" {
			if !validUUID.MatchString(ref) {
				return nil, errMalformed
			}
			target = &ref
		}
	} else {
		ref := in["confirmation"]
		if !fields(in, "workspaceID", "confirmation") || !validUUID.MatchString(ref) {
			return nil, errMalformed
		}
		confirmation = &ref
	}
	raw, err := s.exclusiveAction(ctx, session, "SELECT hosted.ownership($1,$2,$3,$4)", in["workspaceID"], operation, target, confirmation)
	if err != nil {
		return nil, err
	}
	if operation != "review" {
		return nil, nil
	}
	var details ownershipDetails
	if json.Unmarshal([]byte(raw), &details) != nil {
		return nil, hosted.ErrUnavailable
	}
	switch details.State {
	case "choose", "busy", "none":
		return map[string]string{"state": details.State}, nil
	case "incoming", "outgoing", "proposed":
		if details.WorkspaceID != in["workspaceID"] || details.Name == "" || details.OwnerID == details.MemberID ||
			!validUUID.MatchString(details.MemberID) || !validUUID.MatchString(details.OwnerID) ||
			!validUUID.MatchString(details.Confirmation) || details.ConfirmBefore.IsZero() ||
			(details.ExpiresAt == nil) != (details.State == "proposed") {
			return nil, hosted.ErrUnavailable
		}
		return details, nil
	default:
		return nil, hosted.ErrUnavailable
	}
}
