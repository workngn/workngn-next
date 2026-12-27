package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func repository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "Initial", "--allow-empty"},
	} {
		if _, err := git(t.Context(), dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func launch(t *testing.T, binary, repo, data string) (string, func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	cmd := exec.CommandContext(ctx, binary, "-repo", repo, "-data", data, "-listen", "127.0.0.1:0")
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + cmd.Dir}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	stopped := false
	stop := func() {
		if !stopped {
			stopped = true
			_ = cmd.Process.Signal(os.Interrupt)
			if err := cmd.Wait(); err != nil {
				t.Error(err)
			}
			cancel()
		}
	}
	t.Cleanup(stop)
	line, err := bufio.NewReader(stderr).ReadString('\n')
	_, url, ok := strings.Cut(strings.TrimSpace(line), "Workngn is ready at ")
	if err != nil || !ok || !strings.HasPrefix(url, "http://127.0.0.1:") {
		t.Fatalf("startup failed: %s %v", line, err)
	}
	return strings.TrimSuffix(url, "/"), stop
}

// Start a real binary outside the source tree. The HTTP API and the embedded
// page must work without a development server or any provider account.
func TestBinaryWorkflow(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "workngn")
	if output, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, output)
	}
	repo, data := repository(t), t.TempDir()
	original, err := git(t.Context(), repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(repo, "unsaved.txt")
	if err := os.WriteFile(sentinel, []byte("local only"), 0600); err != nil {
		t.Fatal(err)
	}
	url, stop := launch(t, binary, repo, data)
	client := &http.Client{Timeout: 10 * time.Second}
	var workspaceID string
	request := func(path, body string) []ticket {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req, err := http.NewRequestWithContext(t.Context(), method, url+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", url)
		req.Header.Set("X-Workspace-ID", workspaceID)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatal(path, resp.Status)
		}
		if !strings.HasPrefix(path, "/api/") {
			return nil
		}
		var state struct {
			WorkspaceID string
			Project     project
			Providers   []struct{ ID string }
			Tickets     []ticket
		}
		if err := json.NewDecoder(resp.Body).Decode(&state); err != nil {
			t.Fatal(err)
		}
		workspaceID = state.WorkspaceID
		if workspaceID == "" || state.Project.Head != original || state.Project.Branch != "main" || len(state.Providers) != 3 || state.Tickets == nil {
			t.Fatal("bad project state", state.Project)
		}
		return state.Tickets
	}
	for _, path := range []string{"/", "/index.html", "/app.js", "/app.css"} {
		request(path, "")
	}
	if items := request("/api/state", ""); len(items) != 0 {
		t.Fatal("unexpected initial tickets")
	}
	created := request("/api/tickets", `{"title":"Review setup","description":"Document first use.","provider":"demo"}`)
	if len(created) != 1 || created[0].Status != "backlog" || created[0].ID != "WNG-1" {
		t.Fatal(created)
	}
	review := request("/api/tickets/WNG-1/run", "{}")[0]
	if review.Status != "review" || review.Base != original || review.Commit == original || review.Commit == "" || !strings.Contains(review.Patch, "+Document first use.") {
		t.Fatal(review)
	}
	accepted := request("/api/tickets/WNG-1/accept", `{"commit":"`+review.Commit+`"}`)[0]
	review.Status = "accepted"
	if accepted != review {
		t.Fatal("accepted change differs from review")
	}
	stop()
	url, _ = launch(t, binary, repo, data)
	items := request("/api/state", "")
	if len(items) != 1 || items[0] != accepted {
		t.Fatal("lost accepted ticket after restart")
	}
	if got, err := os.ReadFile(sentinel); err != nil || string(got) != "local only" {
		t.Fatal("changed local edits")
	}
	if status, err := git(t.Context(), repo, "status", "--porcelain"); err != nil || status != "?? unsaved.txt" {
		t.Fatal("changed checkout", status, err)
	}
	t.Log("WNG-1 went from Backlog to Review to Accepted. Restart retained the exact patch and commit. HEAD and the uncommitted file are unchanged.")
}
