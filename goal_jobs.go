package main

import (
	"net/http"
	"slices"
	"strings"
)

type goalJob struct {
	ItemID   string `json:"itemID"`
	Approved bool   `json:"approved"`
	TicketID string `json:"ticketID"`
	RunID    string `json:"runID"`
}
type goalDispatch struct {
	Revision string    `json:"revision"`
	Jobs     []goalJob `json:"jobs"`
}

func (a *app) goalBriefs(w http.ResponseWriter, r *http.Request) {
	var d goalDispatch
	if !a.decode(w, r, &d) {
		return
	}
	if d.Revision == "" || len(d.Jobs) == 0 || len(d.Jobs) > len(a.localJobs) || slices.ContainsFunc(d.Jobs, func(j goalJob) bool { return !j.Approved || j.ItemID == "" }) {
		problem(w, 400, "Review and approve each local brief before starting.")
		return
	}
	a.runBriefs(w, r, -1, ticket{}, &d)
}

// Called with workspace.mu then app.mu held. Stage every link in one private
// ticket snapshot so a stale selection cannot start part of a batch.
func (a *app) goalSelection(parentID string, d goalDispatch) ([]ticket, []int) {
	ws := &a.workspace
	data := ws.data
	if !a.sameSnapshot(ws.path, ws.last) || data.planRevisions(data.agentRevisions())[parentID] != d.Revision {
		return nil, nil
	}
	idx := data.reviewIndex()
	parent := idx.items[parentID]
	if parent.Status == "done" {
		return nil, nil
	}
	plans := slices.IndexFunc(data.Plans, func(p ticketPlan) bool { return p.ParentID == parentID })
	if plans < 0 {
		return nil, nil
	}
	tasks := data.Plans[plans].Tasks
	next := slices.Clone(a.tickets)
	var selected []int
	busy := map[string]bool{}
	for _, t := range a.tickets {
		if t.Origin != nil && t.Status == "running" && t.Provider == "demo" {
			busy[idx.items[t.Origin.ItemID].AssigneeID] = true
		}
	}
	for _, j := range d.Jobs {
		item := idx.items[j.ItemID]
		if item.ProjectID != parent.ProjectID || (item.Status != "backlog" && item.Status != "in_progress") || busy[item.AssigneeID] ||
			strings.ContainsAny(item.Title, "\u2028\u2029") || len(item.Description) > 32<<10 ||
			!slices.ContainsFunc(data.Agents, func(a localAgent) bool { return a.ID == item.AssigneeID && a.Provider == "demo" }) {
			return nil, nil
		}
		busy[item.AssigneeID] = true
		pos := slices.IndexFunc(tasks, func(t planLink) bool { return t.ItemID == item.ID })
		if pos < 0 || slices.ContainsFunc(tasks[pos].DependsOn, func(id string) bool { return idx.items[id].Status != "done" }) {
			return nil, nil
		}
		i := slices.IndexFunc(next, func(t ticket) bool { return t.Origin != nil && t.Origin.ItemID == item.ID })
		if i < 0 {
			if j.TicketID != "" || j.RunID != "" {
				return nil, nil
			}
			i = len(next)
			t := ticket{ID: ticketID(i), Title: item.Title, Description: item.Description, Provider: "demo", Status: "backlog"}
			link := idx.origin(item, t)
			t.Origin = &link
			next = append(next, t)
		} else {
			t := next[i]
			if t.ID != j.TicketID || t.LocalRunID != j.RunID || t.Provider != "demo" || t.Edit || t.Handoff != nil ||
				t.Title != item.Title || t.Description != item.Description || *t.Origin != idx.origin(item, t) ||
				!(t.Status == "backlog" && j.RunID == "" || t.Status == "failed" && j.RunID != "") {
				return nil, nil
			}
		}
		selected = append(selected, i)
	}
	return next, selected
}
