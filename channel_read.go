package main

import (
	"maps"
	"net/http"
	"slices"
)

// Advance only to the message the window saw. Replies use the same append
// order as top-level messages, even when the system clock changes.
func (a *app) markChannelRead(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Through string `json:"through"`
	}
	if !a.decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	ws := &a.workspace
	ws.mu.Lock()
	next := ws.data
	current := next.ReadThrough[id]
	position := func(through string) int {
		return slices.IndexFunc(next.Messages, func(m message) bool { return m.ChannelID == id && m.ID == through })
	}
	target := position(in.Through)
	if target < 0 || target < position(current) {
		ws.mu.Unlock()
		problem(w, 409, "The channel changed. Refresh to check its latest read position.")
		return
	}
	if current != in.Through {
		next.ReadThrough = maps.Clone(next.ReadThrough)
		next.ReadThrough[id] = in.Through
		if err := a.savePersonal(next); err != nil {
			ws.mu.Unlock()
			problem(w, 409, "Could not save the read position. Check the workspace and refresh.")
			return
		}
	}
	ws.mu.Unlock()
	a.writeWorkspace(w, r, next)
}
