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
		fmt.Fprintln(os.Stderr, "Stop Workngn first unless using preview -while-open. Only status is offline. Draft requires interactive approval.")
		flags.PrintDefaults()
	}
	whileOpen := flags.Bool("while-open", false, "preview a saved decision while Workngn stays open (read only)")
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
	if *whileOpen && action != "preview" {
		return errors.New("use -while-open only with preview")
	}
	var receipt publish.Receipt
	var err error
	switch action {
	case "preview":
		var p publish.Preview
		if *whileOpen {
			p, err = o.PreviewWhileOpen(ctx)
			if err != nil {
				return fmt.Errorf("preview unavailable. Check the saved decision and destination, then retry when the workspace is stable: %w", err)
			}
			if !p.Coordinated {
				if err := writeFull(os.Stdout, "Read-only snapshot. Close the workspace and review again before publishing.\n"); err != nil {
					return err
				}
			}
		} else {
			p, err = o.Preview(ctx)
		}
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
	files := p.Files
	if files == nil {
		files = []publish.PublishedFile{{Path: p.Path, Content: p.Content}}
	}
	fields := []string{p.Metadata, p.Patch, p.Body, p.Title}
	for _, file := range files {
		fields = append(fields, file.Path, file.Content)
	}
	for _, text := range fields {
		for _, r := range text {
			if r != '\n' && r != '\t' && (!unicode.IsPrint(r) || unicode.Is(unicode.Cf, r)) {
				return errors.New("the review contains unsafe terminal characters. Cannot approve it here")
			}
		}
	}
	warning := `Publishing shares each changed file in full and the commit below,
including the ticket ID, timestamps and timezone. Manual edits list every
selected path, even unchanged files. Anyone can read a public repository.
The branch can stay visible if creating the draft fails. Nothing is merged.`
	var output strings.Builder
	if p.Coordinated {
		fmt.Fprintln(&output, "Read-only coordinated Codex preview. Draft creation is disabled.")
		warning = `These branch and draft details are hypothetical. Nothing was uploaded.
The commit names every selected file, including unchanged context.
Context already exists at the destination base. Anyone can read a public repository.`
	}
	fmt.Fprintf(&output, `GitHub destination  https://github.com/%s (%s)
Base                %s at %s
New branch          %s
Accepted commit     %s
Draft title         %s
Draft body          %s

%s

Commit metadata
%s`, p.Repository, p.Visibility, p.Base, p.BaseSHA, p.Head, p.Commit, p.Title, p.Body, warning, p.Metadata)
	for _, file := range files {
		ending := "ends in a newline"
		if !strings.HasSuffix(file.Content, "\n") {
			ending = "no final newline"
		}
		label := "Resulting file"
		if p.Coordinated {
			label = "Changed file"
			if file.Unchanged {
				label = "Unchanged context"
			}
		}
		fmt.Fprintf(&output, "\n%-20s%s (%d bytes, %s)\n%s\n", label, file.Path, len(file.Content), ending, file.Content)
	}
	fmt.Fprintf(&output, "\nExact diff\n%s", p.Patch)
	if p.ExistingURL != "" {
		fmt.Fprintln(&output, "Matching draft", p.ExistingURL)
	}
	return writeFull(w, output.String())
}

func writeFull(w io.Writer, text string) error {
	n, err := io.WriteString(w, text)
	if err == nil && n != len(text) {
		return io.ErrShortWrite
	}
	return err
}

func confirm(ctx context.Context, in io.Reader, out io.Writer, p publish.Preview, challenge string) bool {
	if p.Coordinated || display(out, p) != nil || ctx.Err() != nil {
		return false
	}
	expected := "PUBLISH " + challenge
	if err := writeFull(out, "\nType "+expected+" within two minutes to publish. Anything else cancels.\n> "); err != nil {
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
