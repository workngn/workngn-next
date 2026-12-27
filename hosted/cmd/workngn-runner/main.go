// Command workngn-runner is an outbound checklist client for workngn-stage.
// It never invokes Git, opens project files, or accepts arbitrary work.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/workngn/workngn-next/hosted/internal/runnerplan"
)

var (
	stage       = regexp.MustCompile(`^https://stage-[a-z2-7]{26}\.localhost:[1-9][0-9]{0,4}/team/$`)
	workspaceID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	slug        = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)
	reference   = regexp.MustCompile(`^[a-f0-9]{20}$`)
	denied      = errors.New("enrollment stopped")
)

type checkout struct {
	root string
	dirs [2]os.FileInfo
}

// Only normal checkouts directly owned by this user. Follow no .git
// indirection. Inspect file metadata only, never local Git configuration.
func inspect(root string) (checkout, bool) {
	c := checkout{root: root}
	if os.Geteuid() == 0 {
		return c, false
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil || canonical != root {
		return c, false
	}
	for i, path := range []string{root, filepath.Join(root, ".git")} {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
			return c, false
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != uint32(os.Geteuid()) {
			return c, false
		}
		c.dirs[i] = info
	}
	for _, name := range []string{"HEAD", "objects", "refs"} {
		info, err := os.Lstat(filepath.Join(root, ".git", name))
		if err != nil || (name == "HEAD" && (!info.Mode().IsRegular() || info.Size() == 0)) || (name != "HEAD" && !info.IsDir()) {
			return c, false
		}
	}
	return c, true
}
func (c checkout) current() bool {
	now, ok := inspect(c.root)
	return ok && os.SameFile(now.dirs[0], c.dirs[0]) && os.SameFile(now.dirs[1], c.dirs[1])
}

type options struct{ url, fingerprint, workspace, project string }

func (o options) valid() bool {
	_, err := hex.DecodeString(o.fingerprint)
	return stage.MatchString(o.url) && len(o.fingerprint) == 64 && err == nil && workspaceID.MatchString(o.workspace) && slug.MatchString(o.project)
}

func (o options) connect(ctx context.Context, reader io.Reader) (*http.Response, error) {
	if !o.valid() {
		return nil, denied
	}
	endpoint, _ := url.Parse(o.url)
	host := endpoint.Hostname()
	dialer := net.Dialer{Timeout: 3 * time.Second}
	transport := &http.Transport{
		DisableKeepAlives: true, DisableCompression: true,
		TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 5 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != endpoint.Host {
				return nil, denied
			}
			return dialer.DialContext(ctx, "tcp4", "127.0.0.1:"+endpoint.Port())
		},
		TLSClientConfig: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS13,
			// Trust exactly the terminal-pinned self-signed certificate. Verify
			// its hostname, dates and server purpose before sending any body.
			InsecureSkipVerify: true, VerifyConnection: func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) != 1 {
					return denied
				}
				leaf := cs.PeerCertificates[0]
				hash := sha256.Sum256(leaf.Raw)
				if !strings.EqualFold(hex.EncodeToString(hash[:]), o.fingerprint) {
					return denied
				}
				roots := x509.NewCertPool()
				roots.AddCert(leaf)
				_, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: host})
				return err
			}},
	}
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return denied }}

	req, err := http.NewRequestWithContext(ctx, "POST", "https://"+endpoint.Host+"/stage/runner", reader)
	if err != nil {
		return nil, denied
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Workngn-Runner", "2")
	return client.Do(req)
}

func (o options) watch(ctx context.Context, project checkout, out io.Writer, commands <-chan string) error {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Minute)
	defer cancel()
	if !project.current() {
		return denied
	}
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	frames := json.NewEncoder(writer)
	go func() {
		if frames.Encode(map[string]string{"workspaceID": o.workspace, "project": o.project}) != nil {
			cancel()
		}
	}()
	res, err := o.connect(ctx, reader)
	if err != nil {
		return denied
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/x-ndjson" {
		return denied
	}
	type update struct {
		Task                                    *runnerplan.Offer
		WorkspaceID, Project, Reference, Status string
		Until                                   time.Time
	}
	events := make(chan update)
	go func() {
		defer close(events)
		scan := bufio.NewScanner(res.Body)
		scan.Buffer(make([]byte, 4096), 512<<10)
		for scan.Scan() {
			var event update
			if json.Unmarshal(scan.Bytes(), &event) != nil {
				return
			}
			select {
			case events <- event:
			case <-ctx.Done():
				return
			}
		}
	}()
	check := time.NewTicker(500 * time.Millisecond)
	defer check.Stop()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	var ref, last string
	task := localTask{send: frames, out: out}
	for {
		select {
		case <-ctx.Done():
			return denied
		case line := <-commands:
			if !project.current() || task.decide(line) != nil {
				return denied
			}
		case <-deadline.C:
			return denied
		case <-check.C:
			if !project.current() {
				return denied
			}
		case event, ok := <-events:
			if !ok || event.WorkspaceID != o.workspace || event.Project != o.project || !reference.MatchString(event.Reference) ||
				(ref != "" && ref != event.Reference) || !project.current() {
				return denied
			}
			if event.Status == "ended" {
				return nil
			}
			if !event.Until.After(time.Now()) {
				return denied
			}
			deadline.Reset(min(5*time.Second, time.Until(event.Until)))
			if event.Task != nil {
				if event.Task.Status == "offered" && task.state == "" {
					fmt.Fprintln(out, "Workspace", o.workspace, "Project", o.project, "Connection", event.Reference)
				}
				if event.Status != "enrolled" || task.update(*event.Task) != nil {
					return denied
				}
			}
			if last == event.Status && last != "" {
				continue
			}
			switch {
			case last == "" && event.Status == "pending":
				ref = event.Reference
				fmt.Fprintln(out, "Comparison reference", ref)
				fmt.Fprintln(out, "Ask the workspace owner to open", strings.TrimSuffix(o.url, "team/")+"runners/")
			case last == "pending" && event.Status == "enrolled":
				fmt.Fprintln(out, "Enrolled. An offline checklist requires separate approval.")
			default:
				return denied
			}
			last = event.Status
		}
	}
}

func run(o options, in io.Reader, out io.Writer) error {
	if !o.valid() {
		return denied
	}
	root, err := os.Getwd()
	if err != nil {
		return denied
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return denied
	}
	c, ok := inspect(root)
	if !ok {
		return denied
	}

	fmt.Fprintln(out, "Enroll this Git root to receive one ticket for review. No source access or providers.")
	fmt.Fprintln(out, "Server", o.url, "Certificate SHA-256", o.fingerprint)
	fmt.Fprintln(out, "Send workspace", o.workspace, "and project", o.project)
	fmt.Fprintln(out, "If you own this checkout and verified the stage terminal, type enroll", o.project)
	scanner := bufio.NewScanner(in)
	if !scanner.Scan() || scanner.Text() != "enroll "+o.project {
		return denied
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	fmt.Fprintln(out, "Press Return to disconnect.")
	commands := make(chan string)
	go func() {
		defer cancel()
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				return
			}
			select {
			case commands <- line:
			case <-ctx.Done():
				return
			}
		}
	}()
	err = o.watch(ctx, c, out, commands)
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func main() {
	var o options
	flag.StringVar(&o.url, "stage", "", "exact HTTPS team URL from the local stage")
	flag.StringVar(&o.fingerprint, "fingerprint", "", "stage certificate SHA-256")
	flag.StringVar(&o.workspace, "workspace", "", "workspace ID from People")
	flag.StringVar(&o.project, "project", "", "public project slug")
	flag.Parse()
	if flag.NArg() != 0 || run(o, os.Stdin, os.Stdout) != nil {
		fmt.Fprintln(os.Stderr, "Disconnected. Check ownership of this Git root, stage details and approvals.")
		os.Exit(1)
	}
	fmt.Println("Enrollment ended.")
}
