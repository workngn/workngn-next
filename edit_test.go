package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const layout = ".ticket { min-width: 480px; }\n"
const editBody = `{"title":"Fix ticket layout","description":"Read this once.","provider":"codex","path":"web/layout.css"}`

func editFixture(t *testing.T) *codexTest {
	t.Helper()
	f := withFixture(t)
	path := filepath.Join(f.app.repo, "web/layout.css")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(layout), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := git(t.Context(), f.app.repo, "add", "web/layout.css"); err != nil {
		t.Fatal(err)
	}
	advance(t, f)
	if err := os.WriteFile(path, []byte("unsaved local change"), 0600); err != nil {
		t.Fatal(err)
	}
	f.mode(t, "edit")
	f.call(t, f.owner, "codex/unlock", `{"code":"`+f.code+`"}`, 200)
	f.call(t, "", "tickets", editBody, 403)
	f.call(t, f.owner, "tickets", strings.Replace(editBody, "codex", "demo", 1), 400)
	f.call(t, f.owner, "tickets", strings.Replace(editBody, "web/layout.css", ".env", 1), 400)
	f.call(t, f.owner, "tickets", editBody, 200)
	return f
}

func advance(t *testing.T, f *codexTest) {
	t.Helper()
	if _, err := git(t.Context(), f.app.repo, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-qm", "layout"); err != nil {
		t.Fatal(err)
	}
}

func checkPrivateEdit(t *testing.T, f *codexTest, status string) {
	t.Helper()
	res, err := f.server.Client().Do(f.request(t, "", "state", ""))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var data struct{ Tickets []map[string]any }
	if err := json.NewDecoder(res.Body).Decode(&data); err != nil || len(data.Tickets) != 1 {
		t.Fatal("missing locked ticket", err)
	}
	row := data.Tickets[0]
	if len(row) != 3 || row["id"] != "WNG-1" || row["status"] != status || row["edit"] != true {
		t.Fatal("exposed locked source ticket")
	}
	saved, err := f.app.root.ReadFile("state.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"min-width", "overflow-wrap", "diff --git", "unsaved local change"} {
		if strings.Contains(string(saved), part) {
			t.Fatal("source or patch persisted")
		}
	}
}

func TestEditLifecycle(t *testing.T) {
	f := editFixture(t)
	checkPrivateEdit(t, f, "backlog")
	f.call(t, "", first+"preview", "{}", 403)
	p := f.call(t, f.owner, first+"preview", "{}", 200)
	src := p.Source
	want, _ := json.Marshal(struct{ TicketID, Title, Description, Path, Base, Blob, Content string }{"WNG-1", "Fix ticket layout", "Read this once.", "web/layout.css", p.Base, src.Blob, layout})
	if p.Prompt != string(want) || src.Content != layout || src.Base != p.Base || src.Path != "web/layout.css" || src.Blob == "" {
		t.Fatal("prompt and committed source do not match")
	}
	consent := `{"approval":"` + p.Approval + `","approved":true}`
	f.call(t, "", first+"run", consent, 403)
	review := f.call(t, f.owner, first+"run", consent, 200).Tickets[0]
	if !review.Edit || review.Status != "review" || review.Base != p.Base || review.Blob != src.Blob || !strings.Contains(review.Patch, "overflow-wrap") || !strings.Contains(review.Patch, "480px") || strings.Contains(review.Patch, "unsaved") {
		t.Fatal("wrong source diff")
	}
	checkPrivateEdit(t, f, "review")
	accept := fmt.Sprintf(`{"commit":"%s","patchDigest":"%x"}`, review.Commit, sha256.Sum256([]byte(review.Patch)))
	f.call(t, "", first+"accept", accept, 403)
	f.call(t, f.owner, first+"accept", `{"commit":"`+review.Commit+`"}`, 409)
	f.call(t, f.owner, first+"accept", `{"commit":"`+review.Commit+`","patchDigest":"different"}`, 409)
	f.call(t, f.owner, first+"accept", accept, 200)
	checkPrivateEdit(t, f, "accepted")
	f.server.Close()
	f.app.close()
	a, err := openApp(f.app.repo, f.app.root.Name())
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	for _, owner := range []bool{false, true} {
		raw, err := json.Marshal(a.snapshot(t.Context(), project{}, owner))
		if err != nil {
			t.Fatal(err)
		}
		var state response
		if err := json.Unmarshal(raw, &state); err != nil {
			t.Fatal(err)
		}
		ticket := state.Tickets[0]
		if ticket.Status != "accepted" || (owner && ticket.Patch != review.Patch) || (!owner && ticket.Patch != "") {
			t.Fatal("wrong history after restart")
		}
	}
}

func TestEditCancel(t *testing.T) {
	f := editFixture(t)
	exerciseCancel(t, f, "edit")
	checkPrivateEdit(t, f, "review")
}

func TestEditRevisionChanged(t *testing.T) {
	f := editFixture(t)
	consent := f.preview(t)
	advance(t, f)
	f.call(t, f.owner, first+"run", consent, 409)
	f.call(t, f.owner, first+"preview", "{}", 409)
	if _, err := os.Stat(filepath.Join(f.app.codex.cli.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("sent stale source")
	}
}

func TestUnavailableEdit(t *testing.T) {
	f := editFixture(t)
	f.call(t, f.owner, "tickets", newCodex, 200)
	f.app.mu.Lock()
	f.app.tickets[0].Status = "review"
	f.app.tickets[0].Commit = strings.Repeat("1", 40)
	f.app.mu.Unlock()
	rows := f.call(t, f.owner, "state", "", 200).Tickets
	if len(rows) != 2 || rows[0].Patch != "" || !strings.Contains(rows[0].Log, "verify") || rows[1].Title == "" {
		t.Fatal("unavailable diff blocked other tickets")
	}
	f.call(t, f.owner, first+"accept", `{"commit":"`+rows[0].Commit+`"}`, 409)
}
