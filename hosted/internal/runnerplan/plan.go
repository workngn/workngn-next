// Package runnerplan is the closed vocabulary shared by the local runner
// and its staging verifier. Ticket text is data and is never executed.
package runnerplan

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const Action = "offline-checklist-v1"

type Offer struct {
	Challenge string    `json:"challenge,omitempty"`
	ID        string    `json:"id"`
	Action    string    `json:"action"`
	Ticket    string    `json:"ticketID"`
	Version   string    `json:"version"`
	Body      string    `json:"body"`
	Status    string    `json:"status"`
	Until     time.Time `json:"until"`
	Result    string    `json:"result,omitempty"`
}

func (o Offer) Valid() bool {
	return o.Action == Action && o.Ticket != "" && len(o.Ticket) <= 480 && utf8.ValidString(o.Ticket) && o.Version != "" &&
		strings.TrimSpace(o.Body) != "" && len(o.Body) <= 32768 && utf8.ValidString(o.Body)
}

// Checklist preserves every nonblank ticket line in order. It neither
// infers actions nor claims that any of the steps have been completed.
func (o Offer) Checklist() string {
	var text strings.Builder
	fmt.Fprintf(&text, "[ ] Confirm the scope of %s with its author.\n", o.Ticket)
	for line := range strings.SplitSeq(o.Body, "\n") {
		if step := strings.TrimSpace(line); step != "" {
			fmt.Fprintf(&text, "[ ] %s\n", step)
		}
	}
	text.WriteString("[ ] Record verification evidence and request a second review.")
	return text.String()
}
