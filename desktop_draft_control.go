package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"github.com/workngn/workngn-next/internal/publish"
)

// The duplex launch socket belongs only to a signed native checkout. Other
// builds keep the original launch pipe, owner setup and HTTP surface.
func (a *app) startDraftControl(ctx context.Context, output *os.File) {
	conn, err := net.FileConn(output)
	if err != nil {
		return
	}
	if _, ok := conn.(*net.UnixConn); !ok {
		conn.Close()
		return
	}
	go draftControl(ctx, conn, publish.TrustedWorkspace, a.inspectDraft, a.desktopDraft)
}

type draftInvocation func(context.Context, string, draftSelection, func(context.Context, publish.Preview) bool) (publish.Receipt, error)
type draftStart struct {
	Inspect                                                           bool
	Key, WorkspaceID, TicketID, Commit, Repository, Base, GH, Profile string
}
type draftAnswer struct {
	Challenge, Digest string
	Approved          bool
}
type draftResponse struct {
	Eligible                   bool
	Challenge, Disclosure, URL string
}

func parseControl(raw []byte, target any) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return len(raw) > 1 && raw[0] == '{' && dec.Decode(target) == nil && dec.Decode(new(any)) == io.EOF
}

func draftControl(ctx context.Context, conn net.Conn, trusted func() bool, inspect func(string, draftSelection) bool, run draftInvocation) {
	defer conn.Close()
	if !trusted() {
		io.WriteString(conn, "offline\n")
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if _, err := io.WriteString(conn, "owner\n"); err != nil {
		return
	}
	messages := make(chan []byte)
	go func() {
		defer cancel()
		reader := bufio.NewReaderSize(conn, 32<<10)
		for {
			line, err := reader.ReadSlice('\n')
			if err != nil {
				return
			}
			select {
			case messages <- bytes.Clone(line):
			case <-ctx.Done():
				return
			}
		}
	}()
	enc := json.NewEncoder(conn)
	for {
		var start draftStart
		select {
		case <-ctx.Done():
			return
		case raw := <-messages:
			if !parseControl(raw, &start) || !trusted() {
				return
			}
		}
		selected := draftSelection{start.WorkspaceID, start.TicketID, start.Commit, start.Repository, start.Base, start.GH, start.Profile}
		if start.Inspect {
			if conn.SetWriteDeadline(time.Now().Add(5*time.Second)) != nil || enc.Encode(draftResponse{Eligible: inspect(start.Key, selected)}) != nil {
				return
			}
			continue
		}
		receipt, err := run(ctx, start.Key, selected, func(review context.Context, p publish.Preview) bool {
			if review.Err() != nil || p.Coordinated || p.Commit != start.Commit || p.Repository != start.Repository || p.Base != start.Base || !trusted() {
				return false
			}
			text, err := publish.Disclosure(p)
			if err != nil || len(text) > 4<<20 {
				return false
			}
			challenge := rand.Text()
			deadline, ok := review.Deadline()
			if !ok || conn.SetWriteDeadline(deadline) != nil || enc.Encode(draftResponse{Challenge: challenge, Disclosure: text}) != nil {
				return false
			}
			select {
			case <-review.Done():
				return false
			case raw := <-messages:
				var response draftAnswer
				return parseControl(raw, &response) && response.Approved && response.Challenge == challenge && response.Digest == fmt.Sprintf("%x", sha256.Sum256([]byte(text))) && trusted() && review.Err() == nil
			}
		})
		response := draftResponse{}
		if err == nil {
			response.URL = receipt.URL
		}
		if conn.SetWriteDeadline(time.Now().Add(5*time.Second)) != nil || enc.Encode(response) != nil {
			return
		}
	}
}
