package hosteddb

import (
	"context"
	"encoding/json"
	"regexp"

	"github.com/workngn/workngn-next/internal/hosted"
)

type SimulatedInvoice struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Plan   string `json:"plan"`
}

type Simulation struct {
	Status   string             `json:"status"`
	Invoices []SimulatedInvoice `json:"invoices"`
}

var invoiceID = regexp.MustCompile(`^i[0-9]{1,16}$`)

func (sim *Simulation) matches(plan string, limit *int) bool {
	if sim == nil {
		return true
	}
	if limit == nil || len(sim.Invoices) < 1 || len(sim.Invoices) > 5 {
		return false
	}
	for _, inv := range sim.Invoices {
		if !invoiceID.MatchString(inv.ID) || (inv.Plan != "Test 3" && inv.Plan != "Test 8") ||
			(inv.Status != "failed" && inv.Status != "paid" && inv.Status != "refunded") {
			return false
		}
	}
	latest := sim.Invoices[0]
	if sim.Status == "cancelled" {
		return plan == "Test cancelled" && *limit == 1
	}
	if sim.Status != latest.Status {
		return false
	}
	if sim.Status == "paid" {
		return plan == latest.Plan && ((plan == "Test 3" && *limit == 3) || (plan == "Test 8" && *limit == 8))
	}
	return plan == "Test "+sim.Status && *limit == 1
}

// Usage counts current records, including every active workspace role.
// Messages excludes replies. A nil SeatLimit means no configured plan.
type Usage struct {
	Simulation  *Simulation `json:"simulation,omitempty"`
	Plan        string      `json:"plan"`
	SeatLimit   *int        `json:"seatLimit"`
	ActiveSeats int64       `json:"activeSeats"`
	Channels    int64       `json:"channels"`
	Messages    int64       `json:"messages"`
	Replies     int64       `json:"replies"`
	Tickets     int64       `json:"tickets"`
}

func (s Store) Usage(ctx context.Context, session Session, space string) (Usage, error) {
	raw, err := s.membershipAction(ctx, session, "SELECT hosted.workspace_usage($1)", space)
	if err != nil {
		return Usage{}, err
	}
	var usage Usage
	if json.Unmarshal([]byte(raw), &usage) != nil || !usage.Simulation.matches(usage.Plan, usage.SeatLimit) || usage.ActiveSeats < 1 || (usage.Plan == "") != (usage.SeatLimit == nil) || usage.SeatLimit != nil && *usage.SeatLimit < 1 {
		return Usage{}, hosted.ErrUnavailable
	}
	return usage, nil
}
