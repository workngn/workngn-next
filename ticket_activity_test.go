package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func activityFixture(t *testing.T, data string) *app {
	t.Helper()
	a, err := openApp("", data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.close)
	workspaceRequest(t, a, "/projects", `{"name":"Workshop"}`, 200)
	workspaceRequest(t, a, "/agents", `{"name":"Robin","role":"Editor","provider":"codex","instructions":"Private instructions"}`, 200)
	workspaceRequest(t, a, "/messages", `{"channelID":"C-1","body":"Private conversation"}`, 200)
	workspaceRequest(t, a, "/items", `{"projectID":"P-1","messageID":"M-1","description":"Private path /example/local"}`, 200)
	return a
}

func TestTicketActivity(t *testing.T) {
	a := activityFixture(t, t.TempDir())
	state := workspaceRequest(t, a, "/items/WNG-1", `{"status":"in_progress","priority":"high","assigneeID":"A-1","description":"Updated privately"}`, 200)
	raw, err := json.Marshal(state["ticketActivity"])
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, `"WNG-1":`) || strings.Count(text, `"at":`) != 2 || strings.Count(text, `"created":true`) != 1 ||
		!strings.Contains(text, `"from":""`) || !strings.Contains(text, `"to":"A-1"`) {
		t.Fatal("missing activity")
	}
	for _, private := range []string{"Private", "instructions", "description", "/example", "Robin", "Updated"} {
		if strings.Contains(text, private) {
			t.Fatal("private activity")
		}
	}
}

func TestActivityLegacyAndRestore(t *testing.T) {
	data := t.TempDir()
	a := activityFixture(t, data)
	a.workspace.data.TicketActivity = nil
	legacy, err := json.Marshal(workspaceFile{1, "", a.workspace.data})
	if err != nil {
		t.Fatal(err)
	}
	a.close()
	path := filepath.Join(data, "personal.json")
	if err = os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	b, err := openApp("", data)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	if workspaceRequest(t, b, "", "", 200)["ticketActivity"] != nil {
		t.Fatal("invented past activity")
	}
	const item = "/items/WNG-1"
	workspaceRequest(t, b, item, `{"title":"New title","description":"New description","status":"backlog"}`, 200)
	if len(b.workspace.data.TicketActivity) != 0 {
		t.Fatal("recorded content or unchanged values")
	}
	workspaceRequest(t, b, item, `{"priority":"high","expectedPriority":"normal"}`, 200)
	workspaceRequest(t, b, item, `{"priority":"normal","expectedPriority":"normal"}`, 409)
	workspaceRequest(t, b, item, `{"priority":"invalid"}`, 400)
	history := b.workspace.data.TicketActivity["WNG-1"]
	if len(history) != 1 || history[0].Created || len(history[0].Changes) != 1 {
		t.Fatal("invalid migration")
	}
	first := history[0].Changes[0]
	if first.Field != "priority" || *first.From != "normal" || *first.To != "high" {
		t.Fatal("missing first observed change")
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("/example/local")) {
		t.Fatal("retained a previous description")
	}
	b.close()
	for _, dir := range []string{data, t.TempDir()} {
		if dir != data {
			if err = os.WriteFile(filepath.Join(dir, "personal.json"), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
		restored, err := openApp("", dir)
		if err != nil {
			t.Fatal(err)
		}
		saved := restored.workspace.data.TicketActivity["WNG-1"]
		restored.close()
		if len(saved) != 1 || !saved[0].At.Equal(history[0].At) || saved[0].Created {
			t.Fatal("history lost during reopen")
		}
	}
}

func TestActivityConcurrentSave(t *testing.T) {
	a := activityFixture(t, t.TempDir())
	before := a.workspace.data
	const item = "/api/workspace/items/WNG-1"
	results := make(chan int, 2)
	for _, next := range []string{"review", "done"} {
		go func() { results <- post(a, item, `{"expectedStatus":"backlog","status":"`+next+`"}`).Code }()
	}
	codes := map[int]int{}
	for range 2 {
		codes[<-results]++
	}
	if codes[200] != 1 || codes[409] != 1 || len(before.TicketActivity["WNG-1"]) != 1 {
		t.Fatal("did not isolate conflicting edits")
	}
	saved := a.workspace.data
	changes := saved.TicketActivity["WNG-1"]
	if len(changes) != 2 || *changes[1].Changes[0].To != saved.Items[0].Status {
		t.Fatal("activity disagrees with saved status")
	}
	// Replace the destination before a save. Neither the failed edit nor its
	// activity may overwrite the restored file or leak into the live snapshot.
	file := filepath.Join(a.root.Name(), "personal.json")
	original, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file+".copy", original, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(file+".copy", file); err != nil {
		t.Fatal(err)
	}
	revision := a.workspace.revision
	if post(a, item, `{"priority":"urgent"}`).Code != 409 {
		t.Fatal("accepted write after external restore")
	}
	raw, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(raw, original) || a.workspace.revision != revision || len(a.workspace.data.TicketActivity["WNG-1"]) != 2 || a.workspace.data.Items[0].Priority != "normal" {
		t.Fatal("failed write leaked")
	}
}

func TestActivityBackupValidation(t *testing.T) {
	a := activityFixture(t, t.TempDir())
	workspaceRequest(t, a, "/items/WNG-1", `{"assigneeID":"A-1","priority":"urgent"}`, 200)
	raw, err := a.root.ReadFile("personal.json")
	if err != nil || backupStatus(bytes.NewReader(raw), io.Discard) != 0 {
		t.Fatal("could not verify valid backup", err)
	}
	for _, pair := range [][2]string{
		{`"ticketActivity":{"WNG-1"`, `"ticketActivity":{"WNG-9"`},
		{`"field":"priority"`, `"field":"description"`},
		{`"field":"status"`, `"field":"assigneeID"`},
		{`"from":"normal"`, `"from":"private"`},
		{`"from":"normal"`, `"from":"urgent"`},
		{`"from":""`, `"from":"A-99"`},
		{`"to":"urgent"`, `"to":"low"`},
		{`"to":"normal"`, `"to":"high"`},
		{`"created":true`, `"created":false`},
		{`"created":true`, `"created":true,"text":"private"`},
	} {
		bad := bytes.Replace(raw, []byte(pair[0]), []byte(pair[1]), 1)
		if bytes.Equal(bad, raw) || backupStatus(bytes.NewReader(bad), io.Discard) != 1 {
			t.Fatal("invalid activity accepted", pair[0])
		}
	}
}

func TestLongActivityHistory(t *testing.T) {
	a := activityFixture(t, t.TempDir())
	data := a.workspace.data
	const n = 2000
	for i := range n {
		from, to := "normal", "high"
		if i%2 != 0 {
			from, to = to, from
		}
		data.TicketActivity["WNG-1"] = append(data.TicketActivity["WNG-1"], ticketEvent{At: time.Now().UTC(), Changes: []ticketChange{{Field: "priority", From: &from, To: &to}}})
	}
	if err := a.savePersonal(data); err != nil {
		t.Fatal(err)
	}
	workspaceRequest(t, a, "/items/WNG-1", `{"status":"done"}`, 200)
	raw, err := a.root.ReadFile("personal.json")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := decodeWorkspace(raw, "")
	if err != nil || len(saved.TicketActivity["WNG-1"]) != n+2 {
		t.Fatal("long history truncated", err)
	}
}
