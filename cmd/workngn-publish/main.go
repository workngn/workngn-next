// Command workngn-publish reviews an accepted local change for GitHub.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"unicode"

	"github.com/workngn/workngn-next/internal/publish"
)

func main() {
	// runner.Verify consults PATH. Use the system Git for local verification.
	if os.Setenv("PATH", "/usr/bin:/bin") != nil {
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	action := "preview"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		action, args = args[0], args[1:]
	}
	flags := flag.NewFlagSet("workngn-publish", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: workngn-publish [preview|draft|refresh|status] [flags]")
		fmt.Fprintln(os.Stderr, "Stop Workngn first. Only status is offline. Draft requires interactive approval.")
		flags.PrintDefaults()
	}
	var o publish.Owner
	flags.StringVar(&o.Checkout, "repo", "", "absolute checkout path")
	flags.StringVar(&o.Data, "data", "", "absolute private folder containing state.json")
	flags.StringVar(&o.TicketID, "ticket", "", "accepted brief or source edit ticket ID")
	flags.StringVar(&o.Commit, "commit", "", "full accepted commit SHA")
	flags.StringVar(&o.Repository, "repository", "", "GitHub owner/repository")
	flags.StringVar(&o.Base, "base", "", "GitHub base branch")
	flags.StringVar(&o.Git, "git", "", "absolute trusted Git executable")
	flags.StringVar(&o.GH, "gh", "", "absolute trusted GitHub CLI executable")
	flags.StringVar(&o.GHConfigDir, "gh-config", "", "absolute private GitHub CLI configuration folder")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected argument")
	}
	var receipt publish.Receipt
	var err error
	switch action {
	case "preview":
		var p publish.Preview
		p, err = o.Preview(ctx)
		if err != nil {
			return err
		}
		return display(os.Stdout, p)
	case "draft":
		tty, e := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if e != nil {
			return errors.New("draft requires the owner's interactive terminal")
		}
		defer tty.Close()
		receipt, err = o.Draft(ctx, func(ctx context.Context, p publish.Preview) bool {
			return confirm(ctx, tty, tty, p, rand.Text()[:10])
		})
	case "refresh":
		receipt, err = o.Refresh(ctx)
	case "status":
		receipt, err = o.Status(ctx)
	default:
		return errors.New("choose preview, draft, refresh or status")
	}
	if receipt.URL != "" {
		printReceipt(os.Stdout, receipt)
	}
	return err
}

func display(w io.Writer, p publish.Preview) error {
	// Writing untrusted terminal escapes can hide the request being approved.
	for _, text := range []string{p.Path, p.Metadata, p.Content, p.Patch} {
		for _, r := range text {
			if r != '\n' && r != '\t' && (!unicode.IsPrint(r) || unicode.Is(unicode.Cf, r)) {
				return errors.New("the review contains unsafe terminal characters. Cannot approve it here")
			}
		}
	}
	ending := "ends in a newline"
	if !strings.HasSuffix(p.Content, "\n") {
		ending = "no final newline"
	}
	_, err := fmt.Fprintf(w, `GitHub destination  https://github.com/%s (%s)
Base                %s at %s
New branch          %s
Accepted commit     %s
Draft title         %s
Draft body          %s

Publishing shares the full file and commit below, including ticket ID,
timestamps and timezone. Anyone can read a public repository. The branch
can remain visible if draft creation fails. Nothing is merged or released.

Commit metadata
%s
Resulting file      %s (%d bytes, %s)
%s
Exact diff
%s`, p.Repository, p.Visibility, p.Base, p.BaseSHA, p.Head, p.Commit, p.Title, p.Body,
		p.Metadata, p.Path, len(p.Content), ending, p.Content, p.Patch)
	if err == nil && p.ExistingURL != "" {
		_, err = fmt.Fprintln(w, "Matching draft", p.ExistingURL)
	}
	return err
}

func confirm(ctx context.Context, in io.Reader, out io.Writer, p publish.Preview, challenge string) bool {
	if display(out, p) != nil || ctx.Err() != nil {
		return false
	}
	expected := "PUBLISH " + challenge
	if _, err := fmt.Fprintf(out, "\nType %s within two minutes to publish. Anything else cancels.\n> ", expected); err != nil {
		return false
	}
	ready := make(chan bool, 1)
	go func() {
		line, err := bufio.NewReader(io.LimitReader(in, 64)).ReadString('\n')
		ready <- err == nil && line == expected+"\n"
	}()
	select {
	case <-ctx.Done():
		return false
	case ok := <-ready:
		return ok && ctx.Err() == nil
	}
}

func printReceipt(w io.Writer, r publish.Receipt) {
	fmt.Fprintln(w, r.URL, r.State)
	fmt.Fprintln(w, "Head", r.Commit)
	if r.MergeCommit != "" {
		fmt.Fprintln(w, "Merge commit", r.MergeCommit)
	}
	c := r.Checks
	if !c.Known {
		fmt.Fprintln(w, "Checks unavailable. Use refresh to check GitHub.")
	} else if c.Passed+c.Pending+c.Failed+c.Other == 0 {
		fmt.Fprintln(w, "No checks reported.")
	} else {
		fmt.Fprintf(w, "Checks  %d passed, %d pending, %d failed, %d other\n", c.Passed, c.Pending, c.Failed, c.Other)
	}
	fmt.Fprintln(w, "Snapshot", r.UpdatedAt.UTC().Format("2006-01-02 15:04:05 UTC"))
}
