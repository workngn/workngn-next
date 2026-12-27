package hosteddb

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/workngn/workngn-next/hosted/internal/runnerplan"
	"github.com/workngn/workngn-next/internal/hosted"
)

// RunnerHub manages disposable staging connections. Enrollment alone
// never authorizes a task, repository access or reconnection.
type RunnerHub struct {
	host   string
	store  Store
	mu     sync.Mutex
	open   map[string]*presence
	reset  time.Time
	starts int
}

type runnerStatus struct {
	Checklists bool              `json:"checklists,omitempty"`
	Task       *runnerplan.Offer `json:"task,omitempty"`

	Workspace string    `json:"workspaceID"`
	Project   string    `json:"project"`
	Reference string    `json:"reference"`
	Status    string    `json:"status"`
	Until     time.Time `json:"until"`
}
type presence struct {
	runnerStatus
	ctx      context.Context
	owner    Session
	changed  chan struct{}
	reviewed *runnerplan.Offer
	receipt  checklistReceipt
}

var projectSlug = regexp.MustCompile("^[a-z][a-z0-9-]{0,39}$")

func NewRunnerHub(host string, store Store) *RunnerHub {
	return &RunnerHub{host: host, store: store, open: make(map[string]*presence)}
}

func (h *RunnerHub) owner(ctx context.Context, session Session, workspace string, action func(context.Context, *request) error) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var inputError error
	err := h.store.withSession(ctx, session, func(ctx context.Context, tx pgx.Tx) error {
		if err := hosted.Authorize(ctx, &request{tx: tx}, hosted.ManageMembers, hosted.Target{WorkspaceID: workspace}); err != nil {
			return err
		}
		// Lock the exact revision while checking this frame. Keep user-facing
		// input errors separate from database failures and expired sessions.
		err := action(ctx, &request{tx: tx, writing: true})
		if err == ErrTicketConflict || err == errMalformed {
			inputError = err
			return nil
		}
		return err
	})
	if err != nil {
		return err
	}
	return inputError
}

func (p *presence) live() bool { return p.ctx.Err() == nil && time.Now().Before(p.Until) }

func (h *RunnerHub) control(ctx context.Context, session Session, path string, in map[string]string) (any, error) {
	workspace := in["workspaceID"]
	list := path == "/api/runners/list"
	enrollment := path == "/api/runners/approve" || path == "/api/runners/revoke"
	if !validUUID.MatchString(workspace) || (list && !fields(in, "workspaceID")) ||
		(!list && !projectSlug.MatchString(in["project"])) ||
		(enrollment && !fields(in, "workspaceID", "project", "reference")) {
		return nil, errMalformed
	}
	rows := []runnerStatus{}
	// Hold the registry lock through transaction completion. A failed commit
	// must never make a provisional approval visible to the stream.
	h.mu.Lock()
	defer h.mu.Unlock()
	var approved *presence
	err := h.owner(ctx, session, workspace, func(ctx context.Context, q *request) error {
		if list {
			for _, p := range h.open {
				if p.Workspace == workspace && p.live() {
					if p.owner == session {
						if err := p.validate(ctx, q); err != nil {
							return err
						}
						row := p.runnerStatus
						if p.reviewed != nil {
							row.Task = p.reviewed
						}
						if row.Task != nil {
							copy := *row.Task
							copy.Challenge = ""
							row.Task = &copy
						}
						rows = append(rows, row)
					} else {
						row := p.runnerStatus
						row.Task = nil
						row.Checklists = false
						rows = append(rows, row)
					}
				}
			}
			return nil
		}
		p := h.open[in["reference"]]
		if p == nil || !p.live() || p.Project != in["project"] || p.Workspace != workspace {
			return hosted.ErrDenied
		}
		switch path {
		case "/api/runners/offer", "/api/runners/review", "/api/runners/save":
			if p.owner != session || p.Status != "enrolled" {
				return hosted.ErrDenied
			}
			var err error
			if path == "/api/runners/save" {
				err = p.save(ctx, q, in)
			} else if path == "/api/runners/offer" {
				err = p.offer(ctx, q, in)
			} else {
				err = p.review(ctx, q, in)
			}
			if err != nil {
				return err
			}
			approved = p
		case "/api/runners/approve":
			if p.Status != "pending" {
				return hosted.ErrDenied
			}
			approved = p
			p.owner = session
			p.Status = "enrolled"
			p.Until = time.Now().UTC().Add(15 * time.Minute)
		case "/api/runners/revoke":
			delete(h.open, p.Reference)
		default:
			return hosted.ErrDenied
		}
		select {
		case p.changed <- struct{}{}:
		default:
		}
		return nil
	})
	if err != nil {
		if approved != nil {
			delete(h.open, approved.Reference)
		}
		return nil, err
	}
	if !list {
		return nil, nil
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Reference < rows[j].Reference })
	return map[string]any{"runners": rows}, nil
}

func (h *RunnerHub) start(ctx context.Context, workspace, project string) *presence {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now().UTC()
	if !now.Before(h.reset) {
		h.reset = now.Add(time.Minute)
		h.starts = 0
	}
	if h.starts >= 32 || len(h.open) >= 8 {
		return nil
	}
	var random [10]byte
	rand.Read(random[:])
	ref := hex.EncodeToString(random[:])
	if h.open[ref] != nil {
		return nil
	}
	h.starts++
	p := &presence{runnerStatus: runnerStatus{Workspace: workspace, Project: project, Reference: ref, Status: "pending", Until: now.Add(2 * time.Minute)}, ctx: ctx, changed: make(chan struct{}, 1)}
	h.open[ref] = p
	return p
}

func (h *RunnerHub) current(p *presence, in map[string]string) runnerStatus {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.open[p.Reference] == p && p.live() {
		if p.Status == "pending" && in == nil {
			return p.runnerStatus
		}
		if h.owner(p.ctx, p.owner, p.Workspace, func(ctx context.Context, q *request) error {
			if err := p.validate(ctx, q); err != nil {
				return err
			}
			if in != nil {
				return p.receive(in)
			}
			return nil
		}) == nil && p.live() {
			return p.runnerStatus
		}
	}
	delete(h.open, p.Reference)
	out := p.runnerStatus
	out.Status = "ended"
	out.Task = nil
	return out
}

// ServeHTTP accepts an outbound, cookie-free CLI connection. Pending streams
// behave identically for unknown workspaces. Only a separate explicit owner
// offer can disclose a ticket on a checklist-capable connection.
func (h *RunnerHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	duplex := r.Header.Get("X-Workngn-Runner") == "2"
	if r.Method != "POST" || r.TLS == nil || r.Host != h.host || h.host == "" || r.URL.RequestURI() != "/stage/runner" ||
		len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Type") != "application/json" ||
		len(r.Header.Values("X-Workngn-Runner")) != 1 || (!duplex && r.Header.Get("X-Workngn-Runner") != "1") {
		w.WriteHeader(403)
		return
	}
	for _, key := range []string{"Content-Encoding", "Authorization", "Cookie", "Origin", "Sec-Fetch-Site"} {
		if len(r.Header.Values(key)) != 0 {
			w.WriteHeader(403)
			return
		}
	}
	writer := http.NewResponseController(w)
	var frames <-chan map[string]string
	var initial io.Reader = http.MaxBytesReader(w, r.Body, 256)
	if duplex {
		if r.ProtoMajor != 1 || writer.EnableFullDuplex() != nil {
			w.WriteHeader(400)
			return
		}
		reader := bufio.NewScanner(r.Body)
		reader.Buffer(make([]byte, 1024), 512<<10)
		if !reader.Scan() || len(reader.Bytes()) > 256 {
			w.WriteHeader(400)
			return
		}
		initial = bytes.NewReader(bytes.Clone(reader.Bytes()))
		if writer.SetReadDeadline(time.Now().Add(18*time.Minute)) != nil {
			w.WriteHeader(400)
			return
		}
		var stop context.CancelFunc
		frames, stop = runnerFrames(r, reader)
		defer func() {
			stop()
			_ = writer.SetReadDeadline(time.Now())
			for range frames {
			}
		}()
	}
	in, err := readFields(initial)
	if err != nil || !fields(in, "workspaceID", "project") || !validUUID.MatchString(in["workspaceID"]) || !projectSlug.MatchString(in["project"]) {
		w.WriteHeader(400)
		return
	}
	p := h.start(r.Context(), in["workspaceID"], in["project"])
	if p == nil {
		w.WriteHeader(429)
		return
	}
	defer func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.open[p.Reference] == p {
			delete(h.open, p.Reference)
		}
	}()
	w.Header().Set("Content-Type", "application/x-ndjson")
	h.mu.Lock()
	p.Checklists = duplex
	h.mu.Unlock()
	var frame map[string]string
	enc := json.NewEncoder(w)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		out := h.current(p, frame)
		frame = nil
		if writer.SetWriteDeadline(time.Now().Add(5*time.Second)) != nil || enc.Encode(out) != nil || writer.Flush() != nil || out.Status == "ended" {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case f, ok := <-frames:
			if !ok {
				return
			}
			frame = f
		case <-tick.C:
		case <-p.changed:
		}
	}
}
