package publish

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"syscall"
	"time"
	"unicode"
)

// A session never accepts approval from an HTTP request. The launcher and
// child communicate over a one-use socket, with no workspace keys or GitHub
// credentials in the protocol, arguments, output or inherited environment.
type sessionStart struct {
	Owner Owner
	Stamp [32]byte
}
type offer struct {
	Nonce   string
	Preview Preview
	Expires time.Time
}
type decision struct {
	Approved bool
	Digest   [32]byte
}

func (p offer) digest() [32]byte {
	raw, _ := json.Marshal(p)
	return sha256.Sum256(raw)
}

func send(w io.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil || len(data) > 16<<20 {
		return errStore
	}
	if err = binary.Write(w, binary.BigEndian, uint32(len(data))); err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func receive(r io.Reader, limit uint32, value any) error {
	var size uint32
	if err := binary.Read(r, binary.BigEndian, &size); err != nil || size == 0 || size > limit {
		return errStore
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(r, data); err != nil {
		return errStore
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(value) != nil || dec.Decode(new(any)) != io.EOF {
		return errStore
	}
	return nil
}

func printable(p Preview) bool {
	fields := []string{p.Metadata, p.Content, p.Patch, p.Title, p.Body, p.Path}
	for _, f := range p.Files {
		fields = append(fields, f.Path, f.Content)
	}
	for _, s := range fields {
		for _, r := range s {
			if r != '\n' && r != '\t' && (!unicode.IsPrint(r) || unicode.Is(unicode.Cf, r)) {
				return false
			}
		}
	}
	return true
}

// serveSession performs exactly one review. EOF before the final result
// cancels the operation. An uncertain outcome must be reviewed from scratch.
func serveSession(ctx context.Context, conn net.Conn, trust func(Owner) bool) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	var start sessionStart
	if receive(conn, 32<<10, &start) != nil || !trust(start.Owner) {
		return errStore
	}
	// Watch the private channel from the first lookup onward. Closing the
	// app aborts pending Git and GitHub subprocesses even before disclosure.
	answer := make(chan decision, 1)
	go func() {
		defer cancel()
		var d decision
		if receive(conn, 1024, &d) != nil {
			return
		}
		answer <- d
		var extra [1]byte
		_, _ = conn.Read(extra[:])
	}()
	c, err := start.Owner.capture(ctx, true)
	if err != nil {
		return err
	}
	defer c.close()
	if c.stamp != start.Stamp {
		return errStore
	}
	p, err := c.Publisher.run(ctx, c.accepted, nil, c.recheck)
	if err != nil || p.Coordinated || !sha256Hex(p.Scope) || !printable(p) {
		return errStore
	}
	review := offer{rand.Text(), p, time.Now().UTC().Add(2 * time.Minute)}
	approved, done := context.WithDeadline(ctx, review.Expires)
	defer done()
	if conn.SetDeadline(review.Expires) != nil || send(conn, review) != nil {
		return errApproval
	}
	select {
	case <-approved.Done():
		return errApproval
	case decision := <-answer:
		if !decision.Approved || decision.Digest != review.digest() {
			return errApproval
		}
	}
	if c.recheck(approved) != nil {
		return errStore
	}
	result, err := c.Publisher.run(approved, c.accepted, &Approval{Approved: true, Scope: p.Scope, desktop: &p}, c.recheck)
	if err != nil {
		return err
	}
	if err = c.recheck(approved); err != nil {
		return errRecording
	}
	// Only the app may save. The child cannot submit an arbitrary receipt.
	return send(conn, result.ExistingURL)
}

var macGH = regexp.MustCompile("^/(opt/homebrew|usr/local)/Cellar/gh/2[.][0-9]+[.][0-9]+(_[0-9]+)?/bin/gh$")

func trustedDesktop(o Owner) bool {
	if o.Git != "/usr/bin/git" || !macGH.MatchString(o.GH) {
		return false
	}
	for _, name := range []string{o.Git, o.GH, o.GHConfigDir} {
		path, err := filepath.EvalSymlinks(name)
		if err != nil || path != name {
			return false
		}
	}
	info, err := os.Lstat(o.GH)
	return err == nil && trustedExecutable(info)
}

func trustedExecutable(info os.FileInfo) bool {
	uid := int(info.Sys().(*syscall.Stat_t).Uid)
	return (uid == 0 || uid == os.Geteuid()) && info.Mode().IsRegular() && info.Mode().Perm()&0022 == 0 && info.Mode().Perm()&0111 != 0
}

// DesktopDraft is internal to the trusted Mac owner workflow. Native code
// must independently validate the selected CLI signature and show every field
// in the preview before returning an explicit decision.
func (o Owner) DesktopDraft(ctx context.Context, dir *os.File, state os.FileInfo, confirm func(context.Context, Preview) bool) (Receipt, error) {
	if !TrustedWorkspace() {
		return Receipt{}, errConfig
	}
	exe, err := os.Executable()
	if err != nil || filepath.Base(exe) != "workngn" || filepath.Base(filepath.Dir(exe)) != "Helpers" || filepath.Base(filepath.Dir(filepath.Dir(exe))) != "Contents" || !trustedDesktop(o) {
		return Receipt{}, errConfig
	}
	helper := filepath.Join(filepath.Dir(exe), "workngn-publish")
	canonical, err := filepath.EvalSymlinks(helper)
	if err != nil || canonical != helper || inside(o.Checkout, helper) {
		return Receipt{}, errConfig
	}
	info, err := os.Lstat(helper)
	if err != nil || !trustedExecutable(info) {
		return Receipt{}, errConfig
	}
	return o.session(ctx, dir, state, confirm, exec.Command(helper, "desktop-session"))
}

func (o Owner) session(ctx context.Context, dir *os.File, state os.FileInfo, confirm func(context.Context, Preview) bool, cmd *exec.Cmd) (Receipt, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	if confirm == nil || state == nil || dir == nil || exclusive(dir) != nil {
		return Receipt{}, errStore
	}
	info, err := dir.Stat()
	if err != nil || !same(o.Data, info) || !same(filepath.Join(o.Data, "state.json"), state) {
		return Receipt{}, errStore
	}
	c, err := o.capture(ctx, false)
	if err != nil {
		return Receipt{}, err
	}
	defer c.close()
	if !os.SameFile(c.state, state) || CheckPublisher(c.root) != nil {
		return Receipt{}, errStore
	}
	// Do not leak either endpoint to a concurrent Git subprocess.
	syscall.ForkLock.RLock()
	descriptors, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err == nil {
		for _, fd := range descriptors {
			syscall.CloseOnExec(fd)
		}
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return Receipt{}, errStore
	}
	a, b := os.NewFile(uintptr(descriptors[0]), "review"), os.NewFile(uintptr(descriptors[1]), "publisher")
	defer b.Close()
	conn, err := net.FileConn(a)
	a.Close()
	if err != nil {
		return Receipt{}, errStore
	}
	defer conn.Close()
	cmd.ExtraFiles = []*os.File{b}
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.Dir = "/"
	if cmd.Start() != nil {
		return Receipt{}, errStore
	}
	b.Close()
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait(); close(exited) }()
	defer func() {
		conn.Close()
		select {
		case <-exited:
		case <-time.After(2 * time.Second):
			cmd.Process.Kill()
			<-exited
		}
	}()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if send(conn, sessionStart{c.Owner, c.stamp}) != nil {
		return Receipt{}, errStore
	}
	var review offer
	if receive(conn, 16<<20, &review) != nil {
		return Receipt{}, errStore
	}
	p := review.Preview
	if review.Nonce == "" || !review.Expires.After(time.Now()) || p.Coordinated || !sha256Hex(p.Scope) || p.Repository != c.Repository || p.Base != c.Base || p.BaseSHA != c.accepted.Base || p.Commit != c.Commit || p.Head != "workngn/"+c.TicketID+"-"+c.Commit || p.Patch != c.accepted.Patch || !printable(p) || review.Expires.After(time.Now().Add(2*time.Minute)) || c.recheck(ctx) != nil {
		return Receipt{}, errStore
	}
	approved, done := context.WithDeadline(ctx, review.Expires)
	defer done()
	digest := review.digest()
	p.Scope = ""
	response := make(chan bool, 1)
	go func() { response <- confirm(approved, p) }()
	select {
	case <-approved.Done():
		return Receipt{}, errApproval
	case <-exited:
		return Receipt{}, errApproval
	case ok := <-response:
		if !ok {
			return Receipt{}, errApproval
		}
	}
	if c.recheck(approved) != nil || send(conn, decision{true, digest}) != nil {
		return Receipt{}, errApproval
	}
	var url string
	if receive(conn, 2048, &url) != nil {
		return Receipt{}, errDelivery
	}
	select {
	case err := <-exited:
		if err != nil {
			return Receipt{}, errDelivery
		}
	case <-ctx.Done():
		return Receipt{}, errDelivery
	}
	receipt := Receipt{Version: 1, TicketID: o.TicketID, Commit: o.Commit, Repository: c.Repository, Base: c.Base, Head: p.Head, URL: url, State: "draft", UpdatedAt: time.Now().UTC()}
	l := locked{c.snapshot}
	if !l.matches(receipt) || p.ExistingURL != "" && p.ExistingURL != url {
		return Receipt{}, errDelivery
	}
	if c.recheck(ctx) != nil || l.save(receipt) != nil {
		return receipt, errRecording
	}
	return receipt, nil
}
