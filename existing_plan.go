package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

type existingPlan struct {
	Revision string `json:"revision"`
	Tickets  []struct {
		ID       string `json:"id"`
		Revision string `json:"revision"`
	} `json:"tickets"`
}

// A saved plan owns its members even after completion. Standalone tickets
// remain eligible when other, unrelated work changes in another window.
func (w workspaceData) standaloneRevisions(agents map[string]string) map[string]string {
	used := map[string]bool{}
	for _, p := range w.Plans {
		used[p.ParentID] = true
		for _, task := range p.Tasks {
			used[task.ItemID] = true
		}
	}
	versions := map[string]string{}
	for _, item := range w.Items {
		if used[item.ID] {
			continue
		}
		raw, _ := json.Marshal([]any{item, agents[item.AssigneeID]})
		versions[item.ID] = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	return versions
}

func (w *workspaceData) linkTickets(id string, in planRequest) (int, error) {
	selected := in.Existing
	if !in.Approved || selected.Revision == "" || in.Dependencies != nil || in.ChecklistID != nil || in.ExpectedAgents != nil || in.Tasks != nil || in.ExpectedItem != (workItem{}) || len(selected.Tickets) < 1 || len(selected.Tickets) > maxSubtasks {
		return 400, errors.New("Review and approve 1 to 20 existing tickets.")
	}
	revisions := w.standaloneRevisions(w.agentRevisions())
	items := make(map[string]workItem, len(w.Items))
	for _, item := range w.Items {
		items[item.ID] = item
	}
	stale := errors.New("A ticket or agent changed, or another plan now includes a selected ticket. Close this editor and review the latest tickets.")
	parent := items[id]
	if revisions[id] != selected.Revision || parent.Status == "done" {
		return 409, stale
	}
	plan := ticketPlan{ParentID: id, Existing: true}
	seen := map[string]bool{id: true}
	for _, ref := range selected.Tickets {
		if ref.Revision == "" || revisions[ref.ID] != ref.Revision {
			return 409, stale
		}
		if seen[ref.ID] || items[ref.ID].ProjectID != parent.ProjectID {
			return 400, errors.New("Choose each ticket once from this project, excluding the goal itself.")
		}
		seen[ref.ID] = true
		plan.Tasks = append(plan.Tasks, planLink{ItemID: ref.ID, DependsOn: []string{}})
	}
	w.Plans = append(slices.Clip(w.Plans), plan)
	if err := w.validate(); err != nil {
		return 400, err
	}
	return 200, nil
}
