package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const readPath = "/channels/C-1/read"

func TestChannelRead(t *testing.T) {
	dir := t.TempDir()
	a, err := openApp("", dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	workspaceRequest(t, a, "/projects", `{"name":"Project"}`, 200)
	workspaceRequest(t, a, "/channels", `{"name":"Design","projectID":"P-1"}`, 200)
	workspaceRequest(t, a, "/messages", `{"channelID":"C-1","body":"Earlier"}`, 200)
	workspaceRequest(t, a, "/messages", `{"channelID":"C-2","body":"Other channel"}`, 200)
	workspaceRequest(t, a, "/messages", `{"channelID":"C-1","parentID":"M-1","body":"Reply"}`, 200)
	workspaceRequest(t, a, readPath, `{"through":"M-2"}`, 409)
	workspaceRequest(t, a, readPath, `{"through":"M-99"}`, 409)
	state := workspaceRequest(t, a, readPath, `{"through":"M-1"}`, 200)
	cursors := state["readThrough"].(map[string]any)
	if cursors["C-1"] != "M-1" || cursors["C-2"] != "" {
		t.Fatal("newer reply or unrelated channel marked")
	}
	workspaceRequest(t, a, readPath, `{"through":"M-3"}`, 200)
	workspaceRequest(t, a, readPath, `{"through":"M-1"}`, 409)
	workspaceRequest(t, a, readPath, `{"through":"M-3"}`, 200)
	path := filepath.Join(dir, "personal.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]any
	if json.Unmarshal(raw, &file) != nil {
		t.Fatal("snapshot")
	}
	if backupStatus(bytes.NewReader(raw), &bytes.Buffer{}) != 0 {
		t.Fatal("restore rejected saved positions")
	}
	file["readThrough"] = map[string]string{"C-1": "M-2", "C-2": ""}
	bad, _ := json.Marshal(file)
	if _, err := decodeWorkspace(bad, ""); err == nil {
		t.Fatal("cross-channel marker")
	}
	delete(file, "readThrough")
	before, _ := json.Marshal(file)
	legacy := t.TempDir()
	oldPath := filepath.Join(legacy, "personal.json")
	if err = os.WriteFile(oldPath, before, 0600); err != nil {
		t.Fatal(err)
	}
	old, err := openApp("", legacy)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, _ := os.ReadFile(oldPath)
	if !bytes.Equal(snapshot, before) {
		t.Fatal("wrote old data on open")
	}
	workspaceRequest(t, old, "/messages", `{"channelID":"C-1","parentID":"M-1","body":"First new reply"}`, 200)
	old.close()
	reopened, err := openApp("", legacy)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.close()
	state = workspaceRequest(t, reopened, "", "", 200)
	positions := state["readThrough"].(map[string]any)
	if positions["C-1"] != "M-3" || positions["C-2"] != "M-2" || len(state["messages"].([]any)) != 4 {
		t.Fatal("lost first new reply on legacy reopen")
	}
}

func TestChannelReadUnavailableInCheckout(t *testing.T) {
	a, err := openApp(repository(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	state := workspaceRequest(t, a, "/projects", `{"name":"Project"}`, 200)
	if state["readThrough"] != nil {
		t.Fatal("personal data in checkout")
	}
	if r := post(a, "/api/workspace"+readPath, `{"through":"M-1"}`); r.Code == 200 {
		t.Fatal("checkout accepted personal action")
	}
}
