package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run the independent publisher against an open app's actual private data.
// Only file transport and a simulated GitHub API are available to the CLI.
func TestWhileOpenCommand(t *testing.T) {
	// Match the Mac helper's canonical, private checkout data directory.
	base := fileFixture(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base.close()
	a := fileApp(t, base.repo, filepath.Join(dir, "data"))
	if post(a, "/api/tickets", createBody).Code != 200 {
		t.Fatal("create ticket")
	}
	writeEdit(t, prepareCopy(t, a), "body { color: gold; }\n")
	review := fileCall(t, a, "review", 200)
	tool := filepath.Join(dir, "workngn-publish")
	if err := exec.CommandContext(t.Context(), "go", "build", "-o", tool, "./cmd/workngn-publish").Run(); err != nil {
		t.Fatal(err)
	}
	systemGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "config")
	if err := os.Mkdir(config, 0700); err != nil {
		t.Fatal(err)
	}
	script := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\nset -eu\n"+body), 0700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	// Reuse the local checkout as a read-only source for the fixture base.
	transport := script("fixture-git", `for arg; do [ "$arg" != push ] || exit 11; done
export GIT_ALLOW_PROTOCOL=file
exec "`+systemGit+`" -c "url.file://`+a.repo+`.insteadOf=https://github.com/org/project.git" "$@"`)
	gh := script("fixture-gh", `case "$5 $6" in
 "GET repos/org/project") echo '{"full_name":"org/project","visibility":"private","private":true,"permissions":{"push":true}}';;
 "GET repos/org/project/pulls?"*) echo '[]';;
 *) exit 10;;
esac`)
	project, err := describe(t.Context(), a.repo)
	if err != nil {
		t.Fatal(err)
	}
	runPreview := func(success bool) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), tool, "preview", "-while-open", "-repo", a.repo, "-data", a.root.Name(), "-ticket", "WNG-1", "-commit", review["commit"], "-repository", "org/project", "-base", project.Branch, "-git", transport, "-gh", gh, "-gh-config", config)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir}
		output, err := cmd.Output()
		if !success {
			if err == nil || len(output) != 0 {
				t.Fatal("unaccepted edit disclosed")
			}
			return
		}
		text := string(output)
		if err != nil || !strings.Contains(text, review["patch"]) || !strings.Contains(text, review["commit"]) || !strings.Contains(text, "Read-only") || strings.Contains(text, "PUBLISH ") || strings.Contains(text, "Draft a task") {
			t.Fatal("incomplete or unsafe live preview", err)
		}
	}
	runPreview(false)
	fileRequest(t, a, fileEndpoint, fileKey, fileDecision(review), 200)
	runPreview(true)
	hiddenFile(t, a)
	if post(a, "/api/tickets", createBody).Code != 200 {
		t.Fatal("app could not save after preview")
	}
	if _, err := os.Lstat(filepath.Join(a.root.Name(), "publication-"+review["commit"]+".json")); !os.IsNotExist(err) {
		t.Fatal("preview wrote a receipt")
	}
}
