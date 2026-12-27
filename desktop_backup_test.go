package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

var backupTest = flag.String("desktop-backup-test", "", "absolute path to the native backup test executable")

func TestDesktopBackup(t *testing.T) {
	fixture := checklistFixture(t)
	call := func(body string) map[string]any { return workspaceRequest(t, fixture, toolPath, body, 200) }
	preview := call(`{"action":"preview","messageIDs":["M-1","M-2"]}`)
	call(`{"action":"approve","approved":true,"approval":"` + preview["approval"].(string) + `"}`)
	id := fixture.workspace.data.Checklists[0].ID
	call(`{"action":"accept","approved":true,"resultID":"` + id + `"}`)
	call(`{"action":"share","approved":true,"resultID":"` + id + `"}`)
	raw, err := fixture.root.ReadFile("personal.json")
	var counts bytes.Buffer
	if err != nil || backupStatus(bytes.NewReader(raw), &counts) != 0 || counts.String() != "{\"messages\":5,\"tickets\":1,\"decisions\":1}\n" {
		t.Fatal("valid workspace rejected", err)
	}
	for _, bad := range [][]byte{nil, []byte("{}"), append(bytes.Clone(raw), raw...), bytes.Replace(raw, []byte(`"repo":""`), []byte(`"repo":"checkout"`), 1), bytes.Replace(raw, []byte(`"version":1`), []byte(`"version":1,"unexpected":"private"`), 1), bytes.Replace(raw, []byte("Choose a venue"), []byte("different"), 1)} {
		counts.Reset()
		if backupStatus(bytes.NewReader(bad), &counts) != 1 || counts.Len() != 0 {
			t.Fatal("accepted invalid snapshot")
		}
	}
	busy := fixture.workspace.data
	busy.TaskResults = []taskResult{{ID: "running", ItemID: "WNG-1", Status: "running", CreatedAt: time.Now()}}
	running, err := json.Marshal(workspaceFile{1, "", busy})
	if err != nil || backupStatus(bytes.NewReader(running), &counts) != 2 || counts.Len() != 0 {
		t.Fatal("running task not detected")
	}
	if *backupTest == "" {
		return
	}
	if !filepath.IsAbs(*backupTest) || !filepath.IsAbs(*desktopHelper) {
		t.Fatal("absolute test helper paths required")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	personal := filepath.Join(home, "Library", "Application Support", "workngn-next", "personal")
	if err := os.MkdirAll(personal, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(personal, "personal.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "running.json"), running, 0600); err != nil {
		t.Fatal(err)
	}
	live, err := openApp("", personal)
	if err != nil {
		t.Fatal(err)
	}
	defer live.close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, *backupTest, *desktopHelper, home)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "CFFIXED_USER_HOME=" + home, "PATH=/usr/bin:/bin", "TMPDIR=" + home + "/"}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("native checks failed: %v %s", err, output)
	}
	// Reopen a separate copy without any provider or Git configuration.
	restored, err := openApp("", filepath.Join(home, "restored"))
	if err != nil {
		t.Fatal(err)
	}
	defer restored.close()
	if !reflect.DeepEqual(restored.workspace.data, live.workspace.data) {
		t.Fatal("backup lost decisions, replies or ticket links")
	}
}
