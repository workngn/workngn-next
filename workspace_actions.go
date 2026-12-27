package main

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
)

func (a *app) workspaceChange(w http.ResponseWriter, r *http.Request) {
	var fields map[string]*string
	if !a.decode(w, r, &fields) {
		return
	}
	kind, id := r.PathValue("kind"), r.PathValue("id")
	allowed := map[string][]string{
		"projects": {"name"},
		"channels": {"projectID", "name"},
		"messages": {"channelID", "parentID", "body"},
		"items":    {"title", "description", "priority", "status", "assigneeID"},
		"agents":   {"name", "role", "provider", "instructions"},
	}[kind]
	if allowed == nil || id != "" && kind != "agents" && kind != "items" {
		problem(w, 404, "Unknown workspace action.")
		return
	}
	if kind == "items" && a.repo == "" {
		allowed = append(allowed, "storyPoints")
		if id != "" {
			allowed = append(allowed, "expectedStoryPoints")
			if fields["storyPoints"] != nil && fields["expectedStoryPoints"] == nil {
				problem(w, 400, "Check the previous estimate before saving.")
				return
			}
		}
	}
	if kind == "items" && id == "" {
		allowed = append(allowed, "messageID", "projectID")
	} else if kind == "items" {
		allowed = append(allowed, "expectedAssigneeID", "expectedStatus", "expectedTitle", "expectedDescription", "expectedPriority")
	} else if kind == "agents" && id != "" {
		allowed = append(allowed, "expectedName", "expectedRole", "expectedProvider", "expectedInstructions")
	}
	in := make(map[string]string)
	for key, value := range fields {
		if value == nil || !slices.Contains(allowed, key) {
			problem(w, 400, "Use the expected fields for this action.")
			return
		}
		in[key] = *value
	}
	if len(in) == 0 {
		problem(w, 400, "Provide at least one field.")
		return
	}

	ws := &a.workspace
	ws.mu.Lock()
	next := ws.data
	if !next.matchesEditor(kind, id, in) {
		ws.mu.Unlock()
		problem(w, 409, "This record changed in another window. Copy your edits, then close and reopen the editor.")
		return
	}
	created, found := next.apply(kind, id, in)
	if !found {
		ws.mu.Unlock()
		problem(w, 404, "That workspace record no longer exists.")
		return
	}
	if err := next.validate(); err != nil {
		ws.mu.Unlock()
		problem(w, 400, err.Error())
		return
	}
	err := a.replaceSnapshot(ws.path, &ws.last, workspaceFile{1, a.repo, next}, func() { ws.data = next })
	ws.mu.Unlock()
	if err != nil {
		problem(w, 409, "Could not save this workspace. Check its data folder and restart Workngn before retrying.")
		return
	}
	if created != "" {
		w.Header().Set("X-Created-ID", created)
	}
	a.writeWorkspace(w, r, next)
}

// Check the fields the editor saw while holding the same lock as the write.
// A quick assignment only depends on assignee and status.
func (w workspaceData) matchesEditor(kind, id string, in map[string]string) bool {
	if id == "" {
		return true
	}
	matches := func(key, actual string) bool {
		expected, ok := in[key]
		return !ok || expected == actual
	}
	switch kind {
	case "items":
		for _, t := range w.Items {
			if t.ID == id {
				return matches("expectedAssigneeID", t.AssigneeID) && matches("expectedStatus", t.Status) &&
					matches("expectedTitle", t.Title) && matches("expectedDescription", t.Description) && matches("expectedPriority", t.Priority) && matches("expectedStoryPoints", t.StoryPoints)
			}
		}
	case "agents":
		for _, a := range w.Agents {
			if a.ID == id {
				return matches("expectedName", a.Name) && matches("expectedRole", a.Role) &&
					matches("expectedProvider", a.Provider) && matches("expectedInstructions", a.Instructions)
			}
		}
	}
	return true
}

// Snapshots are immutable once published. Copy just the changed collection
// so readers can finish serializing a prior state during a new write.
func (w *workspaceData) apply(kind, id string, in map[string]string) (string, bool) {
	update := func(key string, field *string) {
		if value, ok := in[key]; ok {
			*field = value
		}
	}
	switch kind {
	case "projects":
		p := localProject{fmt.Sprintf("P-%d", len(w.Projects)+1), strings.TrimSpace(in["name"])}
		w.Projects = append(slices.Clip(w.Projects), p)
		w.addChannel(p.ID, "general")
		return p.ID, true
	case "channels":
		return w.addChannel(in["projectID"], strings.TrimSpace(in["name"])), true
	case "messages":
		m := message{fmt.Sprintf("M-%d", len(w.Messages)+1), in["channelID"], in["parentID"], "me", in["body"], time.Now().UTC()}
		w.Messages = append(slices.Clip(w.Messages), m)
		return m.ID, true
	case "items":
		var created string
		if id == "" {
			created = ticketID(len(w.Items))
			item := workItem{ID: created, ProjectID: in["projectID"], MessageID: in["messageID"], Priority: "normal", Status: "backlog"}
			if item.MessageID != "" && strings.TrimSpace(in["title"]) == "" {
				for _, m := range w.Messages {
					if m.ID == item.MessageID {
						words := []rune(strings.Join(strings.Fields(m.Body), " "))
						in["title"] = string(words[:min(len(words), 200)])
						break
					}
				}
			}
			w.Items = append(slices.Clip(w.Items), item)
			id = created
		} else {
			w.Items = slices.Clone(w.Items)
		}
		for i := range w.Items {
			t := &w.Items[i]
			if t.ID != id {
				continue
			}
			before := *t
			update("title", &t.Title)
			update("description", &t.Description)
			update("status", &t.Status)
			update("priority", &t.Priority)
			update("storyPoints", &t.StoryPoints)
			update("assigneeID", &t.AssigneeID)
			t.Title = strings.TrimSpace(t.Title)
			w.recordTicket(before, *t, created != "")
			return created, true
		}
	case "agents":
		var created string
		if id == "" {
			created = fmt.Sprintf("A-%d", len(w.Agents)+1)
			w.Agents = append(slices.Clip(w.Agents), localAgent{ID: created})
			id = created
		} else {
			w.Agents = slices.Clone(w.Agents)
		}
		for i := range w.Agents {
			a := &w.Agents[i]
			if a.ID != id {
				continue
			}
			update("name", &a.Name)
			update("role", &a.Role)
			update("provider", &a.Provider)
			update("instructions", &a.Instructions)
			a.Name = strings.TrimSpace(a.Name)
			a.Role = strings.TrimSpace(a.Role)
			return created, true
		}
	}
	return "", false
}

func (w *workspaceData) addChannel(projectID, name string) string {
	c := channel{fmt.Sprintf("C-%d", len(w.Channels)+1), projectID, name}
	w.Channels = append(slices.Clip(w.Channels), c)
	if w.ReadThrough != nil {
		w.ReadThrough = maps.Clone(w.ReadThrough)
		w.ReadThrough[c.ID] = ""
	}
	return c.ID
}
