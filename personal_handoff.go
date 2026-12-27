package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
)

type handoffAction struct {
	Action     string   `json:"action"`
	MessageIDs []string `json:"messageIDs"`
	Feedback   string   `json:"feedback"`
	PreviousID string   `json:"previousID"`
	Digest     string   `json:"digest"`
	Text       string   `json:"text"`
	ResultID   string   `json:"resultID"`
	TextDigest string   `json:"textDigest"`
}

// Preserve the reviewed context when the ticket or profile changes. The
// external tool and origin of pasted text cannot be independently verified.
type personalAnswer struct {
	ID         string     `json:"id"`
	ItemID     string     `json:"itemID"`
	Item       workItem   `json:"item"`
	Agent      localAgent `json:"agent"`
	MessageIDs []string   `json:"messageIDs"`
	Feedback   string     `json:"feedback"`
	PreviousID string     `json:"previousID"`
	Prompt     string     `json:"prompt"`
	Text       string     `json:"text"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"createdAt"`
	AcceptedAt *time.Time `json:"acceptedAt,omitempty"`
	ReplyID    string     `json:"replyID,omitempty"`
}

func (p personalAnswer) reply() string {
	return "External answer · " + p.ItemID + " · User supplied, unverified\n\n" + p.Text
}

func handoffText(s string, limit int) bool {
	return validField(s, limit, true) && !strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Bidi_Control, r) })
}

type externalMessage struct {
	ID   string `json:"id"`
	Body string `json:"body"`
}

// Explicit allowlist. Never serialize a workspace, private task result, or
// provider session into the text the user can copy out of the app.
func (p personalAnswer) render(messages map[string]message, previous personalAnswer) (string, error) {
	if previous.ID != p.PreviousID || (previous.ID != "" && (previous.Status != "review" || strings.TrimSpace(p.Feedback) == "")) || (previous.ID == "" && p.Feedback != "") || !handoffText(p.Feedback, 4000) {
		return "", errors.New("Use the latest unaccepted answer and give revision feedback of up to 4,000 characters.")
	}
	selected, ok := selectTaskMessages(messages, p.Item.MessageID, p.MessageIDs)
	if !ok {
		return "", errors.New("Choose up to five different messages in this ticket’s thread.")
	}
	lines := make([]externalMessage, len(selected))
	for i, m := range selected {
		lines[i] = externalMessage{m.ID, m.Body}
	}
	prompt := struct {
		TicketID       string            `json:"ticketID"`
		Title          string            `json:"title"`
		Description    string            `json:"description"`
		AgentName      string            `json:"agentName"`
		AgentRole      string            `json:"agentRole"`
		Instructions   string            `json:"instructions"`
		Messages       []externalMessage `json:"messages"`
		Feedback       string            `json:"feedback"`
		PreviousResult string            `json:"previousResult"`
	}{p.ItemID, p.Item.Title, p.Item.Description, p.Agent.Name, p.Agent.Role, p.Agent.Instructions, lines, p.Feedback, previous.Text}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(prompt); err != nil {
		return "", err
	}
	if bytes.ContainsFunc(out.Bytes(), func(r rune) bool { return unicode.Is(unicode.Bidi_Control, r) }) {
		return "", errors.New("Remove bidirectional control characters before copying this request.")
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}

func (p personalAnswer) digest(workspace string) string {
	raw, _ := json.Marshal(p)
	return fmt.Sprintf("%x", sha256.Sum256(append(raw, workspace...)))
}

func (w workspaceData) validateHandoffs(messages map[string]message) error {
	if len(w.Handoffs) == 0 {
		return nil
	}
	invalid := errors.New("Cannot verify the external answer history.")
	items := map[string]workItem{}
	for _, t := range w.Items {
		items[t.ID] = t
	}
	latest := map[string]personalAnswer{}
	ids, replies := map[string]bool{}, map[string]bool{}
	for _, p := range w.Handoffs {
		item := items[p.ItemID]
		if p.ID == "" || ids[p.ID] || p.CreatedAt.IsZero() || item.ID == "" || p.Item.ID != item.ID || p.Item.ProjectID != item.ProjectID || p.Item.MessageID != item.MessageID || p.Item.Status == "done" || !label(p.Item.Title, 200) || !validField(p.Item.Description, 16000, true) || !handoffText(p.Text, 15000) || strings.TrimSpace(p.Text) == "" {
			return invalid
		}
		if p.Item.AssigneeID == "" || p.Item.AssigneeID == "me" {
			if p.Agent != (localAgent{}) {
				return invalid
			}
		} else if p.Agent.ID != p.Item.AssigneeID || !label(p.Agent.Name, 80) || !label(p.Agent.Role, 120) || !validField(p.Agent.Instructions, 8000, true) || !slices.Contains([]string{"demo", "codex", "claude"}, p.Agent.Provider) {
			return invalid
		}
		prompt, err := p.render(messages, latest[p.ItemID])
		if err != nil || prompt != p.Prompt {
			return invalid
		}
		expected := "review"
		if p.AcceptedAt != nil {
			if p.AcceptedAt.IsZero() {
				return invalid
			}
			expected = "accepted"
		}
		if p.ReplyID != "" {
			reply := messages[p.ReplyID]
			if item.MessageID == "" || replies[p.ReplyID] || p.AcceptedAt == nil || reply.ParentID != threadRoot(messages[item.MessageID]) || reply.Body != p.reply() {
				return invalid
			}
			replies[p.ReplyID] = true
			expected = "shared"
		}
		if p.Status != expected {
			return invalid
		}
		ids[p.ID] = true
		latest[p.ItemID] = p
	}
	return nil
}

func (a *app) personalHandoff(w http.ResponseWriter, r *http.Request) {
	var in handoffAction
	if !a.decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	ws := &a.workspace
	ws.mu.Lock()
	defer ws.mu.Unlock()
	next := ws.data
	var item workItem
	var agent localAgent
	for _, v := range next.Items {
		if v.ID == id {
			item = v
			break
		}
	}
	if item.ID == "" {
		problem(w, 404, "Ticket not found.")
		return
	}
	for _, v := range next.Agents {
		if v.ID == item.AssigneeID {
			agent = v
			break
		}
	}
	messages := make(map[string]message, len(next.Messages))
	for _, m := range next.Messages {
		messages[m.ID] = m
	}
	var latest personalAnswer
	i := len(next.Handoffs) - 1
	for ; i >= 0; i-- {
		if next.Handoffs[i].ItemID == id {
			latest = next.Handoffs[i]
			break
		}
	}
	now := time.Now().UTC()
	switch in.Action {
	case "preview", "submit":
		if item.Status == "done" || latest.ID != in.PreviousID || latest.AcceptedAt != nil {
			problem(w, 409, "Refresh and review the current ticket and answer first.")
			return
		}
		p := personalAnswer{ItemID: id, Item: item, Agent: agent, MessageIDs: append([]string{}, in.MessageIDs...), Feedback: in.Feedback, PreviousID: in.PreviousID}
		prompt, err := p.render(messages, latest)
		if err != nil {
			problem(w, 400, err.Error())
			return
		}
		p.Prompt = prompt
		digest := p.digest(a.workspaceID)
		if in.Action == "preview" {
			writeJSON(w, 200, map[string]string{"workspaceID": a.workspaceID, "prompt": prompt, "digest": digest})
			return
		}
		if digest != in.Digest {
			problem(w, 409, "The ticket or request changed. Preview the current request before saving an answer.")
			return
		}
		if !handoffText(in.Text, 15000) || strings.TrimSpace(in.Text) == "" {
			problem(w, 400, "Paste a plain text answer of up to 15,000 characters without hidden control characters.")
			return
		}
		p.ID, p.Text, p.Status, p.CreatedAt = rand.Text(), in.Text, "review", now
		next.Handoffs = append(slices.Clip(next.Handoffs), p)
	case "accept", "share":
		if i < 0 || latest.ID != in.ResultID || in.TextDigest != fmt.Sprintf("%x", sha256.Sum256([]byte(latest.Text))) {
			problem(w, 409, "Review the latest answer first.")
			return
		}
		if in.Action == "accept" {
			if latest.Status != "review" || latest.Item != item || latest.Agent != agent {
				problem(w, 409, "The ticket, profile or answer changed. Review the current version or request a revision.")
				return
			}
			latest.Status, latest.AcceptedAt = "accepted", &now
		} else {
			if latest.Status != "accepted" || item.MessageID == "" {
				problem(w, 409, "Only an accepted answer can be shared once in its original thread.")
				return
			}
			source := messages[item.MessageID]
			latest.Status, latest.ReplyID = "shared", fmt.Sprintf("M-%d", len(next.Messages)+1)
			next.Messages = append(slices.Clip(next.Messages), message{latest.ReplyID, source.ChannelID, threadRoot(source), "me", latest.reply(), now})
		}
		next.Handoffs = slices.Clone(next.Handoffs)
		next.Handoffs[i] = latest
	default:
		problem(w, 400, "Unknown handoff action.")
		return
	}
	if err := a.savePersonal(next); err != nil {
		problem(w, 409, "Could not confirm the saved answer. Refresh before retrying.")
		return
	}
	a.writeWorkspace(w, r, next)
}
