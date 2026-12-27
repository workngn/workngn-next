package hosteddb

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/workngn/workngn-next/internal/hosted"
)

type InviteRequest struct {
	Code         string    `json:"code,omitempty"`
	Confirmation string    `json:"confirmation"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

func validRequestCode(code string) bool {
	data, err := base64.RawURLEncoding.Strict().DecodeString(code)
	return len(code) == 43 && err == nil && len(data) == 32
}

func codeDigest(code string) string {
	hash := sha256.Sum256([]byte(code))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

func (s Store) RequestInvite(ctx context.Context, session Session, space string) (InviteRequest, error) {
	code := nonce()
	request, err := s.requestDetails(ctx, session, space, code, "SELECT hosted.request_invite($1,$2)")
	if err != nil {
		return InviteRequest{}, err
	}
	request.Code = code
	return request, nil
}

func (s Store) ReadRequest(ctx context.Context, session Session, space, code string) (InviteRequest, error) {
	return s.requestDetails(ctx, session, space, code, "SELECT hosted.read_request($1,$2)")
}

func (s Store) requestDetails(ctx context.Context, session Session, space, code, query string) (InviteRequest, error) {
	if !validUUID.MatchString(space) || !validRequestCode(code) {
		return InviteRequest{}, hosted.ErrDenied
	}
	raw, err := s.membershipAction(ctx, session, query, space, codeDigest(code))
	if err != nil {
		return InviteRequest{}, err
	}
	var out InviteRequest
	if json.Unmarshal([]byte(raw), &out) != nil || !validUUID.MatchString(out.Confirmation) || out.Code != "" {
		return InviteRequest{}, hosted.ErrUnavailable
	}
	if !time.Now().Before(out.ExpiresAt) {
		return InviteRequest{}, hosted.ErrDenied
	}
	return out, nil
}

func (s Store) RevokeRequest(ctx context.Context, session Session, space, code string) error {
	if !validUUID.MatchString(space) || !validRequestCode(code) {
		return hosted.ErrDenied
	}
	_, err := s.membershipAction(ctx, session, "SELECT hosted.revoke_request($1,$2)", space, codeDigest(code))
	return err
}

func (s Store) ConfirmRequest(ctx context.Context, session Session, space, code, confirmation string, role hosted.Role) (string, error) {
	if !validUUID.MatchString(space) || !validRequestCode(code) || !validUUID.MatchString(confirmation) || (role != hosted.Member && role != hosted.Viewer) {
		return "", hosted.ErrDenied
	}
	return s.membershipAction(ctx, session, "SELECT hosted.confirm_request($1,$2,$3,$4)", space, codeDigest(code), confirmation, string(role))
}
