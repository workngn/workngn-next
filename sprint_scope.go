package main

import (
	"errors"
	"maps"
	"slices"
	"time"
)

type scopeChange struct {
	At      time.Time `json:"at"`
	Added   []string  `json:"added,omitempty"`
	Removed []string  `json:"removed,omitempty"`
}

// Retain the original membership on the first active change. An older sprint
// with no recorded adjustments needs no new fields or migration.
func (s *sprint) reviseScope(items []workItem, ids []string) error {
	before, after := map[string]bool{}, map[string]bool{}
	for _, id := range s.Tickets {
		before[id] = true
	}
	for _, id := range ids {
		after[id] = true
	}
	change := scopeChange{At: time.Now().UTC()}
	for _, t := range items {
		if before[t.ID] == after[t.ID] {
			continue
		}
		if t.Status == "done" {
			return errors.New("Keep finished tickets in their current scope.")
		}
		if after[t.ID] {
			change.Added = append(change.Added, t.ID)
		} else {
			change.Removed = append(change.Removed, t.ID)
		}
	}
	if len(change.Added)+len(change.Removed) == 0 {
		return errors.New("Choose at least one change to the sprint.")
	}
	if len(s.Changes) == 0 {
		s.InitialScope = s.Tickets
	}
	s.Changes = append(slices.Clip(s.Changes), change)
	s.Tickets = ids
	return nil
}

// Replay the recorded changes in save order. Ticket statuses can change
// independently after each review, including after the sprint is completed.
func (s sprint) validScope(projects map[string]string, members map[string]bool) bool {
	if len(s.Changes) == 0 {
		return len(s.InitialScope) == 0
	}
	if s.State == "planned" || len(s.InitialScope) == 0 {
		return false
	}
	scope := map[string]bool{}
	for _, id := range s.InitialScope {
		if projects[id] != s.ProjectID || scope[id] {
			return false
		}
		scope[id] = true
	}
	for _, change := range s.Changes {
		if change.At.IsZero() || len(change.Added)+len(change.Removed) == 0 {
			return false
		}
		removed := map[string]bool{}
		for _, id := range change.Removed {
			if !scope[id] {
				return false
			}
			delete(scope, id)
			removed[id] = true
		}
		for _, id := range change.Added {
			if projects[id] != s.ProjectID || scope[id] || removed[id] {
				return false
			}
			scope[id] = true
		}
		if len(scope) == 0 {
			return false
		}
	}
	return maps.Equal(scope, members)
}
