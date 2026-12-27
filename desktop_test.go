package main

import (
	"bufio"
	"context"
	"flag"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var desktopHelper = flag.String("desktop-helper", "", "absolute path to a freshly built desktop helper for the lifecycle test")

func TestDesktopLifecycle(t *testing.T) {
	binary := *desktopHelper
	if binary == "" {
		binary = filepath.Join(t.TempDir(), "workngn-next")
		if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
			t.Fatalf("build failed: %v %s", err, out)
		}
	} else if !filepath.IsAbs(binary) {
		t.Fatal("desktop helper path must be absolute")
	}
	data := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	startDesktop := func() *exec.Cmd {
		cmd := exec.CommandContext(ctx, binary, "-desktop", "-listen", "127.0.0.1:0", "-data", data)
		cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=" + t.TempDir()}
		cmd.Dir = t.TempDir()
		return cmd
	}
	cmd := startDesktop()
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "http://127.0.0.1:") || !strings.HasSuffix(line, "/\n") {
		t.Fatal("missing desktop handshake", err)
	}
	address := strings.TrimSuffix(line, "\n")
	client := &http.Client{Timeout: 5 * time.Second}
	page, err := client.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(io.LimitReader(page.Body, 64<<10))
	page.Body.Close()
	if err != nil || page.StatusCode != 200 || !strings.Contains(string(body), "/workspace/workspace.js") {
		t.Fatal("missing personal workspace page")
	}
	response, err := client.Get(address + "api/workspace")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal("workspace unavailable")
	}
	if out, err := startDesktop().Output(); err == nil || string(out) != "busy\n" {
		t.Fatal("did not signal data lock")
	}
	if err := input.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal("stdin EOF did not shut down gracefully", err)
	}
	a, err := openApp("", data)
	if err != nil {
		t.Fatal("data lock not released", err)
	}
	a.close()
}
