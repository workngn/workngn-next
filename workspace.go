package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

// Personal work and checkout-specific conversations never share a file or
// reference ticket history, repository contents, receipts or provider state.
type workspaceStore struct {
	revision uint64
	pending  *checklistApproval
	mu       sync.Mutex
	path     string
	last     os.FileInfo
	data     workspaceData
}

type workspaceData struct {
	Sprints        []sprint                 `json:"sprints,omitempty"`
	Progress       []progressReply          `json:"progress,omitempty"`
	TicketViews    []ticketView             `json:"ticketViews,omitempty"`
	ReadThrough    map[string]string        `json:"readThrough,omitempty"`
	Plans          []ticketPlan             `json:"plans,omitempty"`
	TicketActivity map[string][]ticketEvent `json:"ticketActivity,omitempty"`
	ReviewShares   []reviewShare            `json:"reviewShares,omitempty"`
	Handoffs       []personalAnswer         `json:"handoffs,omitempty"`
	TaskResults    []taskResult             `json:"taskResults"`
	Checklists     []checklist              `json:"checklists"`
	Projects       []localProject           `json:"projects"`
	Channels       []channel                `json:"channels"`
	Messages       []message                `json:"messages"`
	Items          []workItem               `json:"items"`
	Agents         []localAgent             `json:"agents"`
}

type workspaceFile struct {
	Version int    `json:"version"`
	Repo    string `json:"repo"`
	workspaceData
}

type localProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type channel struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectID"`
	Name      string `json:"name"`
}

type message struct {
	ID        string    `json:"id"`
	ChannelID string    `json:"channelID"`
	ParentID  string    `json:"parentID"`
	AuthorID  string    `json:"authorID"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

type workItem struct {
	ID          string `json:"id"`
	ProjectID   string `json:"projectID"`
	MessageID   string `json:"messageID"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Priority    string `json:"priority"`
	StoryPoints string `json:"storyPoints,omitempty"`
	Status      string `json:"status"`
	AssigneeID  string `json:"assigneeID"`
}

type localAgent struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Role         string `json:"role"`
	Provider     string `json:"provider"`
	Instructions string `json:"instructions"`
}

func (a *app) openWorkspace() error {
	ws := &a.workspace
	ws.path = "personal.json"
	if a.repo != "" {
		ws.path = "workspace.json"
	}
	info, err := a.root.Lstat(ws.path)
	if errors.Is(err, os.ErrNotExist) {
		ws.data = workspaceData{
			Handoffs: []personalAnswer{}, TaskResults: []taskResult{}, Checklists: []checklist{}, Projects: []localProject{},
			Channels: []channel{}, Messages: []message{}, Items: []workItem{}, Agents: []localAgent{},
		}
		if a.repo == "" {
			ws.data.ReadThrough = make(map[string]string)
		}
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return errors.New("the workspace must be a private regular file")
	}
	raw, err := a.root.ReadFile(ws.path)
	if err != nil {
		return err
	}
	file, err := decodeWorkspace(raw, a.repo)
	if err != nil {
		return err
	}
	if file.Checklists == nil {
		file.Checklists = []checklist{}
	}
	ws.last = info
	ws.data = file.workspaceData
	// Establish an in-memory baseline before any new posts, including
	// replies created by sharing. Opening an older file does not rewrite it.
	if a.repo == "" && ws.data.ReadThrough == nil {
		ws.data.ReadThrough = make(map[string]string)
		for _, c := range ws.data.Channels {
			ws.data.ReadThrough[c.ID] = ""
		}
		for _, m := range ws.data.Messages {
			ws.data.ReadThrough[m.ChannelID] = m.ID
		}
	}
	if ws.data.TaskResults == nil {
		ws.data.TaskResults = []taskResult{}
	}
	if ws.data.Handoffs == nil {
		ws.data.Handoffs = []personalAnswer{}
	}
	if a.repo != "" && (len(ws.data.TaskResults) != 0 || len(ws.data.Handoffs) != 0) {
		return errors.New("personal task results cannot be loaded in a checkout")
	}
	for i, result := range ws.data.TaskResults {
		if result.Status == "running" {
			ws.data.TaskResults[i].Status = "failed"
			ws.data.TaskResults[i].Log = "Interrupted. Check usage before approving a new request."
			return a.savePersonal(ws.data)
		}
	}
	return nil
}

func (a *app) workspaceState(w http.ResponseWriter, r *http.Request) {
	// Only the explicit ticket check needs to read Git. Routine workspace
	// refreshes and revision probes stay independent of the checkout history.
	if r.Method == http.MethodGet && a.desktop && a.repo != "" && r.URL.Query().Has("checkout") {
		if _, err := describe(r.Context(), a.repo); err != nil {
			problem(w, http.StatusServiceUnavailable, "Cannot read the Git checkout.")
			return
		}
	}
	a.workspace.mu.Lock()
	data, revision := a.workspace.data, a.workspace.revision
	a.workspace.mu.Unlock()
	if r.URL.Query().Has("changes") {
		a.mu.RLock()
		revision += a.reviewRevision
		a.mu.RUnlock()
		writeJSON(w, 200, map[string]any{"workspaceID": a.workspaceID, "revision": revision})
		return
	}
	a.writeWorkspace(w, r, data)
}

func (a *app) writeWorkspace(w http.ResponseWriter, r *http.Request, data workspaceData) {
	owner := a.repo == "" && a.owner(r)
	enabled := a.repo == "" && a.codex.cli.Binary != ""
	codex := map[string]any{"desktop": a.desktop, "enabled": enabled}
	if enabled {
		codex["taskLimit"] = 1
	}
	if owner {
		a.mu.RLock()
		codex["ready"] = a.codex.status.Ready
		a.codex.requests.disclose(codex)
		a.mu.RUnlock()
		codex["unlocked"] = true
	} else {
		redacted := make([]taskResult, len(data.TaskResults))
		for i, t := range data.TaskResults {
			redacted[i] = taskResult{ID: t.ID, ItemID: t.ItemID, Status: t.Status, ReplyID: t.ReplyID}
		}
		data.TaskResults = redacted
	}
	reviews, active, checkout := a.workspaceReviews(data)
	limit := 0
	if a.repo != "" {
		limit = a.localJobLimit
	}
	data.ReviewShares = nil
	agents := data.agentRevisions()
	var sprintRevisions map[string]string
	if a.repo == "" {
		sprintRevisions = data.sprintRevisions()
	}
	writeJSON(w, 200, struct {
		Checkout            string            `json:"checkout,omitempty"`
		SprintRevisions     map[string]string `json:"sprintRevisions,omitempty"`
		LocalJobLimit       int               `json:"localJobLimit,omitempty"`
		LocalJobsActive     int               `json:"localJobsActive"`
		StandaloneRevisions map[string]string `json:"standaloneRevisions"`
		PlanRevisions       map[string]string `json:"planRevisions,omitempty"`
		AgentRevisions      map[string]string `json:"agentRevisions"`
		Reviews             []linkedReview    `json:"reviews"`
		Codex               map[string]any    `json:"codex"`
		WorkspaceID         string            `json:"workspaceID"`
		ReviewAvailable     bool              `json:"reviewAvailable"`
		User                map[string]string `json:"user"`
		Handoffs            []personalAnswer  `json:"handoffs"`
		workspaceData
	}{checkout, sprintRevisions, limit, active, data.standaloneRevisions(agents), data.planRevisions(agents), agents, reviews, codex, a.workspaceID, a.repo != "", map[string]string{"id": "me", "name": "You"}, data.Handoffs, data})
}

func validField(s string, n int, multiline bool) bool {
	return utf8.RuneCountInString(s) <= n && !strings.ContainsFunc(s, func(c rune) bool {
		return unicode.IsControl(c) && !(multiline && (c == '\n' || c == '\r' || c == '\t'))
	})
}

func label(s string, n int) bool {
	return s != "" && s == strings.TrimSpace(s) && validField(s, n, false)
}

func (w workspaceData) validate() error {
	if w.Projects == nil || w.Channels == nil || w.Messages == nil || w.Items == nil || w.Agents == nil {
		return errors.New("Missing workspace data.")
	}
	projects := map[string]bool{}
	names := map[string]bool{}
	for i, p := range w.Projects {
		key := strings.ToLower(p.Name)
		if p.ID != fmt.Sprintf("P-%d", i+1) || !label(p.Name, 80) || names[key] {
			return errors.New("Use a unique project name of up to 80 characters.")
		}
		projects[p.ID] = true
		names[key] = true
	}
	channels := map[string]string{}
	for i, c := range w.Channels {
		key := c.ProjectID + "\x00" + strings.ToLower(c.Name)
		if c.ID != fmt.Sprintf("C-%d", i+1) || !projects[c.ProjectID] || !label(c.Name, 60) || names[key] || strings.HasPrefix(c.Name, "#") {
			return errors.New("Choose a project and a unique channel name of up to 60 characters.")
		}
		names[key] = true
		channels[c.ID] = c.ProjectID
	}
	messages := map[string]message{}
	for i, m := range w.Messages {
		parent := messages[m.ParentID]
		if m.ID != fmt.Sprintf("M-%d", i+1) || channels[m.ChannelID] == "" || m.AuthorID != "me" || m.CreatedAt.IsZero() || strings.TrimSpace(m.Body) == "" || !validField(m.Body, 16000, true) {
			return errors.New("Choose a channel and write a message of up to 16,000 characters.")
		}
		if m.ParentID != "" && (parent.ChannelID != m.ChannelID || parent.ParentID != "") {
			return errors.New("Reply to a top-level message in this channel.")
		}
		messages[m.ID] = m
	}
	if w.ReadThrough != nil {
		if len(w.ReadThrough) != len(channels) {
			return errors.New("Missing channel read positions.")
		}
		for id, through := range w.ReadThrough {
			if channels[id] == "" || (through != "" && messages[through].ChannelID != id) {
				return errors.New("Invalid channel read position.")
			}
		}
	}
	assigned := map[string]bool{"": true, "me": true}
	names = map[string]bool{"me": true, "you": true}
	for i, a := range w.Agents {
		key := strings.ToLower(a.Name)
		if a.ID != fmt.Sprintf("A-%d", i+1) || !label(a.Name, 80) || names[key] {
			return errors.New("Use a unique agent name of up to 80 characters.")
		}
		if !label(a.Role, 120) || !validField(a.Instructions, 8000, true) || !slices.Contains([]string{"demo", "codex", "claude"}, a.Provider) {
			return errors.New("Choose a provider, a role of up to 120 characters and instructions of up to 8,000 characters.")
		}
		names[key] = true
		assigned[a.ID] = true
	}
	parents, err := w.planParents()
	if err != nil {
		return err
	}
	linked := map[string]string{}
	for i, t := range w.Items {
		if t.ID != ticketID(i) || !projects[t.ProjectID] || !label(t.Title, 200) || !validField(t.Description, 16000, true) {
			return errors.New("Choose a project, a title of up to 200 characters and a description of up to 16,000 characters.")
		}
		if !validStoryPoints(t.StoryPoints) {
			return errors.New("Leave story points blank or enter a whole number from 0 to 999.")
		}
		if !assigned[t.AssigneeID] || !validTicketValue("status", t.Status, assigned) || !validTicketValue("priority", t.Priority, assigned) {
			return errors.New("Choose a valid status, priority and assignee.")
		}
		if t.MessageID != "" {
			if channels[messages[t.MessageID].ChannelID] != t.ProjectID {
				return errors.New("Choose a message in this project.")
			}
			// Only a validated plan may reuse the original ticket’s source.
			// Keep the first link so a normal create cannot claim it again.
			if parent := parents[t.ID]; parent != "" && linked[t.MessageID] == parent {
				continue
			}
			if linked[t.MessageID] != "" {
				return errors.New("This message is already linked to a work item.")
			}
			linked[t.MessageID] = t.ID
		}
	}
	if err := w.validateSprints(projects); err != nil {
		return err
	}
	if err := w.validateProgress(messages, assigned); err != nil {
		return err
	}
	if err := w.validateViews(projects, assigned); err != nil {
		return err
	}
	if err := w.validateTicketActivity(assigned); err != nil {
		return err
	}
	if err := w.validateHandoffs(messages); err != nil {
		return err
	}
	if err := w.validateTasks(messages); err != nil {
		return err
	}
	return w.validateChecklists(messages)
}

func decodeWorkspace(raw []byte, repo string) (workspaceFile, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	var file workspaceFile
	if !utf8.Valid(raw) || d.Decode(&file) != nil || d.Decode(new(any)) != io.EOF || file.Version != 1 || file.Repo != repo ||
		(repo != "" && (file.ReadThrough != nil || file.TicketViews != nil || file.Progress != nil || file.Sprints != nil || file.hasEstimates())) ||
		(repo == "" && len(file.ReviewShares) > 0) || file.validate() != nil {
		return workspaceFile{}, errors.New("cannot verify this workspace. Its data was left unchanged")
	}

	return file, nil
}

// The desktop passes only an open snapshot on stdin. Do not open a workspace,
// recover running tasks, initialize providers or print diagnostics here.
func backupStatus(input io.Reader, output io.Writer) int {
	const limit = 128 << 20
	raw, err := io.ReadAll(io.LimitReader(input, limit+1))
	if err != nil || len(raw) > limit {
		return 1
	}
	file, err := decodeWorkspace(raw, "")
	if err != nil {
		return 1
	}
	counts := struct {
		Messages  int `json:"messages"`
		Tickets   int `json:"tickets"`
		Decisions int `json:"decisions"`
	}{Messages: len(file.Messages), Tickets: len(file.Items)}
	for _, result := range file.TaskResults {
		if result.Status == "running" {
			return 2
		}
		if result.AcceptedAt != nil {
			counts.Decisions++
		}
	}
	for _, result := range file.Checklists {
		if result.AcceptedAt != nil {
			counts.Decisions++
		}
	}
	for _, result := range file.Handoffs {
		if result.AcceptedAt != nil {
			counts.Decisions++
		}
	}
	if json.NewEncoder(output).Encode(counts) != nil {
		return 1
	}
	return 0
}
