package hosteddb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/workngn/workngn-next/internal/hosted"
)

// API is a staging HTTPS handler. Supply the exact trusted host, an identity
// pool with a trusted verifier, and a separate runtime pool. It never listens.
type API struct {
	Gate    Gate
	Issuer  Issuer
	Store   Store
	Runners *RunnerHub // Optional, only for the disposable stage.
}

var validUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

var errMalformed = errors.New("invalid request")

func (a API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Referrer-Policy", "no-referrer")
	out, err := a.dispatch(w, r)
	switch {
	case err == nil:
		if out == nil {
			out = struct{}{}
		}
	case errors.Is(err, errMalformed):
		w.WriteHeader(http.StatusBadRequest)
		out = map[string]string{"error": "Invalid request."}
	case errors.Is(err, ErrClosureChanged):
		w.WriteHeader(http.StatusConflict)
		out = map[string]string{"error": "Workspace memberships changed. Review account closure again."}
	case errors.Is(err, ErrNameConflict):
		w.WriteHeader(http.StatusConflict)
		out = map[string]string{"error": "Name changed. Refresh before saving."}
	case errors.Is(err, ErrTicketConflict):
		w.WriteHeader(http.StatusConflict)
		out = map[string]string{"error": "Ticket changed. Read it again before saving."}
	case errors.Is(err, hosted.ErrDenied):
		w.WriteHeader(http.StatusForbidden)
		out = map[string]string{"error": "Access denied."}
	default:
		w.WriteHeader(http.StatusServiceUnavailable)
		out = map[string]string{"error": "Workspace unavailable. Check the result before retrying."}
	}
	_ = json.NewEncoder(w).Encode(out)
}

func (a API) dispatch(w http.ResponseWriter, r *http.Request) (any, error) {
	// Apply the same origin policy before the first session exists, too.
	origins := r.Header.Values("Origin")
	sites := r.Header.Values("Sec-Fetch-Site")
	if r.TLS == nil || r.Method != http.MethodPost || a.Gate.Host == "" || r.Host != a.Gate.Host ||
		len(origins) != 1 || origins[0] != "https://"+a.Gate.Host ||
		len(sites) > 1 || (len(sites) == 1 && sites[0] != "same-origin") {
		return nil, hosted.ErrDenied
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.EscapedPath() != r.URL.Path ||
		len(r.Header.Values("Content-Type")) != 1 || len(r.Header.Values("Content-Encoding")) != 0 {
		return nil, errMalformed
	}
	media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(params) > 0 && (len(params) != 1 || !strings.EqualFold(params["charset"], "utf-8")) {
		return nil, errMalformed
	}

	in, err := readFields(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		return nil, errMalformed
	}
	ctx := r.Context()
	if r.URL.Path == "/api/sign-in" {
		if !fields(in, "proof") || in["proof"] == "" {
			return nil, errMalformed
		}
		recovery := nonce()
		csrf := requestProof(recovery)
		cookie, err := a.Issuer.issue(ctx, in["proof"], csrf)
		if err != nil {
			return nil, err
		}
		http.SetCookie(w, cookie)
		http.SetCookie(w, sessionCookie(recoveryName, recovery, cookie.MaxAge))
		return map[string]string{"csrf": csrf}, nil
	}

	// Only this read-only bootstrap can recover the in-memory proof.
	// The same HTTPS, exact-origin and JSON checks above always apply.
	if r.URL.Path == "/api/session/resume" {
		if !fields(in) {
			return nil, errMalformed
		}
		marker := r.Header.Values("X-Workngn-Resume")
		cookies, recovery := r.CookiesNamed(cookieName), r.CookiesNamed(recoveryName)
		if len(marker) != 1 || marker[0] != "1" || len(r.Header.Values("X-Workngn-CSRF")) != 0 ||
			len(cookies) != 1 || len(cookies[0].Value) != 43 || len(recovery) != 1 || len(recovery[0].Value) != 43 {
			return nil, hosted.ErrDenied
		}
		csrf := requestProof(recovery[0].Value)
		if err := a.Store.withSession(ctx, reference(cookies[0].Value, csrf), nil); err != nil {
			return nil, err
		}
		return map[string]string{"csrf": csrf}, nil
	}

	session, err := a.Gate.Resolve(r)
	if err != nil {
		return nil, err
	}
	if r.URL.Path == "/api/account/review" {
		if !fields(in) {
			return nil, errMalformed
		}
		return a.Store.PrepareClosure(ctx, session)
	}
	if r.URL.Path == "/api/account/close" {
		if !fields(in, "confirmation", "phrase") || in["phrase"] != "CLOSE" || !validUUID.MatchString(in["confirmation"]) {
			return nil, errMalformed
		}
		if err := a.Store.CloseAccount(ctx, session, in["confirmation"]); err != nil {
			return nil, err
		}
		http.SetCookie(w, sessionCookie(cookieName, "", -1))
		http.SetCookie(w, sessionCookie(recoveryName, "", -1))
		return nil, nil
	}
	if r.URL.Path == "/api/sign-out" {
		if !fields(in) {
			return nil, errMalformed
		}
		if err := a.Store.SignOut(ctx, session); err != nil {
			return nil, err
		}
		http.SetCookie(w, sessionCookie(cookieName, "", -1))
		http.SetCookie(w, sessionCookie(recoveryName, "", -1))
		return nil, nil
	}
	return a.execute(ctx, session, r.URL.Path, in)
}

// The flat string protocol rejects duplicate and case-variant fields, extra
// values and nulls. Decoding directly into a struct would accept these.
func readFields(r io.Reader) (map[string]string, error) {
	raw, err := io.ReadAll(r)
	if err != nil || !utf8.Valid(raw) {
		return nil, errMalformed
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return nil, errMalformed
	}
	in := map[string]string{}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok {
			return nil, errMalformed
		}
		if _, duplicate := in[name]; duplicate {
			return nil, errMalformed
		}
		token, err := d.Token()
		value, ok := token.(string)
		if err != nil || !ok || strings.ContainsRune(value, 0) {
			return nil, errMalformed
		}
		in[name] = value
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') {
		return nil, errMalformed
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errMalformed
	}
	return in, nil
}

func fields(in map[string]string, names ...string) bool {
	if len(in) != len(names) {
		return false
	}
	for _, name := range names {
		if _, ok := in[name]; !ok {
			return false
		}
	}
	return true
}

func (a API) execute(ctx context.Context, session Session, path string, in map[string]string) (any, error) {
	workspace := in["workspaceID"]
	recipient := Subject{Issuer: in["recipientIssuer"], ID: in["recipientID"]}
	target := hosted.Target{WorkspaceID: workspace, TicketID: in["ticketID"]}
	switch path {
	case "/api/runners/list", "/api/runners/approve", "/api/runners/revoke", "/api/runners/offer", "/api/runners/review", "/api/runners/save":
		if a.Runners == nil {
			return nil, hosted.ErrDenied
		}
		return a.Runners.control(ctx, session, path, in)
	case "/api/tickets/checklists":
		if !fields(in, "workspaceID", "ticketID", "before") {
			return nil, errMalformed
		}
		var before int64
		if in["before"] != "" {
			v, err := strconv.ParseInt(in["before"], 10, 64)
			if err != nil || v <= 0 || strconv.FormatInt(v, 10) != in["before"] {
				return nil, errMalformed
			}
			before = v
		}
		return a.Store.Checklists(ctx, session, target, before)
	case "/api/ownership/review", "/api/ownership/offer", "/api/ownership/accept", "/api/ownership/decline", "/api/ownership/cancel":
		return a.Store.ownership(ctx, session, path, in)
	case "/api/account/export":
		limit, err := strconv.Atoi(in["limit"])
		if !fields(in, "workspaceID", "afterChannelID", "afterMessageID", "limit") ||
			(in["afterChannelID"] == "") != (in["afterMessageID"] == "") ||
			err != nil || strconv.Itoa(limit) != in["limit"] || limit < 1 || limit > maxContributions {
			return nil, errMalformed
		}
		return a.Store.Contributions(ctx, session, workspace, in["afterChannelID"], in["afterMessageID"], limit)
	case "/api/workspaces/usage":
		// Invitation screens need only a snapshot, never the plan or invoices.
		if fields(in, "workspaceID", "scope") && in["scope"] == "seats" {
			usage, err := a.Store.Usage(ctx, session, workspace)
			if err != nil {
				return nil, err
			}
			available := usage.SeatLimit == nil || usage.ActiveSeats < int64(*usage.SeatLimit)
			return map[string]bool{"seatAvailable": available}, nil
		}
		if !fields(in, "workspaceID") {
			return nil, errMalformed
		}
		return a.Store.Usage(ctx, session, workspace)
	case "/api/workspaces/list":
		if !fields(in) {
			return nil, errMalformed
		}
		entries, err := a.Store.Workspaces(ctx, session)
		return map[string][]Workspace{"workspaces": entries}, err
	case "/api/workspaces/create":
		if !fields(in, "name") {
			return nil, errMalformed
		}
		id, err := a.Store.CreateWorkspace(ctx, session, in["name"])
		return map[string]string{"workspaceID": id}, err
	case "/api/invite-requests/create":
		if !fields(in, "workspaceID") || !validUUID.MatchString(workspace) {
			return nil, errMalformed
		}
		return a.Store.RequestInvite(ctx, session, workspace)
	case "/api/invite-requests/read", "/api/invite-requests/revoke":
		if !fields(in, "workspaceID", "code") || !validUUID.MatchString(workspace) || !validRequestCode(in["code"]) {
			return nil, errMalformed
		}
		if path == "/api/invite-requests/read" {
			return a.Store.ReadRequest(ctx, session, workspace, in["code"])
		}
		return nil, a.Store.RevokeRequest(ctx, session, workspace, in["code"])
	case "/api/invite-requests/confirm":
		role := hosted.Role(in["role"])
		if !fields(in, "workspaceID", "code", "confirmation", "role") || !validUUID.MatchString(workspace) || !validRequestCode(in["code"]) || !validUUID.MatchString(in["confirmation"]) || (role != hosted.Member && role != hosted.Viewer) {
			return nil, errMalformed
		}
		id, err := a.Store.ConfirmRequest(ctx, session, workspace, in["code"], in["confirmation"], role)
		return map[string]string{"inviteID": id}, err
	case "/api/invites/create":
		if !fields(in, "workspaceID", "recipientIssuer", "recipientID", "role") {
			return nil, errMalformed
		}
		id, err := a.Store.Invite(ctx, session, workspace, recipient, hosted.Role(in["role"]))
		return map[string]string{"inviteID": id}, err
	case "/api/invites/read", "/api/invites/accept", "/api/invites/revoke":
		if !fields(in, "workspaceID", "inviteID") {
			return nil, errMalformed
		}
		if path == "/api/invites/read" {
			return a.Store.PreviewInvite(ctx, session, workspace, in["inviteID"])
		}
		if path == "/api/invites/accept" {
			return nil, a.Store.AcceptInvite(ctx, session, workspace, in["inviteID"])
		}
		return nil, a.Store.RevokeInvite(ctx, session, workspace, in["inviteID"])
	case "/api/members/name":
		if !fields(in, "workspaceID", "name", "expectedName") || !validMemberName(in["name"]) || !validMemberName(in["expectedName"]) {
			return nil, errMalformed
		}
		return a.Store.SetMemberName(ctx, session, workspace, in["expectedName"], in["name"])
	case "/api/members/remove":
		if !fields(in, "workspaceID", "recipientIssuer", "recipientID") {
			return nil, errMalformed
		}
		return nil, a.Store.RemoveMember(ctx, session, workspace, recipient)
	case "/api/direct/open":
		if !fields(in, "workspaceID", "memberID") || !validUUID.MatchString(in["memberID"]) {
			return nil, errMalformed
		}
		return a.Store.OpenDirect(ctx, session, workspace, in["memberID"])
	case "/api/direct/send":
		if !fields(in, "workspaceID", "conversationID", "body") || !validUUID.MatchString(in["conversationID"]) || !validMessageBody(in["body"]) {
			return nil, errMalformed
		}
		return a.Store.SendDirect(ctx, session, workspace, in["conversationID"], in["body"])
	case "/api/direct/messages", "/api/direct/list":
		limit, err := strconv.Atoi(in["limit"])
		if err != nil || strconv.Itoa(limit) != in["limit"] || !validDirectPage(in["after"], limit) {
			return nil, errMalformed
		}
		if path == "/api/direct/list" {
			if !fields(in, "workspaceID", "after", "limit") {
				return nil, errMalformed
			}
			pairs, err := a.Store.DirectList(ctx, session, workspace, in["after"], limit)
			return map[string]any{"conversations": pairs}, err
		}
		if !fields(in, "workspaceID", "conversationID", "after", "limit") || !validUUID.MatchString(in["conversationID"]) {
			return nil, errMalformed
		}
		messages, err := a.Store.DirectMessages(ctx, session, workspace, in["conversationID"], in["after"], limit)
		return map[string]any{"messages": messages}, err
	case "/api/channels/create":
		if !fields(in, "workspaceID", "name") {
			return nil, errMalformed
		}
		channel, err := a.Store.CreateChannel(ctx, session, workspace, in["name"])
		return map[string]any{"channel": channel}, err
	case "/api/messages/create":
		if !fields(in, "workspaceID", "channelID", "parentID", "body") && !fields(in, "workspaceID", "channelID", "parentID", "body", "mentionIDs") {
			return nil, errMalformed
		}
		message, err := a.Store.postMessage(ctx, session, workspace, in["channelID"], in["parentID"], in["body"], in["mentionIDs"])
		return map[string]any{"message": message}, err
	case "/api/reactions/set":
		kind := in["reaction"]
		if !fields(in, "workspaceID", "channelID", "messageID", "reaction", "active") ||
			(kind != "like" && kind != "celebrate" && kind != "eyes") || (in["active"] != "true" && in["active"] != "false") {
			return nil, errMalformed
		}
		return nil, a.Store.setReaction(ctx, session, workspace, in["channelID"], in["messageID"], kind, in["active"] == "true")
	case "/api/reactions/list", "/api/members/directory", "/api/tickets/activity", "/api/members/list", "/api/channels/list", "/api/messages/list", "/api/tickets/list":
		limit, err := strconv.Atoi(in["limit"])
		if err != nil || strconv.Itoa(limit) != in["limit"] || limit < 1 || limit > 100 {
			return nil, errMalformed
		}
		if path == "/api/reactions/list" {
			if !fields(in, "workspaceID", "channelID", "after", "limit") {
				return nil, errMalformed
			}
			groups, err := a.Store.reactions(ctx, session, workspace, in["channelID"], in["after"], limit)
			return map[string]any{"reactions": groups}, err
		}
		if path == "/api/tickets/activity" {
			if !fields(in, "workspaceID", "ticketID", "after", "limit") {
				return nil, errMalformed
			}
			var after int64
			if in["after"] != "" {
				after, err = strconv.ParseInt(in["after"], 10, 64)
				if err != nil || after <= 0 || strconv.FormatInt(after, 10) != in["after"] {
					return nil, errMalformed
				}
			}
			return a.Store.Activity(ctx, session, target, after, limit)
		}
		if path == "/api/tickets/list" && fields(in, "workspaceID", "channelID", "after", "limit") {
			links, err := a.Store.ChannelTickets(ctx, session, workspace, in["channelID"], in["after"], limit)
			return map[string]any{"tickets": links}, err
		}
		if path == "/api/messages/list" && fields(in, "workspaceID", "after", "limit", "scope") && in["scope"] == "mentions" {
			items, err := a.Store.Mentions(ctx, session, workspace, in["after"], limit)
			return map[string]any{"messages": items}, err
		}
		if path != "/api/messages/list" {
			if !fields(in, "workspaceID", "after", "limit") {
				return nil, errMalformed
			}
			if path == "/api/members/list" || path == "/api/members/directory" {
				if in["after"] != "" && !validUUID.MatchString(in["after"]) {
					return nil, errMalformed
				}
				members, err := a.Store.members(ctx, session, workspace, in["after"], limit, path == "/api/members/list")
				return map[string]any{"members": members}, err
			}
			if path == "/api/tickets/list" {
				tickets, err := a.Store.Tickets(ctx, session, workspace, in["after"], limit)
				return map[string]any{"tickets": tickets}, err
			}
			channels, err := a.Store.Channels(ctx, session, workspace, in["after"], limit)
			return map[string]any{"channels": channels}, err
		}
		if !fields(in, "workspaceID", "channelID", "after", "limit") {
			return nil, errMalformed
		}
		messages, err := a.Store.Messages(ctx, session, workspace, in["channelID"], in["after"], limit)
		return map[string]any{"messages": messages}, err
	case "/api/tickets/from-message":
		if !fields(in, "workspaceID", "channelID", "messageID", "body") || !validLinkedBody(in["body"]) {
			return nil, errMalformed
		}
		ticket, err := a.Store.TicketFromMessage(ctx, session, workspace, in["channelID"], in["messageID"], in["body"])
		return map[string]any{"ticket": ticket}, err
	case "/api/tickets/source":
		if !fields(in, "workspaceID", "ticketID") {
			return nil, errMalformed
		}
		return a.Store.TicketSource(ctx, session, target)
	case "/api/tickets/create":
		if !fields(in, "workspaceID", "ticketID", "body") || len(in["body"]) < 1 || len(in["body"]) > 32768 {
			return nil, errMalformed
		}
		return nil, a.Store.Create(ctx, session, target, in["body"])
	case "/api/tickets/triage":
		v := Triage{Status: in["status"], Priority: in["priority"], AssigneeID: in["assigneeID"]}
		if !fields(in, "workspaceID", "ticketID", "status", "priority", "assigneeID", "version") || !v.valid() || !validUUID.MatchString(in["version"]) {
			return nil, errMalformed
		}
		return a.Store.Triage(ctx, session, target, v, in["version"])
	case "/api/tickets/edit":
		if !fields(in, "workspaceID", "ticketID", "body", "version") || len(in["body"]) < 1 || len(in["body"]) > 32768 || !validUUID.MatchString(in["version"]) {
			return nil, errMalformed
		}
		return a.Store.Edit(ctx, session, target, in["body"], in["version"])
	case "/api/tickets/read":
		if !fields(in, "workspaceID", "ticketID") {
			return nil, errMalformed
		}
		return a.Store.Read(ctx, session, target)
	default:
		return nil, errMalformed
	}
}
