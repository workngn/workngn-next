package main

import (
	"net/http"
	"slices"
)

// A personal ticket is copied as plain text. Keep no cross-workspace IDs or links.
// The checkout owner bridge supplies the confirmed project and text only.
func (a *app) importTicket(w http.ResponseWriter, r *http.Request) {
	if !a.handoffOwner(r) {
		problem(w, 403, "Use the Mac checkout window.")
		return
	}
	var in struct {
		ProjectID   string  `json:"projectID"`
		ProjectName string  `json:"projectName"`
		Approved    bool    `json:"approved"`
		Title       string  `json:"title"`
		Description *string `json:"description"`
	}
	if !a.decode(w, r, &in) {
		return
	}
	if !in.Approved || in.Description == nil || !label(in.Title, 200) || !validField(*in.Description, 16000, true) {
		problem(w, 400, "Review the saved title and description before copying.")
		return
	}
	ws := &a.workspace
	ws.mu.Lock()
	defer ws.mu.Unlock()
	next := ws.data
	if !slices.Contains(next.Projects, localProject{ID: in.ProjectID, Name: in.ProjectName}) {
		problem(w, 409, "Choose a current project.")
		return
	}
	for _, item := range next.Items {
		if item.ProjectID == in.ProjectID && item.Title == in.Title && item.Description == *in.Description {
			writeJSON(w, 409, map[string]string{"existingID": item.ID})
			return
		}
	}
	id, _ := next.apply("items", "", map[string]string{"projectID": in.ProjectID, "title": in.Title, "description": *in.Description})
	if next.validate() != nil || a.replaceSnapshot(ws.path, &ws.last, workspaceFile{1, a.repo, next}, func() { ws.data = next }) != nil {
		problem(w, 409, "Check the project before retrying.")
		return
	}
	writeJSON(w, 200, map[string]string{"createdID": id})
}
