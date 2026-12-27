package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const handoffPath = "/items/WNG-1/handoff"

func TestPersonalHandoff(t *testing.T) {
	a := checklistFixture(t)
	workspaceRequest(t, a, "/agents/A-1", `{"provider":"claude"}`, 200)
	call := func(body string, status int) map[string]any { return workspaceRequest(t, a, handoffPath, body, status) }
	preview := call(`{"action":"preview","messageIDs":["M-2"]}`, 200)
	prompt := preview["prompt"].(string)
	if preview["workspaceID"] != a.workspaceID || !strings.Contains(prompt, "Is there a ramp?") || !strings.Contains(prompt, "Reference only") || strings.Contains(prompt, "Not selected") || strings.Contains(prompt, "Choose a venue") {
		t.Fatal("incorrect disclosure")
	}
	answer := "<script>inert</script>\n$(exit 1)"
	submit := fmt.Sprintf(`{"action":"submit","messageIDs":["M-2"],"digest":"%s","text":%q}`, preview["digest"], answer)
	state := call(submit, 200)
	call(submit, 409)
	result := state["handoffs"].([]any)[0].(map[string]any)
	if result["prompt"] != prompt || result["text"] != answer || result["status"] != "review" || len(state["messages"].([]any)) != 4 {
		t.Fatal("invalid first draft")
	}
	decision := func(action string, r map[string]any) string {
		return fmt.Sprintf(`{"action":"%s","resultID":"%s","textDigest":"%x"}`, action, r["id"], sha256.Sum256([]byte(r["text"].(string))))
	}
	call(decision("share", result), 409)
	revision := fmt.Sprintf(`"feedback":"Make it shorter","previousID":"%s"`, result["id"])
	preview = call(`{"action":"preview",`+revision+`}`, 200)
	var fields map[string]any
	if json.Unmarshal([]byte(preview["prompt"].(string)), &fields) != nil || fields["previousResult"] != answer || fields["feedback"] != "Make it shorter" {
		t.Fatal("revision context")
	}
	state = call(fmt.Sprintf(`{"action":"submit","digest":"%s","text":"Ask about access",%s}`, preview["digest"], revision), 200)
	call(decision("accept", result), 409)
	latest := state["handoffs"].([]any)[1].(map[string]any)
	call(strings.Replace(decision("accept", latest), "textDigest\":\"", "textDigest\":\"0", 1), 409)
	state = call(decision("accept", latest), 200)
	if len(state["messages"].([]any)) != 4 {
		t.Fatal("implicit share")
	}
	call(decision("accept", latest), 409)
	data := a.root.Name()
	reopen := func() {
		a.close()
		var err error
		a, err = openApp("", data)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(a.close)
	}
	reopen()
	state = call(decision("share", latest), 200)
	call(decision("share", latest), 409)
	reply := state["messages"].([]any)[4].(map[string]any)
	if reply["parentID"] != "M-1" || reply["authorID"] != "me" || reply["body"] != "External answer · WNG-1 · User supplied, unverified\n\nAsk about access" {
		t.Fatal("bad attribution")
	}
	reopen()
	state = workspaceRequest(t, a, "", "", 200)
	if state["handoffs"].([]any)[1].(map[string]any)["status"] != "shared" {
		t.Fatal("lost history")
	}
	a.close()
	file := filepath.Join(data, "personal.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(raw), "Ask about access", "Changed", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if b, err := openApp("", data); err == nil {
		b.close()
		t.Fatal("corrupt history accepted")
	}
}

func TestPersonalHandoffScope(t *testing.T) {
	a := checklistFixture(t)
	a.workspace.data.TaskResults = []taskResult{{ID: "private", ItemID: "WNG-1", Status: "review", Text: "unshared text", CreatedAt: time.Now()}}
	call := func(body string, status int) map[string]any { return workspaceRequest(t, a, handoffPath, body, status) }
	for _, bad := range []string{
		`{"action":"preview","messageIDs":["M-4"]}`,
		`{"action":"preview","messageIDs":["M-1","M-1"]}`,
		`{"action":"preview","feedback":"unexpected"}`,
		`{"action":"preview","provider":"claude"}`,
	} {
		call(bad, 400)
	}
	call(`{"action":"preview","previousID":"private","feedback":"revise"}`, 409)
	preview := call(`{"action":"preview"}`, 200)
	submit := func(text string) string {
		raw, err := json.Marshal(map[string]any{"action": "submit", "text": text, "digest": preview["digest"]})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	for _, text := range []string{"", "  ", "\x00", "bad\u202e", strings.Repeat("x", 15001)} {
		call(submit(text), 400)
	}
	call(strings.Replace(submit("answer"), "{", `{"messageIDs":["M-2"],`, 1), 409)
	workspaceRequest(t, a, "/agents/A-1", `{"instructions":"Updated"}`, 200)
	call(submit("answer"), 409)
	preview = call(`{"action":"preview"}`, 200)
	workspaceRequest(t, a, "/items/WNG-1", `{"assigneeID":"me"}`, 200)
	call(submit("answer"), 409)
	preview = call(`{"action":"preview"}`, 200)
	data := a.root.Name()
	a.close()
	var err error
	a, err = openApp("", data)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	call(submit("answer"), 409)
	preview = call(`{"action":"preview"}`, 200)
	state := call(submit("answer"), 200)
	raw, _ := json.Marshal([]any{preview, state})
	if strings.Contains(string(raw), "unshared text") {
		t.Fatal("disclosed private result")
	}
	result := state["handoffs"].([]any)[0].(map[string]any)
	workspaceRequest(t, a, "/items/WNG-1", `{"status":"done"}`, 200)
	call(fmt.Sprintf(`{"action":"accept","resultID":"%s","textDigest":"%x"}`, result["id"], sha256.Sum256([]byte("answer"))), 409)
	call(`{"action":"preview"}`, 409)
}
