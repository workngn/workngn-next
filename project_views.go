package main

import (
	"crypto/rand"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

type ticketFilters struct {
	Query      string `json:"query"`
	Status     string `json:"status"`
	Priority   string `json:"priority"`
	Assignee   string `json:"assignee"`
	Readiness  string `json:"readiness"`
	Goal       string `json:"goal,omitempty"`
	Dependency string `json:"dependency,omitempty"`
}

type ticketView struct {
	ID        string        `json:"id"`
	ProjectID string        `json:"projectID"`
	Name      string        `json:"name"`
	Layout    string        `json:"layout"`
	Filters   ticketFilters `json:"filters"`
}

var viewID = regexp.MustCompile(`^V-[A-Z2-7]{26}$`)

func (w workspaceData) validateViews(projects, assigned map[string]bool) error {
	if len(w.TicketViews) == 0 {
		return nil
	}
	// Both generated and linked plans use the parent ticket as the goal.
	// Its title and the dependency edges can change without changing the view.
	goals := make(map[string]string, len(w.Plans))
	for _, plan := range w.Plans {
		goals[plan.ParentID] = ""
	}
	for _, item := range w.Items {
		if _, ok := goals[item.ID]; ok {
			goals[item.ID] = item.ProjectID
		}
	}
	ids, names := map[string]bool{}, map[string]bool{}
	for _, v := range w.TicketViews {
		if !projects[v.ProjectID] || !viewID.MatchString(v.ID) || ids[v.ID] {
			return errors.New("Check the project and saved view.")
		}
		key := v.ProjectID + "\x00" + strings.ToLower(v.Name)
		if !label(v.Name, 60) || names[key] {
			return errors.New("Choose a unique view name of up to 60 characters in this project.")
		}
		ids[v.ID], names[key] = true, true
		f := v.Filters
		if f.Goal != "" && goals[f.Goal] != v.ProjectID {
			return errors.New("Choose a goal in this project.")
		}
		if !slices.Contains([]string{"board", "list"}, v.Layout) || !validField(f.Query, 500, false) ||
			f.Priority != "" && !validTicketValue("priority", f.Priority, assigned) ||
			f.Status != "" && !validTicketValue("status", f.Status, assigned) ||
			!assigned[f.Assignee] && f.Assignee != "unassigned" ||
			!slices.Contains([]string{"", "blocking", "dependent", "independent"}, f.Dependency) ||
			!slices.Contains([]string{"", "ready", "waiting"}, f.Readiness) {
			return errors.New("Check the layout and filters and use up to 500 characters of search text.")
		}
	}
	return nil
}

type viewAction struct {
	Action       string        `json:"action"`
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	ExpectedName string        `json:"expectedName"`
	Layout       string        `json:"layout"`
	Filters      ticketFilters `json:"filters"`
	Approved     bool          `json:"approved"`
}

// Only creation sets the layout and filters. Later edits must identify the
// view and the name the user saw, with explicit confirmation for deletion.
func (in viewAction) valid() bool {
	if in.Action == "create" {
		return in.ID == "" && in.ExpectedName == "" && !in.Approved
	}
	if !viewID.MatchString(in.ID) || in.ExpectedName == "" || in.Layout != "" || in.Filters != (ticketFilters{}) {
		return false
	}
	return in.Action == "rename" && !in.Approved || in.Action == "delete" && in.Approved && in.Name == ""
}

func (a *app) projectViews(w http.ResponseWriter, r *http.Request) {
	var in viewAction
	if !a.decode(w, r, &in) {
		return
	}
	if !in.valid() {
		problem(w, 400, "Review this saved view before changing it.")
		return
	}
	project := r.PathValue("id")
	ws := &a.workspace
	ws.mu.Lock()
	next := ws.data
	if in.Action == "create" {
		// Recreating a deleted name must never revive a stale window's target.
		in.ID = "V-" + rand.Text()
		view := ticketView{in.ID, project, strings.TrimSpace(in.Name), in.Layout, in.Filters}
		next.TicketViews = append(slices.Clip(next.TicketViews), view)
	} else {
		i := slices.IndexFunc(next.TicketViews, func(v ticketView) bool {
			return v.ProjectID == project && v.ID == in.ID && v.Name == in.ExpectedName
		})
		if i < 0 {
			ws.mu.Unlock()
			problem(w, 409, "This view changed in another window. Close this dialog and refresh.")
			return
		}
		next.TicketViews = slices.Clone(next.TicketViews)
		if in.Action == "delete" {
			next.TicketViews = slices.Delete(next.TicketViews, i, i+1)
		} else {
			next.TicketViews[i].Name = strings.TrimSpace(in.Name)
		}
	}
	if err := next.validate(); err != nil {
		ws.mu.Unlock()
		problem(w, 400, err.Error())
		return
	}
	err := a.replaceSnapshot(ws.path, &ws.last, workspaceFile{1, "", next}, func() { ws.data = next })
	ws.mu.Unlock()
	if err != nil {
		problem(w, 409, "Could not save this view. Check the workspace and refresh.")
		return
	}
	if in.Action == "create" {
		w.Header().Set("X-Created-ID", in.ID)
	}
	a.writeWorkspace(w, r, next)
}
