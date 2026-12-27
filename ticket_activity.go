package main

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"time"
)

// Only these structured fields are safe to keep in history. Assignees use their
// workspace IDs so the activity never copies a profile or its instructions.
type ticketEvent struct {
	At      time.Time      `json:"at"`
	Created bool           `json:"created,omitempty"`
	Changes []ticketChange `json:"changes"`
}

type ticketChange struct {
	Field string  `json:"field"`
	From  *string `json:"from,omitempty"`
	To    *string `json:"to"`
}

func (w *workspaceData) recordTicket(before, after workItem, created bool) {
	event := ticketEvent{At: time.Now().UTC(), Created: created}
	add := func(field, from, to string) {
		if !created && from == to {
			return
		}
		change := ticketChange{Field: field, To: &to}
		if !created {
			change.From = &from
		}
		event.Changes = append(event.Changes, change)
	}
	add("assigneeID", before.AssigneeID, after.AssigneeID)
	add("status", before.Status, after.Status)
	add("priority", before.Priority, after.Priority)
	if !created || after.StoryPoints != "" {
		add("storyPoints", before.StoryPoints, after.StoryPoints)
	}
	if len(event.Changes) == 0 {
		return
	}
	// Other windows may still be reading the previous snapshot. Publish the
	// ticket and all its changes only once the same workspace save succeeds.
	history := maps.Clone(w.TicketActivity)
	if history == nil {
		history = make(map[string][]ticketEvent)
	}
	history[after.ID] = append(slices.Clip(history[after.ID]), event)
	w.TicketActivity = history
}

// Blank is unestimated. Zero is an explicit estimate.
func validStoryPoints(value string) bool {
	if value == "" {
		return true
	}
	n, err := strconv.Atoi(value)
	return err == nil && n >= 0 && n <= 999 && strconv.Itoa(n) == value
}

// Checkout files cannot carry personal estimates, including cleared ones.
func (w workspaceData) hasEstimates() bool {
	for _, item := range w.Items {
		if item.StoryPoints != "" {
			return true
		}
		for _, event := range w.TicketActivity[item.ID] {
			for _, change := range event.Changes {
				if change.Field == "storyPoints" {
					return true
				}
			}
		}
	}
	return false
}

func validTicketValue(field, value string, assigned map[string]bool) bool {
	switch field {
	case "storyPoints":
		return validStoryPoints(value)
	case "assigneeID":
		return assigned[value]
	case "priority":
		return slices.Contains([]string{"low", "normal", "high", "urgent"}, value)
	case "status":
		return slices.Contains([]string{"backlog", "in_progress", "review", "done"}, value)
	}
	return false
}

// Replay backwards from the current ticket. A legacy ticket can have changes
// without a creation event. Nothing before its first recorded change is known.
func (w workspaceData) validateTicketActivity(assigned map[string]bool) error {
	if len(w.TicketActivity) == 0 {
		return nil
	}
	invalid := errors.New("Cannot verify the saved ticket activity.")
	found := 0
	for _, item := range w.Items {
		history, ok := w.TicketActivity[item.ID]
		if !ok {
			continue
		}
		found++
		if len(history) == 0 {
			return invalid
		}
		values := map[string]string{"assigneeID": item.AssigneeID, "status": item.Status, "priority": item.Priority, "storyPoints": item.StoryPoints}
		for i, event := range slices.Backward(history) {
			if event.At.IsZero() || len(event.Changes) == 0 || len(event.Changes) > len(values) ||
				event.Created && i != 0 {
				return invalid
			}
			seen := map[string]bool{}
			for _, change := range event.Changes {
				value, known := values[change.Field]
				if !known || seen[change.Field] || change.To == nil || *change.To != value || event.Created != (change.From == nil) {
					return invalid
				}
				seen[change.Field] = true
				if change.From != nil {
					if *change.From == value || !validTicketValue(change.Field, *change.From, assigned) {
						return invalid
					}
					values[change.Field] = *change.From
				}
			}
			// Legacy creation records contain the three required fields only.
			if event.Created && (!seen["priority"] || !seen["status"] || !seen["assigneeID"] || seen["storyPoints"] != (values["storyPoints"] != "")) {
				return invalid
			}
		}
	}
	if found != len(w.TicketActivity) {
		return invalid
	}
	return nil
}
