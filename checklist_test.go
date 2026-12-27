package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const toolPath = "/items/WNG-1/checklist"

func checklistFixture(t *testing.T) *app {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	a, err := openApp("", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.close)
	workspaceRequest(t, a, "/projects", `{"name":"Book club"}`, 200)
	workspaceRequest(t, a, "/messages", `{"channelID":"C-1","body":"Choose a venue"}`, 200)
	workspaceRequest(t, a, "/messages", `{"channelID":"C-1","parentID":"M-1","body":"Is there a ramp?"}`, 200)
	workspaceRequest(t, a, "/messages", `{"channelID":"C-1","parentID":"M-1","body":"Not selected"}`, 200)
	workspaceRequest(t, a, "/messages", `{"channelID":"C-1","body":"Different thread"}`, 200)
	workspaceRequest(t, a, "/agents", `{"name":"Planner","provider":"codex","role":"Review","instructions":"Reference only"}`, 200)
	workspaceRequest(t, a, "/items", `{"projectID":"P-1","messageID":"M-2","title":"Library","assigneeID":"A-1"}`, 200)
	return a
}

func TestChecklist(t *testing.T) {
	a := checklistFixture(t)
	call := func(body string, want int) map[string]any { return workspaceRequest(t, a, toolPath, body, want) }
	preview := call(`{"action":"preview","messageIDs":["M-1","M-2"]}`, 200)
	raw, _ := json.Marshal(preview)
	if strings.Contains(string(raw), "Not selected") || !strings.Contains(string(raw), "Reference only") {
		t.Fatal("incorrect disclosure")
	}
	approval := preview["approval"].(string)
	run := `{"action":"approve","approved":true,"approval":"` + approval + `"}`
	state := call(run, 200)
	call(run, 409)
	if len(state["messages"].([]any)) != 4 || state["items"].([]any)[0].(map[string]any)["assigneeID"] != "A-1" {
		t.Fatal("implicit share or changed assignment")
	}
	result := state["checklists"].([]any)[0].(map[string]any)
	id := result["id"].(string)
	text := result["text"].(string)
	if !strings.Contains(text, "☐ Choose a venue") || !strings.Contains(text, "Open questions") || strings.Contains(text, "Not selected") || strings.Contains(text, "Reference only") {
		t.Fatal("incorrect checklist")
	}
	call(`{"action":"share","resultID":"`+id+`","approved":true}`, 409)
	second := call(`{"action":"preview","messageIDs":["M-2"],"note":"Ask by Friday","previousID":"`+id+`"}`, 200)
	state = call(`{"action":"approve","approved":true,"approval":"`+second["approval"].(string)+`"}`, 200)
	call(`{"action":"accept","resultID":"`+id+`","approved":true}`, 409)
	latest := state["checklists"].([]any)[1].(map[string]any)
	id = latest["id"].(string)
	call(`{"action":"accept","resultID":"`+id+`","approved":true}`, 200)
	data := a.root.Name()
	a.close()
	var err error
	a, err = openApp("", data)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	share := `{"action":"share","resultID":"` + id + `","approved":true}`
	state = call(share, 200)
	call(share, 409)
	reply := state["messages"].([]any)[4].(map[string]any)
	if reply["parentID"] != "M-1" || reply["authorID"] != "me" || !strings.Contains(reply["body"].(string), "Ask by Friday") {
		t.Fatal("wrong thread or text")
	}
	a.close()
	b, err := openApp("", data)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	if len(b.workspace.data.Checklists) != 2 || b.workspace.data.Checklists[1].ReplyID != "M-5" {
		t.Fatal("lost history")
	}
	content, err := os.ReadFile(filepath.Join(data, "personal.json"))
	if err != nil || strings.Contains(string(content), approval) {
		t.Fatal("approval persisted")
	}
}

func TestChecklistConsent(t *testing.T) {
	a := checklistFixture(t)
	for _, body := range []string{
		`{"action":"preview","messageIDs":[]}`,
		`{"action":"preview","messageIDs":["M-4"]}`,
		`{"action":"preview","messageIDs":["M-1","M-1"]}`,
	} {
		workspaceRequest(t, a, toolPath, body, 400)
	}
	for _, action := range []string{"expired", "cancel", "edited", "unapproved"} {
		p := workspaceRequest(t, a, toolPath, `{"action":"preview","messageIDs":["M-1"]}`, 200)
		approval := p["approval"].(string)
		switch action {
		case "expired":
			a.workspace.pending.expires = time.Now().Add(-time.Minute)
		case "cancel":
			workspaceRequest(t, a, toolPath, `{"action":"cancel","approval":"`+approval+`"}`, 200)
		case "edited":
			workspaceRequest(t, a, "/agents/A-1", `{"instructions":"Changed instructions"}`, 200)
		case "unapproved":
			workspaceRequest(t, a, toolPath, `{"action":"approve","approval":"`+approval+`"}`, 409)
		}
		workspaceRequest(t, a, toolPath, `{"action":"approve","approval":"`+approval+`","approved":true}`, 409)
	}
	if len(a.workspace.data.Checklists) != 0 {
		t.Fatal("unexpected generation")
	}
}
