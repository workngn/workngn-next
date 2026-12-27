package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/workngn/workngn-next/internal/providers"
)

type taskResult struct {
	ID         string     `json:"id"`
	ItemID     string     `json:"itemID"`
	Status     string     `json:"status"`
	AgentID    string     `json:"agentID,omitempty"`
	AgentName  string     `json:"agentName,omitempty"`
	Model      string     `json:"model,omitempty"`
	MessageIDs []string   `json:"messageIDs,omitempty"`
	PreviousID string     `json:"previousID,omitempty"`
	Feedback   string     `json:"feedback,omitempty"`
	Log        string     `json:"log,omitempty"`
	Text       string     `json:"text,omitempty"`
	CreatedAt  time.Time  `json:"createdAt,omitzero"`
	AcceptedAt *time.Time `json:"acceptedAt,omitempty"`
	ReplyID    string     `json:"replyID,omitempty"`
}

func (t taskResult) reply() string { return "Codex · " + t.ItemID + "\n\n" + t.Text }

type taskAction struct {
	GoalRevision string   `json:"goalRevision"`
	Action       string   `json:"action"`
	MessageIDs   []string `json:"messageIDs"`
	Feedback     string   `json:"feedback"`
	PreviousID   string   `json:"previousID"`
	Approval     string   `json:"approval"`
	Approved     bool     `json:"approved"`
	ResultID     string   `json:"resultID"`
	TextDigest   string   `json:"textDigest"`
}

type taskApproval struct {
	id, workspace, scope, model string
	owner                       [32]byte
	expires                     time.Time
	item                        workItem
	agent                       localAgent
	selection                   taskAction
}

func (data workspaceData) currentResult(id string) int {
	for i := len(data.TaskResults) - 1; i >= 0; i-- {
		t := data.TaskResults[i]
		if t.ItemID == id && t.Status != "failed" {
			return i
		}
	}
	return -1
}

// A goal preview stays tied to its plan, including dependencies that
// may reopen in another window before the owner submits approval.
func (data workspaceData) readyGoalTask(id, revision string) bool {
	revisions := data.planRevisions(data.agentRevisions())
	index := data.reviewIndex()
	for _, plan := range data.Plans {
		if revisions[plan.ParentID] != revision || index.items[plan.ParentID].Status == "done" {
			continue
		}
		for _, task := range plan.Tasks {
			if task.ItemID == id {
				return !slices.ContainsFunc(task.DependsOn, func(dep string) bool { return index.items[dep].Status != "done" })
			}
		}
	}
	return false
}

func (data workspaceData) taskInput(id string, in taskAction) (providers.Task, workItem, localAgent, error) {
	var item workItem
	var agent localAgent
	for _, t := range data.Items {
		if t.ID == id {
			item = t
			break
		}
	}
	for _, a := range data.Agents {
		if a.ID == item.AssigneeID {
			agent = a
			break
		}
	}
	var task providers.Task
	if item.ID == "" || item.Status == "done" || agent.Provider != "codex" {
		return task, item, agent, errors.New("Assign an open ticket to a Codex agent first.")
	}
	if in.GoalRevision != "" && !data.readyGoalTask(id, in.GoalRevision) {
		return task, item, agent, errors.New("The goal changed or this task is blocked. Refresh Goals and check dependencies.")
	}
	task = providers.Task{TicketID: id, Title: item.Title, Description: item.Description, AgentID: agent.ID, AgentName: agent.Name, AgentRole: agent.Role, Instructions: agent.Instructions}
	if i := data.currentResult(id); i >= 0 {
		previous := data.TaskResults[i]
		if previous.Status != "review" || previous.ID != in.PreviousID || strings.TrimSpace(in.Feedback) == "" {
			return task, item, agent, errors.New("Review the current result before requesting a revision with feedback.")
		}
		task.PreviousResult = previous.Text
		task.Feedback = in.Feedback
	} else if in.Feedback != "" || in.PreviousID != "" {
		return task, item, agent, errors.New("There is no previous result for this revision.")
	}
	messages := make(map[string]message, len(data.Messages))
	for _, m := range data.Messages {
		messages[m.ID] = m
	}
	selected, ok := selectTaskMessages(messages, item.MessageID, in.MessageIDs)
	if !ok {
		return task, item, agent, errors.New("Choose up to five distinct messages from the linked thread.")
	}
	task.Messages = selected
	return task, item, agent, nil
}

func selectTaskMessages(messages map[string]message, source string, ids []string) ([]providers.TaskMessage, bool) {
	if len(ids) > 5 {
		return nil, false
	}
	selected := []providers.TaskMessage{}
	seen := map[string]bool{}
	for _, id := range ids {
		m := messages[id]
		if m.ID == "" || seen[id] || threadRoot(m) != threadRoot(messages[source]) {
			return nil, false
		}
		selected = append(selected, providers.TaskMessage{ID: id, Body: m.Body})
		seen[id] = true
	}
	return selected, true
}

func (a *app) personalTask(w http.ResponseWriter, r *http.Request) {
	var in taskAction
	if !a.decode(w, r, &in) || !a.requireOwner(w, r) {
		return
	}
	id := r.PathValue("id")
	if in.Action == "cancel" {
		a.mu.Lock()
		current := a.codex.active
		ok := current != nil && current.ticketID == id && current.id == in.ResultID
		if ok {
			current.cancel()
		}
		a.mu.Unlock()
		if !ok {
			problem(w, 409, "This request is no longer running.")
			return
		}
		a.workspaceState(w, r)
		return
	}
	switch in.Action {
	case "discard":
		// A stale window may only revoke its own exact preview. This operation
		// never acquires the CLI profile or cancels an active request.
		a.mu.Lock()
		pending := a.codex.tasks[id]
		matched := pending != nil && pending.workspace == a.workspaceID && pending.owner == ownerKey(r) && pending.id == in.Approval
		if matched {
			delete(a.codex.tasks, id)
		}
		a.mu.Unlock()
		if !matched {
			problem(w, 409, "This preview was already cleared or replaced. No other preview was discarded.")
			return
		}
		a.workspaceState(w, r)
		return
	case "accept", "share":
		// Local decisions take the workspace lock, not the provider's profile.
		a.decideTask(w, r, id, in)
		return
	case "preview", "approve":
	default:
		problem(w, 400, "Unknown task action.")
		return
	}

	// One configured profile, one CLI operation. Consume a matching approval
	// even on a busy response so retrying cannot silently launch a paid run.
	a.mu.Lock()
	acquired := a.worker.TryLock()
	p := a.codex.tasks[id]
	if (in.Action == "approve" && p != nil && p.id == in.Approval) || (in.Action == "preview" && acquired) {
		delete(a.codex.tasks, id)
	}
	a.mu.Unlock()
	if !acquired {
		problem(w, 409, "This Codex profile handles one request at a time. Nothing was queued. Wait for it to finish, then preview and approve again.")
		return
	}
	defer a.worker.Unlock()
	if !a.allowRequest(w) {
		return
	}
	if in.Action == "preview" {
		a.previewTask(w, r, id, in)
	} else {
		a.runTask(w, r, id, in, p)
	}
}

func (a *app) previewTask(w http.ResponseWriter, r *http.Request, id string, in taskAction) {
	if !a.codex.unchanged() {
		problem(w, 409, "The dedicated Codex profile or executable changed. Restart Workngn.")
		return
	}
	a.workspace.mu.Lock()
	data := a.workspace.data
	a.workspace.mu.Unlock()
	task, item, agent, err := data.taskInput(id, in)
	if err != nil {
		problem(w, 400, err.Error())
		return
	}
	p, err := a.codex.cli.PrepareTask(r.Context(), task)
	if err != nil || !p.Ready {
		problem(w, 409, "Check your dedicated Codex profile and keep the request within 96 KiB.")
		return
	}
	pending := &taskApproval{id: rand.Text(), workspace: a.workspaceID, scope: p.Scope, model: p.Model, owner: ownerKey(r), expires: time.Now().Add(5 * time.Minute), item: item, agent: agent, selection: in}
	a.mu.Lock()
	if a.codex.tasks == nil {
		a.codex.tasks = make(map[string]*taskApproval)
	}
	for key, prior := range a.codex.tasks {
		if !time.Now().Before(prior.expires) {
			delete(a.codex.tasks, key)
		}
	}
	a.codex.tasks[id] = pending
	a.mu.Unlock()
	out := map[string]any{"workspaceID": a.workspaceID, "approval": pending.id, "expiresAt": pending.expires, "prompt": p.Prompt, "instructions": p.Instructions, "version": p.Version, "model": p.Model, "account": p.Account, "plan": p.Plan}
	a.codex.requests.disclose(out)
	writeJSON(w, 200, out)
}

func (a *app) runTask(w http.ResponseWriter, r *http.Request, id string, in taskAction, p *taskApproval) {
	if p == nil || !in.Approved || p.workspace != a.workspaceID || p.owner != ownerKey(r) || p.id != in.Approval || p.item.ID != id || !a.codex.unchanged() {
		problem(w, 409, "Preview this ticket again before requesting a Codex run.")
		return
	}
	ws := &a.workspace
	ws.mu.Lock()
	next := ws.data
	task, item, agent, err := next.taskInput(id, p.selection)
	if err != nil || item != p.item || agent != p.agent || !time.Now().Before(p.expires) {
		ws.mu.Unlock()
		problem(w, 409, "The ticket, profile or approval changed. Preview the request again.")
		return
	}
	result := taskResult{ID: rand.Text(), ItemID: id, AgentID: agent.ID, AgentName: agent.Name, MessageIDs: p.selection.MessageIDs, Feedback: p.selection.Feedback, PreviousID: p.selection.PreviousID, Model: p.model, CreatedAt: time.Now().UTC(), Status: "running", Log: "Waiting for Codex."}
	next.TaskResults = append(slices.Clip(next.TaskResults), result)
	index := len(next.TaskResults) - 1
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	a.mu.Lock()
	a.codex.active = &activeRun{id, result.ID, cancel}
	if a.codex.stopping {
		cancel()
	}
	a.mu.Unlock()
	err = a.savePersonal(next)
	ws.mu.Unlock()
	var text string
	if err == nil && ctx.Err() == nil && time.Now().Before(p.expires) {
		text, err = a.codex.cli.GenerateTask(ctx, task, a.requestConsent(p.scope, p.expires))
	}
	a.mu.Lock()
	a.codex.active = nil
	stopped := ctx.Err()
	a.mu.Unlock()

	ws.mu.Lock()
	next = ws.data
	if index >= len(next.TaskResults) || next.TaskResults[index].ID != result.ID {
		ws.mu.Unlock()
		problem(w, 409, "Could not record the request. Check the workspace folder before retrying.")
		return
	}
	next.TaskResults = slices.Clone(next.TaskResults)
	result.Status = "failed"
	result.Log = "No confirmed result. Check Codex usage before approving another request."
	if errors.Is(stopped, context.Canceled) {
		result.Log = "Stopped. Usage already sent may count against your plan."
	} else if stopped == nil && err == nil && strings.TrimSpace(text) != "" {
		result.Status = "review"
		result.Log = "Generated by Codex using " + p.model + ". Review before accepting."
		result.Text = text
	}
	next.TaskResults[index] = result
	err = a.savePersonal(next)
	ws.mu.Unlock()
	if err != nil {
		problem(w, 409, "Could not confirm the saved result. Check usage and restart before retrying.")
		return
	}
	a.writeWorkspace(w, r, next)
}

func (a *app) decideTask(w http.ResponseWriter, r *http.Request, id string, in taskAction) {
	ws := &a.workspace
	ws.mu.Lock()
	next := ws.data
	i := next.currentResult(id)
	if !in.Approved || i < 0 || !matchesDecision(next.TaskResults[i], in) {
		ws.mu.Unlock()
		problem(w, 409, "Review the current result before confirming this action.")
		return
	}
	next.TaskResults = slices.Clone(next.TaskResults)
	t := &next.TaskResults[i]
	now := time.Now().UTC()
	if in.Action == "accept" {
		t.AcceptedAt = &now
		t.Status = "accepted"
		t.Log = "Accepted locally."
	} else {
		var source message
		for _, item := range next.Items {
			if item.ID == id {
				for _, m := range next.Messages {
					if m.ID == item.MessageID {
						source = m
						break
					}
				}
				break
			}
		}
		if source.ID == "" {
			ws.mu.Unlock()
			problem(w, 409, "This ticket has no original conversation.")
			return
		}
		t.ReplyID = fmt.Sprintf("M-%d", len(next.Messages)+1)
		t.Status = "shared"
		t.Log = "Shared in the original thread."
		next.Messages = append(slices.Clip(next.Messages), message{t.ReplyID, source.ChannelID, threadRoot(source), "me", t.reply(), now})
	}
	err := a.savePersonal(next)
	ws.mu.Unlock()
	if err != nil {
		problem(w, 409, "Could not save the decision. Refresh and check before retrying.")
		return
	}
	a.writeWorkspace(w, r, next)
}

func matchesDecision(t taskResult, in taskAction) bool {
	return t.ID == in.ResultID && in.TextDigest == fmt.Sprintf("%x", sha256.Sum256([]byte(t.Text))) &&
		((in.Action == "accept" && t.Status == "review") || (in.Action == "share" && t.Status == "accepted"))
}

func (a *app) savePersonal(next workspaceData) error {
	if err := next.validate(); err != nil {
		return err
	}
	return a.replaceSnapshot(a.workspace.path, &a.workspace.last, workspaceFile{1, "", next}, func() { a.workspace.data = next })
}

func (w workspaceData) validateTasks(messages map[string]message) error {
	invalid := errors.New("Cannot verify the saved Codex task history.")
	items := map[string]workItem{}
	for _, t := range w.Items {
		items[t.ID] = t
	}
	results := map[string]bool{}
	latest := map[string]taskResult{}
	for index, t := range w.TaskResults {
		item := items[t.ItemID]
		prior := latest[t.ItemID]
		// Failed revisions retain their original parent after its later acceptance.
		// They cannot replace the reviewable text or reopen an accepted result.
		if t.ID == "" || results[t.ID] || t.CreatedAt.IsZero() || item.ID == "" || prior.ID != t.PreviousID ||
			(prior.ID != "" && prior.Status != "review" && t.Status != "failed") || (prior.ID == "") != (t.Feedback == "") || !validField(t.Feedback, 4000, true) {
			return invalid
		}
		if _, ok := selectTaskMessages(messages, item.MessageID, t.MessageIDs); !ok {
			return invalid
		}
		results[t.ID] = true
		hasDecision := t.Status == "accepted" || t.Status == "shared"
		if hasDecision != (t.AcceptedAt != nil) || (t.Status == "shared") != (t.ReplyID != "") {
			return invalid
		}
		switch t.Status {
		case "running", "failed":
			if t.Text != "" || t.Status == "running" && index != len(w.TaskResults)-1 {
				return invalid
			}

		case "review", "accepted", "shared":
			if strings.TrimSpace(t.Text) == "" || !validField(t.Text, 15000, true) || len(t.Text) > 32<<10 {
				return invalid
			}
			latest[t.ItemID] = t
			if t.Status == "shared" {
				m := messages[t.ReplyID]
				if item.MessageID == "" || m.Body != t.reply() || m.ParentID != threadRoot(messages[item.MessageID]) {
					return invalid
				}
			}
		default:
			return invalid
		}
	}
	return nil
}
