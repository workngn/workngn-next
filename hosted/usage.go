package hosteddb

import (
	"context"
	"encoding/json"

	"github.com/workngn/workngn-next/internal/hosted"
)

// Usage counts current records, including every active workspace role.
// Messages excludes replies. A nil SeatLimit means no configured plan.
type Usage struct {
	Plan        string `json:"plan"`
	SeatLimit   *int   `json:"seatLimit"`
	ActiveSeats int64  `json:"activeSeats"`
	Channels    int64  `json:"channels"`
	Messages    int64  `json:"messages"`
	Replies     int64  `json:"replies"`
	Tickets     int64  `json:"tickets"`
}

func (s Store) Usage(ctx context.Context, session Session, space string) (Usage, error) {
	raw, err := s.membershipAction(ctx, session, "SELECT hosted.workspace_usage($1)", space)
	if err != nil {
		return Usage{}, err
	}
	var usage Usage
	if json.Unmarshal([]byte(raw), &usage) != nil || usage.ActiveSeats < 1 || (usage.Plan == "") != (usage.SeatLimit == nil) || usage.SeatLimit != nil && *usage.SeatLimit < 1 {
		return Usage{}, hosted.ErrUnavailable
	}
	return usage, nil
}
