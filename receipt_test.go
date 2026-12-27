package main

import (
	"crypto/rand"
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

func receiptRequest(t *testing.T, a *app, path, body, key string, code int) string {
	t.Helper()
	method := "GET"
	if body != "" {
		method = "POST"
	}
	req := httptest.NewRequest(method, "http://"+host+"/api/"+path, strings.NewReader(body))
	req.Header.Set("X-Workspace-ID", a.workspaceID)
	req.Header.Set("X-Workngn-Owner", key)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	a.handler(host).ServeHTTP(w, req)
	if w.Code != code {
		t.Fatalf("%s returned %d", path, w.Code)
	}
	return w.Body.String()
}

func TestReceiptSession(t *testing.T) {
	a, err := openApp(repository(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	a.receiptsOnly = true
	for _, path := range []string{"/api/tickets", "/api/tickets/WNG-1/run"} {
		body := "{}"
		if path == "/api/tickets" {
			body = createBody
		}
		if w := post(a, path, body); w.Code != 200 {
			t.Fatal(w.Code)
		}
	}
	item := a.tickets[0]
	if item.Status != "review" {
		t.Fatal("demo did not reach review")
	}
	owner := rand.Text() + rand.Text()
	launch := a.newLaunch()
	receiptRequest(t, a, "codex/unlock", `{"code":"`+launch+`"}`, owner, 200)
	receiptRequest(t, a, "codex/check", "{}", owner, 403)
	r := publish.Receipt{Version: 1, TicketID: item.ID, Commit: item.Commit, Repository: "sample/project", Base: "main", Head: "workngn/" + item.ID + "-" + item.Commit, URL: "https://github.com/sample/project/pull/12", State: "merged", MergeCommit: strings.Repeat("a", 40), UpdatedAt: time.Now().UTC()}
	file := filepath.Join(a.root.Name(), "publication-"+item.Commit+".json")
	save := func() {
		t.Helper()
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	save()
	if strings.Contains(receiptRequest(t, a, "state", "", owner, 200), r.URL) {
		t.Fatal("unaccepted review showed a receipt")
	}
	receiptRequest(t, a, "tickets/WNG-1/accept", `{"commit":"`+item.Commit+`"}`, "", 200)
	for _, key := range []string{"", rand.Text() + rand.Text()} {
		if strings.Contains(receiptRequest(t, a, "state", "", key, 200), "sample/project") {
			t.Fatal("receipt leaked to locked session")
		}
	}
	state := receiptRequest(t, a, "state", "", owner, 200)
	if !strings.Contains(state, r.URL) || !strings.Contains(state, r.MergeCommit) {
		t.Fatal("saved receipt missing")
	}
	data, err := os.ReadFile(filepath.Join(a.root.Name(), "state.json"))
	if err != nil || strings.Contains(string(data), "sample/project") {
		t.Fatal("receipt persisted in ticket data")
	}
	r.URL = "https://example.invalid/escape"
	save()
	state = receiptRequest(t, a, "state", "", owner, 200)
	if strings.Contains(state, "example.invalid") || !strings.Contains(state, `"receiptInvalid":true`) {
		t.Fatal("unsafe receipt")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(receiptRequest(t, a, "state", "", owner, 200), `"receiptInvalid"`) {
		t.Fatal("a missing receipt is normal")
	}
}

func TestReceiptSessionCannotUnlockCodex(t *testing.T) {
	// Create a real edit ticket using the simulated CLI, then reopen without it.
	f := editFixture(t)
	f.server.Close()
	f.app.close()
	a, err := openApp(f.app.repo, f.app.root.Name())
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	a.receiptsOnly = true
	owner := rand.Text() + rand.Text()
	state := receiptRequest(t, a, "codex/unlock", `{"code":"`+a.newLaunch()+`"}`, owner, 200)
	var visible struct {
		Tickets []map[string]any
		Codex   readiness
	}
	if err := json.Unmarshal([]byte(state), &visible); err != nil || len(visible.Tickets) != 1 {
		t.Fatal("missing locked ticket")
	}
	if visible.Codex.Unlocked || visible.Codex.Enabled {
		t.Fatal("receipts enabled Codex")
	}
	row := visible.Tickets[0]
	if len(row) != 3 || row["id"] != "WNG-1" || row["edit"] != true || row["status"] != "backlog" {
		t.Fatal("edit unlocked")
	}
	for _, path := range []string{"codex/check", first + "preview", first + "run", first + "cancel", first + "accept"} {
		receiptRequest(t, a, path, "{}", owner, 403)
	}
	receiptRequest(t, a, "tickets", editBody, owner, 400)
}

func TestEditReceiptNeedsSourceAccess(t *testing.T) {
	f := editFixture(t)
	p := f.call(t, f.owner, first+"preview", "{}", 200)
	result := f.call(t, f.owner, first+"run", `{"approval":"`+p.Approval+`","approved":true}`, 200).Tickets[0]
	body := fmt.Sprintf(`{"commit":"%s","patchDigest":"%x"}`, result.Commit, sha256.Sum256([]byte(result.Patch)))
	f.call(t, f.owner, first+"accept", body, 200)
	r := publish.Receipt{
		Version: 1, TicketID: result.ID, Commit: result.Commit,
		Repository: "sample/source", Base: "main", Head: "workngn/" + result.ID + "-" + result.Commit,
		URL: "https://github.com/sample/source/pull/31", State: "open", UpdatedAt: time.Now().UTC(),
	}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	root := f.app.root.Name()
	if err := os.WriteFile(filepath.Join(root, "publication-"+result.Commit+".json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	checkPrivateEdit(t, f, "accepted")
	state := receiptRequest(t, f.app, "state", "", f.owner, 200)
	if !strings.Contains(state, r.URL) || !strings.Contains(state, "overflow-wrap") {
		t.Fatal("owner cannot see verified change with receipt")
	}
	f.server.Close()
	f.app.close()
	a, err := openApp(f.app.repo, root)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	a.receiptsOnly = true
	owner := rand.Text() + rand.Text()
	state = receiptRequest(t, a, "codex/unlock", `{"code":"`+a.newLaunch()+`"}`, owner, 200)
	for _, value := range []string{"sample/source", result.Commit, "overflow-wrap", "layout.css", "Fix ticket layout"} {
		if strings.Contains(state, value) {
			t.Fatal("edit exposed to receipts-only session")
		}
	}
}
