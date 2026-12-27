package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

type checklistInput struct {
	Item       workItem    `json:"item"`
	Agent      *localAgent `json:"agent,omitempty"`
	MessageIDs []string    `json:"messageIDs"`
	Note       string      `json:"note"`
	PreviousID string      `json:"previousID"`
}

type checklist struct {
	ID         string         `json:"id"`
	Input      checklistInput `json:"input"`
	Text       string         `json:"text"`
	CreatedAt  time.Time      `json:"createdAt"`
	AcceptedAt *time.Time     `json:"acceptedAt,omitempty"`
	ReplyID    string         `json:"replyID,omitempty"`
}

type checklistApproval struct {
	id      string
	expires time.Time
	input   checklistInput
}

type checklistAction struct {
	Action     string   `json:"action"`
	MessageIDs []string `json:"messageIDs"`
	Note       string   `json:"note"`
	PreviousID string   `json:"previousID"`
	Approval   string   `json:"approval"`
	Approved   bool     `json:"approved"`
	ResultID   string   `json:"resultID"`
}

func threadRoot(m message) string {
	if m.ParentID != "" {
		return m.ParentID
	}
	return m.ID
}

func (w workspaceData) latestChecklist(itemID string) checklist {
	for i := len(w.Checklists) - 1; i >= 0; i-- {
		if w.Checklists[i].Input.Item.ID == itemID {
			return w.Checklists[i]
		}
	}
	return checklist{}
}

func (w workspaceData) checklistInput(itemID string, in checklistAction) (checklistInput, error) {
	plan := checklistInput{MessageIDs: in.MessageIDs, Note: in.Note, PreviousID: in.PreviousID}
	for _, item := range w.Items {
		if item.ID == itemID {
			plan.Item = item
			break
		}
	}
	if plan.Item.MessageID == "" {
		return plan, errors.New("Choose a ticket linked to a conversation.")
	}
	if w.latestChecklist(itemID).ID != in.PreviousID {
		return plan, errors.New("Refresh and review the latest version first.")
	}
	for _, agent := range w.Agents {
		if agent.ID == plan.Item.AssigneeID {
			plan.Agent = &agent
			break
		}
	}
	return plan, nil
}

// Local checklists are a fixed, reproducible formatting operation. No model,
// shell, file system, network or agent instructions participate in the tool.
func (plan checklistInput) format(messages map[string]message) (string, []message, error) {
	source := messages[plan.Item.MessageID]
	if source.ID == "" || len(plan.MessageIDs) == 0 || len(plan.MessageIDs) > 40 || !validField(plan.Note, 1000, true) {
		return "", nil, errors.New("Select 1 to 40 messages and keep your note under 1,001 characters.")
	}
	seen := map[string]bool{}
	var selected []message
	var actions, questions []string
	for _, id := range plan.MessageIDs {
		m := messages[id]
		if m.ID == "" || threadRoot(m) != threadRoot(source) || seen[id] {
			return "", nil, errors.New("Select each message once from this thread.")
		}
		seen[id] = true
		selected = append(selected, m)
		for _, line := range strings.Split(m.Body, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if strings.HasSuffix(line, "?") || strings.HasSuffix(line, "؟") || strings.HasSuffix(line, "？") {
				questions = append(questions, "• "+line)
			} else {
				actions = append(actions, "☐ "+line)
			}
		}
	}
	parts := []string{"Local checklist · " + plan.Item.ID + "\n" + plan.Item.Title}
	if plan.Note != "" {
		parts = append(parts, plan.Note)
	}
	if len(actions) > 0 {
		parts = append(parts, "To do\n"+strings.Join(actions, "\n"))
	}
	if len(questions) > 0 {
		parts = append(parts, "Open questions\n"+strings.Join(questions, "\n"))
	}
	text := strings.Join(parts, "\n\n")
	if !validField(text, 16000, true) {
		return "", nil, errors.New("The checklist would exceed 16,000 characters. Select fewer or shorter messages.")
	}
	return text, selected, nil
}

func (w workspaceData) validateChecklists(messages map[string]message) error {
	latest := map[string]string{}
	ids, replies := map[string]bool{}, map[string]bool{}
	tickets := map[string]string{}
	for _, item := range w.Items {
		tickets[item.ID] = item.MessageID
	}
	for _, c := range w.Checklists {
		p := c.Input
		text, _, err := p.format(messages)
		if c.ID == "" || ids[c.ID] || c.CreatedAt.IsZero() || tickets[p.Item.ID] != p.Item.MessageID || latest[p.Item.ID] != p.PreviousID || err != nil || text != c.Text {
			return errors.New("Cannot verify the local checklist history.")
		}
		ids[c.ID] = true
		latest[p.Item.ID] = c.ID
		if c.ReplyID != "" {
			reply := messages[c.ReplyID]
			if replies[c.ReplyID] || c.AcceptedAt == nil || reply.ParentID != threadRoot(messages[p.Item.MessageID]) || reply.Body != text {
				return errors.New("Cannot verify the shared checklist.")
			}
			replies[c.ReplyID] = true
		}
	}
	return nil
}

func (a *app) checklist(w http.ResponseWriter, r *http.Request) {
	var in checklistAction
	if !a.decode(w, r, &in) {
		return
	}
	itemID := r.PathValue("id")
	ws := &a.workspace
	ws.mu.Lock()
	defer ws.mu.Unlock()
	next := ws.data
	messages := make(map[string]message, len(next.Messages))
	for _, m := range next.Messages {
		messages[m.ID] = m
	}
	latest := next.latestChecklist(itemID)
	now := time.Now().UTC()
	switch in.Action {
	case "preview":
		ws.pending = nil
		input, err := next.checklistInput(itemID, in)
		if err != nil {
			problem(w, 409, err.Error())
			return
		}
		_, selected, err := input.format(messages)
		if err != nil {
			problem(w, 400, err.Error())
			return
		}
		pending := &checklistApproval{rand.Text(), now.Add(5 * time.Minute), input}
		ws.pending = pending
		writeJSON(w, 200, map[string]any{"workspaceID": a.workspaceID, "input": input, "messages": selected, "approval": pending.id, "expiresAt": pending.expires})
		return
	case "approve", "cancel":
		p := ws.pending
		if p == nil || p.id != in.Approval || p.input.Item.ID != itemID {
			problem(w, 409, "Preview this ticket again.")
			return
		}
		ws.pending = nil
		if in.Action == "cancel" {
			a.writeWorkspace(w, r, next)
			return
		}
		fresh, err := next.checklistInput(itemID, checklistAction{PreviousID: p.input.PreviousID})
		sameAgent := fresh.Agent == nil && p.input.Agent == nil || fresh.Agent != nil && p.input.Agent != nil && *fresh.Agent == *p.input.Agent
		if !in.Approved || !now.Before(p.expires) || err != nil || fresh.Item != p.input.Item || !sameAgent {
			problem(w, 409, "The ticket, assignment or approval changed. Preview the checklist again.")
			return
		}
		text, _, err := p.input.format(messages)
		if err != nil {
			problem(w, 409, "The selected messages changed.")
			return
		}
		c := checklist{ID: rand.Text(), Input: p.input, Text: text, CreatedAt: now}
		next.Checklists = append(slices.Clip(next.Checklists), c)
	case "accept", "share":
		if !in.Approved || latest.ID == "" || latest.ID != in.ResultID || latest.ReplyID != "" || (latest.AcceptedAt != nil) != (in.Action == "share") {
			problem(w, 409, "Refresh and review the current checklist before continuing.")
			return
		}
		next.Checklists = slices.Clone(next.Checklists)
		i := slices.IndexFunc(next.Checklists, func(c checklist) bool { return c.ID == latest.ID })
		if in.Action == "accept" {
			next.Checklists[i].AcceptedAt = &now
		} else {
			source := messages[latest.Input.Item.MessageID]
			reply := message{fmt.Sprintf("M-%d", len(next.Messages)+1), source.ChannelID, threadRoot(source), "me", latest.Text, now}
			next.Messages = append(slices.Clip(next.Messages), reply)
			next.Checklists[i].ReplyID = reply.ID
		}
	default:
		problem(w, 400, "Unknown checklist action.")
		return
	}
	if err := next.validate(); err != nil {
		problem(w, 409, err.Error())
		return
	}
	if err := a.replaceSnapshot(ws.path, &ws.last, workspaceFile{1, a.repo, next}, func() { ws.data = next }); err != nil {
		problem(w, 409, "Could not confirm the saved result. Refresh before retrying.")
		return
	}
	a.writeWorkspace(w, r, next)
}
