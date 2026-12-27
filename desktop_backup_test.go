package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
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
	started := time.Now()
	cmd := exec.CommandContext(ctx, *backupTest, *desktopHelper, home)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "CFFIXED_USER_HOME=" + home, "PATH=/usr/bin:/bin", "TMPDIR=" + home + "/"}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("native checks failed: %v %s", err, output)
	} else {
		t.Log(string(output))
	}
	// Reopen a separate copy without any provider or Git configuration.
	restored, err := openApp("", filepath.Join(home, "Workngn-Restored-00000000-0000-4000-8000-000000000001"))
	if err != nil {
		t.Fatal(err)
	}
	defer restored.close()
	if !reflect.DeepEqual(restored.workspace.data, live.workspace.data) {
		t.Fatal("backup lost decisions, replies or ticket links")
	}
	t.Logf("personal backup, restore checks and reopen: %s", time.Since(started))
	workspaceRequest(t, restored, "/messages", `{"channelID":"C-1","body":"Only in restored workspace"}`, 200)
	original, err := live.root.ReadFile("personal.json")
	if err != nil || !bytes.Equal(original, raw) || restored.workspaceID == live.workspaceID {
		t.Fatal("restored edits affected live workspace", err)
	}
}

// Only disposable local files. Retain the old checkout, restore into its
// empty canonical path and check the same accepted changes and source reply.
func TestDesktopGitRestore(t *testing.T) {
	a := fileFixture(t)
	workspaceRequest(t, a, reviewPath, createLinked(t, a), 200)
	workspaceRequest(t, a, "/items/WNG-1", `{"status":"in_progress","assigneeID":""}`, 200)
	if post(a, "/api/tickets/WNG-2/run", "{}").Code != 200 {
		t.Fatal("offline run failed")
	}
	commit := a.tickets[1].Commit
	if post(a, "/api/tickets/WNG-2/accept", fmt.Sprintf(`{"commit":%q}`, commit)).Code != 200 {
		t.Fatal("accept failed")
	}
	workspaceRequest(t, a, reviewPath, shareReviewBody, 200)
	repo, data := a.repo, a.root.Name()
	a.close()
	dirty := filepath.Join(repo, "layout.css")
	writeEdit(t, dirty, "Pending local change")
	copyData := func(source, dest string) {
		t.Helper()
		for _, file := range []string{"state.json", "workspace.json"} {
			raw, err := os.ReadFile(filepath.Join(source, file))
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dest, file), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	backup := t.TempDir()
	copyData(data, backup)
	snapshot := filepath.Join(backup, "checkout")
	if err := os.CopyFS(snapshot, os.DirFS(repo)); err != nil {
		t.Fatal(err)
	}
	restoredData := t.TempDir()
	copyData(backup, restoredData)
	deny := func(repo string) {
		t.Helper()
		if b, err := openApp(repo, restoredData); err == nil {
			b.close()
			t.Fatal("accepted mismatched checkout")
		}
	}
	deny(snapshot)
	// An earlier history without the reviewed commit must also be refused.
	if err := os.Rename(repo, filepath.Join(t.TempDir(), "previous")); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(repo, os.DirFS(repository(t))); err != nil {
		t.Fatal(err)
	}
	deny(repo)
	if err := os.Rename(repo, filepath.Join(t.TempDir(), "unrelated")); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err := os.CopyFS(repo, os.DirFS(snapshot)); err != nil {
		t.Fatal(err)
	}
	b, err := openApp(repo, restoredData)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	checkShared(t, b)
	if b.workspaceID == a.workspaceID || b.tickets[1].Status != "accepted" || b.tickets[1].Commit != commit || b.tickets[1].Patch != a.tickets[1].Patch {
		t.Fatal("wrong restored ticket")
	}
	if change, err := os.ReadFile(dirty); err != nil || string(change) != "Pending local change" {
		t.Fatal("uncommitted change lost", err)
	}
	t.Logf("Git checkout restore, history validation and reopen: %s", time.Since(started))
}
