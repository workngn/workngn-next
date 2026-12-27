package main

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"
)

// Keep the public fields as they appeared when posted, even after reassignment
// or a profile rename. Never infer a ticket link from ordinary message text.
type progressReply struct {
	ItemID     string `json:"itemID"`
	ReplyID    string `json:"replyID"`
	Status     string `json:"status"`
	AssigneeID string `json:"assigneeID"`
	AgentName  string `json:"agentName,omitempty"`
}

func (p progressReply) body() string {
	status := map[string]string{"backlog": "Backlog", "in_progress": "In progress", "review": "Review", "done": "Done"}
	owner := "Unassigned"
	if p.AssigneeID == "me" {
		owner = "Assigned to You"
	} else if p.AssigneeID != "" {
		owner = "Assigned to " + p.AgentName + " (" + p.AssigneeID + ")"
	}
	return p.ItemID + " · " + status[p.Status] + "\n" + owner
}

func (w workspaceData) validateProgress(messages map[string]message, assigned map[string]bool) error {
	if len(w.Progress) == 0 {
		return nil
	}
	invalid := errors.New("Cannot verify ticket progress replies.")
	sources := map[string]message{}
	for _, item := range w.Items {
		sources[item.ID] = messages[item.MessageID]
	}
	previous := 0
	last := map[string]string{}
	for _, p := range w.Progress {
		source, reply := sources[p.ItemID], messages[p.ReplyID]
		if source.ID == "" || reply.ID == "" || reply.ParentID != threadRoot(source) || reply.ChannelID != source.ChannelID ||
			!assigned[p.AssigneeID] || !validTicketValue("status", p.Status, assigned) || reply.Body != p.body() || last[p.ItemID] == reply.Body {
			return invalid
		}
		if p.AssigneeID == "" || p.AssigneeID == "me" {
			if p.AgentName != "" {
				return invalid
			}
		} else if !label(p.AgentName, 80) {
			return invalid
		}
		// Message IDs are sequential and already validated by workspaceData.
		n, _ := strconv.Atoi(reply.ID[2:])
		origin, _ := strconv.Atoi(source.ID[2:])
		if n <= previous || n <= origin {
			return invalid
		}
		previous = n
		last[p.ItemID] = reply.Body
	}
	return nil
}

func (a *app) shareProgress(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Approved        bool   `json:"approved"`
		SourceID        string `json:"sourceID"`
		ExpectedBody    string `json:"expectedBody"`
		ActivityCount   int    `json:"activityCount"`
		PreviousReplyID string `json:"previousReplyID"`
	}
	if !a.decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	ws := &a.workspace
	ws.mu.Lock()
	next := ws.data
	var item workItem
	for _, t := range next.Items {
		if t.ID == id {
			item = t
			break
		}
	}
	var source message
	for _, m := range next.Messages {
		if m.ID == item.MessageID {
			source = m
			break
		}
	}
	p := progressReply{ItemID: id, Status: item.Status, AssigneeID: item.AssigneeID}
	for _, agent := range next.Agents {
		if agent.ID == item.AssigneeID {
			p.AgentName = agent.Name
			break
		}
	}
	var last progressReply
	for _, posted := range next.Progress {
		if posted.ItemID == id {
			last = posted
		}
	}
	body := p.body()
	if !in.Approved || source.ID == "" || in.SourceID != source.ID || in.ExpectedBody != body ||
		in.ActivityCount != len(next.TicketActivity[id]) || in.PreviousReplyID != last.ReplyID || last.body() == body {
		ws.mu.Unlock()
		problem(w, 409, "This update changed or was already posted. Close the preview and refresh the ticket.")
		return
	}
	p.ReplyID = fmt.Sprintf("M-%d", len(next.Messages)+1)
	next.Progress = append(slices.Clip(next.Progress), p)
	next.Messages = append(slices.Clip(next.Messages), message{p.ReplyID, source.ChannelID, threadRoot(source), "me", body, time.Now().UTC()})
	err := a.savePersonal(next)
	ws.mu.Unlock()
	if err != nil {
		problem(w, 409, "Could not confirm the update. Refresh and check the thread before retrying.")
		return
	}
	w.Header().Set("X-Created-ID", p.ReplyID)
	a.writeWorkspace(w, r, next)
}
