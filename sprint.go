package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

type sprint struct {
	ID           string            `json:"id"`
	ProjectID    string            `json:"projectID"`
	State        string            `json:"state"`
	Name         string            `json:"name"`
	Goal         string            `json:"goal"`
	Target       string            `json:"target,omitempty"`
	Tickets      []string          `json:"tickets"`
	Unfinished   []string          `json:"unfinished,omitempty"`
	CarryTo      string            `json:"carryTo,omitempty"`
	Estimates    map[string]string `json:"estimates,omitempty"`
	InitialScope []string          `json:"initialScope,omitempty"`
	Changes      []scopeChange     `json:"scopeChanges,omitempty"`
}

func (w workspaceData) validateSprints(projects map[string]bool) error {
	if len(w.Sprints) == 0 {
		return nil
	}
	tickets := map[string]string{}
	for _, t := range w.Items {
		tickets[t.ID] = t.ProjectID
	}
	open := map[string]bool{}
	for i, s := range w.Sprints {
		if s.ID != fmt.Sprintf("S-%d", i+1) || !projects[s.ProjectID] || open[s.ProjectID] || s.Tickets == nil {
			return errors.New("Check this project's sprint history.")
		}
		if !label(s.Name, 80) || !label(s.Goal, 400) {
			return errors.New("Enter a sprint name up to 80 characters and a goal up to 400 characters.")
		}
		if s.Target != "" {
			if date, err := time.Parse(time.DateOnly, s.Target); err != nil || date.Year() == 0 {
				return errors.New("Choose a valid target date.")
			}
		}
		members := map[string]bool{}
		for _, id := range s.Tickets {
			if tickets[id] != s.ProjectID || members[id] {
				return errors.New("Choose each ticket once from this project.")
			}
			members[id] = true
		}
		if s.State != "planned" && len(s.Tickets) == 0 {
			return errors.New("Select at least one ticket before starting a sprint.")
		}
		if s.Estimates != nil {
			if s.State != "completed" || len(s.Estimates) != len(members) {
				return errors.New("Check the saved sprint estimates.")
			}
			for id, points := range s.Estimates {
				if !members[id] || !validStoryPoints(points) {
					return errors.New("Check the saved sprint estimates.")
				}
			}
		}
		if !s.validScope(tickets, members) {
			return errors.New("Check the saved sprint scope changes.")
		}
		switch s.State {
		case "planned", "active":
			open[s.ProjectID] = true
			if len(s.Unfinished) > 0 || s.CarryTo != "" {
				return errors.New("An open sprint cannot have a completion record.")
			}
		case "completed":
			for _, id := range s.Unfinished {
				if !members[id] {
					return errors.New("Invalid unfinished ticket in sprint history.")
				}
				delete(members, id)
			}
			if s.CarryTo != "" && (len(s.Unfinished) == 0 || i+1 >= len(w.Sprints) || w.Sprints[i+1].ID != s.CarryTo || w.Sprints[i+1].ProjectID != s.ProjectID) {
				return errors.New("Invalid sprint carryover.")
			}
		default:
			return errors.New("Invalid sprint state.")
		}
	}
	return nil
}

// Bind each review to the project fields displayed in the editor. Chat and
// activity in unrelated projects should not interrupt a planning session.
func (w workspaceData) sprintRevisions() map[string]string {
	type snapshot struct {
		Sprints []sprint
		Tickets [][4]string
	}
	byProject := map[string]*snapshot{}
	for _, p := range w.Projects {
		byProject[p.ID] = &snapshot{}
	}
	for _, s := range w.Sprints {
		p := byProject[s.ProjectID]
		p.Sprints = append(p.Sprints, s)
	}
	for _, t := range w.Items {
		p := byProject[t.ProjectID]
		p.Tickets = append(p.Tickets, [4]string{t.ID, t.Title, t.Status, t.StoryPoints})
	}
	revisions := map[string]string{}
	for id, p := range byProject {
		raw, _ := json.Marshal(p)
		revisions[id] = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	return revisions
}

type sprintAction struct {
	Action   string   `json:"action"`
	Revision string   `json:"revision"`
	Name     string   `json:"name"`
	Goal     string   `json:"goal"`
	Target   string   `json:"target"`
	Tickets  []string `json:"tickets"`
	Approved bool     `json:"approved"`
	Handling string   `json:"handling"`
}

func (w *workspaceData) changeSprint(project string, in sprintAction) error {
	w.Sprints = slices.Clone(w.Sprints)
	i := slices.IndexFunc(w.Sprints, func(s sprint) bool { return s.ProjectID == project && s.State != "completed" })
	name, goal := strings.TrimSpace(in.Name), strings.TrimSpace(in.Goal)
	newPlan := func(ids []string) sprint {
		return sprint{ID: fmt.Sprintf("S-%d", len(w.Sprints)+1), ProjectID: project, State: "planned", Name: name, Goal: goal, Target: in.Target, Tickets: ids}
	}
	invalid := errors.New("Review the current sprint and choose a valid action.")
	metadata := in.Name != "" || in.Goal != "" || in.Target != ""
	if in.Action != "complete" && in.Handling != "" {
		return invalid
	}
	if in.Approved && in.Action != "scope" && in.Action != "complete" {
		return invalid
	}
	switch in.Action {
	case "create":
		if i >= 0 || in.Tickets == nil {
			return invalid
		}
		w.Sprints = append(w.Sprints, newPlan(in.Tickets))
	case "edit":
		if i < 0 || in.Tickets == nil {
			return invalid
		}
		s := &w.Sprints[i]
		if s.State == "active" && !slices.Equal(s.Tickets, in.Tickets) {
			return errors.New("Review active sprint membership in the backlog.")
		}
		s.Name, s.Goal, s.Target, s.Tickets = name, goal, in.Target, in.Tickets
	case "scope":
		if i < 0 || w.Sprints[i].State != "active" || metadata || !in.Approved || len(in.Tickets) == 0 {
			return invalid
		}
		if err := w.Sprints[i].reviseScope(w.Items, in.Tickets); err != nil {
			return err
		}
	case "start":
		if i < 0 || w.Sprints[i].State != "planned" || in.Tickets != nil || metadata {
			return invalid
		}
		w.Sprints[i].State = "active"
	case "complete":
		if i < 0 || w.Sprints[i].State != "active" || !in.Approved || in.Tickets != nil {
			return invalid
		}
		s := &w.Sprints[i]
		s.State = "completed"
		items := map[string]workItem{}
		for _, t := range w.Items {
			items[t.ID] = t
		}
		s.Estimates = make(map[string]string, len(s.Tickets))
		for _, id := range s.Tickets {
			s.Estimates[id] = items[id].StoryPoints
			if items[id].Status != "done" {
				s.Unfinished = append(s.Unfinished, id)
			}
		}
		switch {
		case len(s.Unfinished) == 0 && in.Handling == "" && !metadata:
		case len(s.Unfinished) > 0 && in.Handling == "release" && !metadata:
		case len(s.Unfinished) > 0 && in.Handling == "carry":
			next := newPlan(slices.Clone(s.Unfinished))
			s.CarryTo = next.ID
			w.Sprints = append(w.Sprints, next)
		default:
			return errors.New("Choose what to do with unfinished tickets before completing the sprint.")
		}
	default:
		return invalid
	}
	return w.validate()
}

func (a *app) projectSprints(w http.ResponseWriter, r *http.Request) {
	var in sprintAction
	if !a.decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	ws := &a.workspace
	ws.mu.Lock()
	next := ws.data
	if in.Revision == "" || next.sprintRevisions()[id] != in.Revision {
		ws.mu.Unlock()
		problem(w, 409, "The sprint or its tickets changed in another window. Copy any edits, then close and refresh before reviewing again.")
		return
	}
	if err := next.changeSprint(id, in); err != nil {
		ws.mu.Unlock()
		problem(w, 400, err.Error())
		return
	}
	err := a.replaceSnapshot(ws.path, &ws.last, workspaceFile{1, "", next}, func() { ws.data = next })
	ws.mu.Unlock()
	if err != nil {
		problem(w, 409, "Could not confirm the sprint change. Refresh before trying again.")
		return
	}
	a.writeWorkspace(w, r, next)
}
