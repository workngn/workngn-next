package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

const maxSubtasks = 20

type ticketPlan struct {
	Existing    bool       `json:"existing,omitempty"`
	ParentID    string     `json:"parentID"`
	ChecklistID string     `json:"checklistID"`
	Tasks       []planLink `json:"tasks"`
}

type planLink struct {
	ItemID    string   `json:"itemID"`
	DependsOn []string `json:"dependsOn"`
}

type dependencyEdit struct {
	Revision string     `json:"revision"`
	Tasks    []planLink `json:"tasks"`
}

type planRequest struct {
	Assignments    *goalAssignments  `json:"assignments"`
	Existing       *existingPlan     `json:"existing"`
	Dependencies   *dependencyEdit   `json:"dependencies"`
	Approved       bool              `json:"approved"`
	ExpectedItem   workItem          `json:"expectedItem"`
	ExpectedAgents map[string]string `json:"expectedAgents"`
	ChecklistID    *string           `json:"checklistID"`
	Tasks          []struct {
		Title      string  `json:"title"`
		AssigneeID *string `json:"assigneeID"`
		DependsOn  []*int  `json:"dependsOn"`
	} `json:"tasks"`
}

// Include these only in a workspace response that already contains the full
// profiles. The editor can detect a changed profile without resending its text.
func (w workspaceData) agentRevisions() map[string]string {
	revisions := make(map[string]string, len(w.Agents))
	for _, agent := range w.Agents {
		raw, _ := json.Marshal(agent)
		revisions[agent.ID] = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	return revisions
}

// The editor only needs to echo a revision, not every ticket description.
// Include assignments and the linked agent profiles, but not provider state.
func (w workspaceData) planRevisions(agents map[string]string) map[string]string {
	if len(w.Plans) == 0 {
		return nil
	}
	items := make(map[string]workItem, len(w.Items))
	for _, item := range w.Items {
		items[item.ID] = item
	}
	versions := make(map[string]string, len(w.Plans))
	for _, p := range w.Plans {
		h := sha256.New()
		enc := json.NewEncoder(h)
		enc.Encode(p)
		include := func(id string) {
			item := items[id]
			enc.Encode(item)
			enc.Encode(agents[item.AssigneeID])
		}
		include(p.ParentID)
		for _, task := range p.Tasks {
			include(task.ItemID)
		}
		versions[p.ParentID] = fmt.Sprintf("%x", h.Sum(nil))
	}
	return versions
}

func (w *workspaceData) editDependencies(id string, in planRequest) (int, error) {
	edit := in.Dependencies
	if !in.Approved || edit.Revision == "" || in.ChecklistID != nil || in.ExpectedAgents != nil || in.Tasks != nil || in.ExpectedItem != (workItem{}) {
		return 400, errors.New("Review and approve just the dependency changes.")
	}
	i := slices.IndexFunc(w.Plans, func(p ticketPlan) bool { return p.ParentID == id })
	if i < 0 || w.planRevisions(w.agentRevisions())[id] != edit.Revision {
		return 409, errors.New("The plan, a ticket or an assigned agent changed. Close this editor and review the latest plan.")
	}
	plan := w.Plans[i]
	if len(edit.Tasks) != len(plan.Tasks) {
		return 400, errors.New("Keep all tasks in this plan.")
	}
	for j, link := range edit.Tasks {
		if link.ItemID != plan.Tasks[j].ItemID || link.DependsOn == nil {
			return 400, errors.New("Keep the original task order and choose dependencies for every task.")
		}
	}
	plan.Tasks = edit.Tasks
	if !plan.validDependencies() {
		return 400, errors.New("Choose each dependency once within this plan and remove cycles.")
	}
	w.Plans = slices.Clone(w.Plans)
	w.Plans[i] = plan
	return 200, nil
}

func (a *app) createPlan(w http.ResponseWriter, r *http.Request) {
	var in planRequest
	if !a.decode(w, r, &in) {
		return
	}
	if in.Assignments == nil && in.Existing == nil && in.Dependencies == nil && (!in.Approved || in.ChecklistID == nil || in.ExpectedAgents == nil || len(in.Tasks) < 1 || len(in.Tasks) > maxSubtasks) {
		problem(w, 400, "Review and approve a plan with 1 to 20 tasks.")
		return
	}
	ws := &a.workspace
	ws.mu.Lock()
	next := ws.data
	save := next.addPlan
	if in.Assignments != nil {
		save = next.assignGoal
	} else if in.Existing != nil {
		save = next.linkTickets
	} else if in.Dependencies != nil {
		save = next.editDependencies
	}
	if status, err := save(r.PathValue("id"), in); err != nil {
		ws.mu.Unlock()
		problem(w, status, err.Error())
		return
	}
	err := a.replaceSnapshot(ws.path, &ws.last, workspaceFile{1, a.repo, next}, func() { ws.data = next })
	ws.mu.Unlock()
	if err != nil {
		problem(w, 409, "Could not confirm the saved plan. Refresh before trying again.")
		return
	}
	a.writeWorkspace(w, r, next)
}

// Only the caller's unpublished copy is changed. No agent dispatch or
// provider approval is part of creating a plan.
func (w *workspaceData) addPlan(id string, in planRequest) (int, error) {
	item := in.ExpectedItem
	if item.ID != id || item.Status == "done" || !slices.Contains(w.Items, item) {
		return 409, errors.New("The parent ticket changed. Reopen it and review the plan.")
	}
	for _, p := range w.Plans {
		if p.ParentID == id || slices.ContainsFunc(p.Tasks, func(t planLink) bool { return t.ItemID == id }) {
			return 409, errors.New("This ticket already belongs to a plan.")
		}
	}
	plan := ticketPlan{ParentID: id, ChecklistID: *in.ChecklistID}
	if plan.ChecklistID != "" {
		c := w.latestChecklist(id)
		if c.ID != plan.ChecklistID || c.AcceptedAt == nil || c.Input.Item != item ||
			c.Input.Agent != nil && !slices.Contains(w.Agents, *c.Input.Agent) {
			return 409, errors.New("Choose an accepted checklist matching the current ticket and agent.")
		}
	}
	revisions := w.agentRevisions()
	assigned := map[string]bool{}
	titles := map[string]bool{}
	start := len(w.Items)
	w.Items = slices.Clip(w.Items)
	for i, row := range in.Tasks {
		name := strings.ToLower(row.Title)
		if !label(row.Title, 200) || titles[name] || strings.HasSuffix(row.Title, "?") || strings.HasSuffix(row.Title, "؟") || strings.HasSuffix(row.Title, "？") {
			return 400, errors.New("Use unique task titles of 1 to 200 characters. Keep questions separate.")
		}
		titles[name] = true
		if row.AssigneeID == nil || row.DependsOn == nil {
			return 400, errors.New("Review each task's assignment and dependencies.")
		}
		assignee := *row.AssigneeID
		if assignee != "" && assignee != "me" {
			if revisions[assignee] == "" || in.ExpectedAgents[assignee] != revisions[assignee] {
				return 409, errors.New("An assigned agent changed. Review the assignment again.")
			}
			assigned[assignee] = true
		}
		child := workItem{ID: ticketID(start + i), ProjectID: item.ProjectID, MessageID: item.MessageID,
			Title: row.Title, AssigneeID: assignee, Status: "backlog", Priority: item.Priority}
		link := planLink{ItemID: child.ID, DependsOn: []string{}}
		for _, index := range row.DependsOn {
			if index == nil || *index < 0 || *index >= len(in.Tasks) {
				return 400, errors.New("Choose dependencies from the tasks in this plan.")
			}
			link.DependsOn = append(link.DependsOn, ticketID(start+*index))
		}
		plan.Tasks = append(plan.Tasks, link)
		w.Items = append(w.Items, child)
		w.recordTicket(workItem{}, child, true)
	}
	if len(assigned) != len(in.ExpectedAgents) {
		return 409, errors.New("Review the assigned agents again.")
	}
	w.Plans = append(slices.Clip(w.Plans), plan)
	if err := w.validate(); err != nil {
		return 400, err
	}
	return 200, nil
}

// Validate links again on restore. A child has one parent in the same project,
// and only siblings can block it. Return only source-sharing relationships.
// Existing tickets keep independent source messages and original history.
func (w workspaceData) planParents() (map[string]string, error) {
	if len(w.Plans) == 0 {
		return nil, nil
	}
	invalid := errors.New("Check the parent, source and linked tasks in the plan.")
	index := map[string]int{}
	for i, t := range w.Items {
		index[t.ID] = i
	}
	accepted := map[string]string{}
	for _, c := range w.Checklists {
		if c.AcceptedAt != nil {
			accepted[c.ID] = c.Input.Item.ID
		}
	}
	parents := map[string]string{}
	used := map[string]bool{}
	for _, p := range w.Plans {
		i, ok := index[p.ParentID]
		if !ok || used[p.ParentID] || len(p.Tasks) < 1 || len(p.Tasks) > maxSubtasks ||
			p.ChecklistID != "" && (p.Existing || accepted[p.ChecklistID] != p.ParentID) {
			return nil, invalid
		}
		parent := w.Items[i]
		used[p.ParentID] = true
		prior := -1
		for _, t := range p.Tasks {
			pos, ok := index[t.ItemID]
			if !ok || used[t.ItemID] || w.Items[pos].ProjectID != parent.ProjectID {
				return nil, invalid
			}
			used[t.ItemID] = true
			if p.Existing {
				continue
			}
			history := w.TicketActivity[t.ItemID]
			if pos <= i || prior >= 0 && pos != prior+1 || len(history) == 0 || !history[0].Created ||
				w.Items[pos].MessageID != parent.MessageID {
				return nil, invalid
			}
			prior = pos
			parents[t.ItemID] = parent.ID
		}
		if !p.validDependencies() {
			return nil, errors.New("Choose each dependency once and remove cycles.")
		}
	}
	return parents, nil
}

func (p ticketPlan) validDependencies() bool {
	deps := map[string][]string{}
	for _, row := range p.Tasks {
		if row.DependsOn == nil || len(row.DependsOn) >= len(p.Tasks) {
			return false
		}
		deps[row.ItemID] = row.DependsOn
	}
	visiting, done := map[string]bool{}, map[string]bool{}
	var visit func(string) bool
	visit = func(id string) bool {
		if visiting[id] || deps[id] == nil {
			return false
		}
		if done[id] {
			return true
		}
		visiting[id] = true
		seen := map[string]bool{}
		for _, other := range deps[id] {
			if seen[other] || !visit(other) {
				return false
			}
			seen[other] = true
		}
		delete(visiting, id)
		done[id] = true
		return true
	}
	for id := range deps {
		if !visit(id) {
			return false
		}
	}
	return true
}
