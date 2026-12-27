package main

import "errors"

type goalAssignments struct {
	Revisions map[string]string `json:"revisions"`
	Tasks     []struct {
		ItemID     string `json:"itemID"`
		AssigneeID string `json:"assigneeID"`
	} `json:"tasks"`
}

// Validate the workload shown across the project's goals under the plan lock.
// Only publish the normal ticket changes and activity as a single snapshot.
func (w *workspaceData) assignGoal(id string, in planRequest) (int, error) {
	edit := in.Assignments
	if !in.Approved || in.Existing != nil || in.Dependencies != nil || in.ChecklistID != nil || in.Tasks != nil || in.ExpectedItem != (workItem{}) || len(edit.Tasks) < 1 || len(edit.Tasks) > maxSubtasks {
		return 400, errors.New("Review just the selected assignments.")
	}
	stale := errors.New("The goal, workload or agent changed. Close and refresh Goals before assigning again.")
	items := make(map[string]workItem, len(w.Items))
	for _, item := range w.Items {
		items[item.ID] = item
	}
	parent, ok := items[id]
	if !ok || parent.Status == "done" {
		return 409, stale
	}
	agents := w.agentRevisions()
	revisions := w.planRevisions(agents)
	ready := map[string]bool{}
	for _, plan := range w.Plans {
		if items[plan.ParentID].ProjectID != parent.ProjectID {
			continue
		}
		if edit.Revisions[plan.ParentID] != revisions[plan.ParentID] {
			return 409, stale
		}
		if plan.ParentID != id {
			continue
		}
		for _, task := range plan.Tasks {
			item := items[task.ItemID]
			ready[item.ID] = item.Status == "backlog" && item.AssigneeID == ""
			for _, dep := range task.DependsOn {
				if items[dep].Status != "done" {
					ready[item.ID] = false
				}
			}
		}
	}
	for _, result := range w.TaskResults {
		if result.Status == "running" {
			delete(ready, result.ItemID)
		}
	}
	for _, change := range edit.Tasks {
		if !ready[change.ItemID] || agents[change.AssigneeID] == "" || agents[change.AssigneeID] != in.ExpectedAgents[change.AssigneeID] {
			return 409, stale
		}
		delete(ready, change.ItemID)
	}
	for _, change := range edit.Tasks {
		w.apply("items", change.ItemID, map[string]string{"assigneeID": change.AssigneeID})
	}
	if err := w.validate(); err != nil {
		return 400, err
	}
	return 200, nil
}
