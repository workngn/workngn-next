package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/workngn/workngn-next/internal/publish"
)

const linkedPath = `{"path":"web/layout.css"}`

func linkedCodexFixture(t *testing.T) *codexTest {
	t.Helper()
	f := editFixture(t)
	f.server.Close()
	f.app.desktop = true
	f.app.handoffKey = sha256.Sum256([]byte(fileKey))
	server := httptest.NewUnstartedServer(nil)
	server.Config.Handler = f.app.handler(server.Listener.Addr().String())
	server.Start()
	t.Cleanup(server.Close)
	f.server = server
	workspaceRequest(t, f.app, reviewPath, createLinked(t, f.app), 200)
	return f
}

func TestLinkedCodexSelection(t *testing.T) {
	f := linkedCodexFixture(t)
	f.call(t, "", second+"edit", linkedPath, 403)
	f.call(t, fileKey, second+"edit", linkedPath, 403)
	f.call(t, f.owner, second+"edit", `{"path":".env"}`, 400)
	workspaceRequest(t, f.app, "/items/WNG-1", `{"status":"done"}`, 200)
	f.call(t, f.owner, second+"edit", linkedPath, 409)
	workspaceRequest(t, f.app, "/items/WNG-1", `{"status":"backlog"}`, 200)
	workspaceRequest(t, f.app, "/items/WNG-1", `{"title":"Changed"}`, 200)
	f.call(t, f.owner, second+"edit", linkedPath, 409)
	workspaceRequest(t, f.app, "/items/WNG-1", `{"title":"Fix wrapping"}`, 200)
	f.call(t, f.owner, "tickets", createBody, 200)
	f.call(t, f.owner, "tickets/WNG-3/edit", linkedPath, 409)
	selected := f.call(t, f.owner, second+"edit", linkedPath, 200).Tickets[1]
	if !selected.Edit || selected.Provider != "codex" || selected.Status != "backlog" || selected.Path != "web/layout.css" || selected.Base == "" || selected.Blob == "" {
		t.Fatal("missing selected source")
	}
	if _, err := os.Stat(filepath.Join(f.app.codex.cli.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("file selection dispatched a turn")
	}
	f.call(t, f.owner, second+"edit", linkedPath, 409)
	f.call(t, f.owner, second+"run", "{}", 409)
	f.call(t, "", second+"preview", "{}", 403)
}

func TestLinkedCodexRevisionShare(t *testing.T) {
	f := linkedCodexFixture(t)
	a := f.app
	f.call(t, f.owner, second+"edit", linkedPath, 200)
	run := func(ep string, index int) ticket {
		t.Helper()
		p := f.call(t, f.owner, ep+"preview", "{}", 200)
		result := f.call(t, f.owner, ep+"run", `{"approval":"`+p.Approval+`","approved":true}`, 200).Tickets[index]
		if result.Status != "review" || result.Patch == "" {
			t.Fatal("expected source review")
		}
		return result
	}
	original := run(second, 1)
	f.call(t, f.owner, second+"revise", reviewInput(original, feedback), 200)
	const latest = "tickets/WNG-3/"
	f.call(t, f.owner, second+"accept", reviewInput(original, ""), 409)
	f.call(t, f.owner, second+"revise", reviewInput(original, feedback), 409)
	f.call(t, f.owner, second+"share", "{}", 409)
	links := workspaceRequest(t, a, "", "", 200)["reviews"].([]any)
	if len(links) != 1 || links[0].(map[string]any)["ticketID"] != "WNG-3" || links[0].(map[string]any)["edit"] != true {
		t.Fatal("lost the latest review")
	}
	f.mode(t, "revision")
	proposal := run(latest, 2)
	f.call(t, f.owner, latest+"accept", reviewInput(original, ""), 409)
	f.call(t, f.owner, latest+"accept", reviewInput(proposal, ""), 200)
	if len(a.workspace.data.Messages) != 2 {
		t.Fatal("automatically shared")
	}
	r := publish.Receipt{Version: 1, TicketID: proposal.ID, Commit: proposal.Commit, Repository: "sample/source", Base: "main", Head: "workngn/" + proposal.ID + "-" + proposal.Commit, URL: "https://github.com/sample/source/pull/42", State: "open", UpdatedAt: time.Now().UTC()}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	root := a.root.Name()
	if err = os.WriteFile(filepath.Join(root, "publication-"+proposal.Commit+".json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	const summary = "Project ticket WNG-1 · Git review WNG-3 accepted locally. No merge or push."
	state := receiptRequest(t, a, "state", "", f.owner, 200)
	if !strings.Contains(state, r.URL) || !strings.Contains(state, summary) || !strings.Contains(state, "outline") {
		t.Fatal("incomplete owner disclosure")
	}
	checkHidden := func(raw string) {
		t.Helper()
		for _, private := range []string{proposal.Commit, original.Commit, "layout.css", "overflow-wrap", feedback, "sample/source", summary} {
			if strings.Contains(raw, private) {
				t.Fatal("private review disclosed")
			}
		}
	}
	for _, other := range []string{"", fileKey} {
		checkHidden(receiptRequest(t, a, "state", "", other, 200))
		checkHidden(receiptRequest(t, a, "workspace", "", other, 200))
	}
	workspaceRequest(t, a, reviewPath, strings.ReplaceAll(shareReviewBody, "WNG-2", "WNG-3"), 403)
	share := fmt.Sprintf(`{"approved":true,"summary":%q,"commit":%q,"patchDigest":%q}`, summary, proposal.Commit, patchHash(proposal.Patch))
	f.call(t, "", latest+"share", share, 403)
	f.call(t, fileKey, latest+"share", share, 403)
	for _, bad := range []string{strings.Replace(share, "true", "false", 1), strings.Replace(share, summary, "Merged", 1), strings.Replace(share, proposal.Commit, original.Commit, 1), strings.Replace(share, patchHash(proposal.Patch), patchHash(original.Patch), 1)} {
		f.call(t, f.owner, latest+"share", bad, 409)
	}
	workspaceRequest(t, a, "/items/WNG-1", `{"title":"New title"}`, 200)
	f.call(t, f.owner, latest+"share", share, 409)
	workspaceRequest(t, a, "/items/WNG-1", `{"title":"Fix wrapping"}`, 200)
	for range 2 {
		f.call(t, f.owner, latest+"share", share, 200)
	}
	f.server.Close()
	a.close()
	reopened, err := openApp(a.repo, root)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.close()
	saved := reopened.workspace.data
	if len(saved.Messages) != 3 || saved.Messages[2].Body != summary || saved.Messages[2].ParentID != "M-1" || saved.Items[0].Status != "backlog" || saved.Items[0].AssigneeID != "me" {
		t.Fatal("wrong restored thread or automatic status change")
	}
	reopened.receiptsOnly = true
	checkHidden(receiptRequest(t, reopened, "codex/unlock", `{"code":"`+reopened.newLaunch()+`"}`, f.owner, 200))
}
