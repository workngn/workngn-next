// Command workngn-handoff lets an owner carry selected files to a separate tool.
// Workngn never launches that tool or manages its account.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/workngn/workngn-next/internal/runner"
)

func main() {
	if os.Setenv("PATH", "/usr/bin:/bin") != nil {
		os.Exit(1)
	}
	// Let stdout return a write error so a closed pipe gets retry guidance.
	signal.Ignore(syscall.SIGPIPE)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	if len(args) < 1 {
		return errors.New("choose prepare, review or accept")
	}
	flags := flag.NewFlagSet("workngn-handoff", flag.ContinueOnError)
	var h runner.Handoff
	flags.StringVar(&h.Repo, "repo", "", "absolute Git checkout path")
	flags.StringVar(&h.Dir, "dir", "", "absolute private handoff directory, new for prepare")
	var paths []string
	flags.Func("file", "relative path of a tracked source file, repeat for up to eight files in the same order", func(path string) error {
		if len(paths) >= 8 || path == "" {
			return errors.New("choose one to eight files")
		}
		paths = append(paths, path)
		return nil
	})
	flags.StringVar(&h.TicketID, "ticket", "", "ticket reference, for example WNG-1")
	commit := flags.String("commit", "", "exact reviewed SHA for accept")
	flags.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: workngn-handoff prepare|review|accept [flags]")
		fmt.Fprintln(os.Stderr, "Prepare reads task text from standard input. Review creates a local branch. Acceptance never merges.")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || args[0] != "accept" && *commit != "" {
		return errors.New("unexpected arguments")
	}
	if len(paths) == 0 && (args[0] == "prepare" || args[0] == "review" || args[0] == "accept") {
		return errors.New("choose one to eight files with -file")
	}
	if len(paths) == 1 {
		h.Path = paths[0]
	} else {
		for _, path := range paths {
			h.Files = append(h.Files, runner.HandoffFile{Path: path})
		}
	}
	switch args[0] {
	case "prepare":
		task, err := io.ReadAll(io.LimitReader(in, runner.MaxSourceBytes+1))
		if err != nil {
			return errors.New("cannot read task")
		}
		if err = h.Prepare(ctx, string(task)); err != nil {
			return err
		}
		message := fmt.Sprintln("Open only the files subfolder in your own tool. Review TASK.txt and each committed file before sharing.") +
			fmt.Sprintln("This folder is not a sandbox. Your tool controls sign-in, data sharing, permissions and charges.") +
			fmt.Sprintln("Keep the task unchanged. Edit only", strings.Join(paths, ", ")) +
			fmt.Sprintln("Run review with the same flags when finished. Workngn never deletes your handoff.")
		if n, err := io.WriteString(out, message); err != nil || n != len(message) {
			return errors.New("handoff prepared but output incomplete. Inspect the files subfolder and TASK.txt before continuing")
		}
	case "review":
		r, err := h.Review(ctx)
		if errors.Is(ctx.Err(), context.Canceled) {
			return errors.New("review interrupted. Check the local branch and retry review with the same inputs. No acceptance was recorded")
		}
		if err != nil {
			return err
		}
		// Keep approval instructions separate until the entire diff is written.
		for _, part := range []string{
			fmt.Sprintln(r.Log),
			fmt.Sprintln("Manual handoff", h.TicketID, "from", r.Base),
			r.Patch,
			fmt.Sprintln("To record local approval, use accept with the same flags and -commit", r.Commit),
		} {
			if n, err := io.WriteString(out, part); err != nil || n != len(part) {
				return errors.New("review output incomplete. Check the output destination and retry review with the same inputs")
			}
		}
	case "accept":
		if err := h.Accept(ctx, *commit); err != nil {
			return err
		}
		message := fmt.Sprintln("Accepted manual change", *commit) + fmt.Sprintln("The decision is recorded in this handoff folder. No ticket, merge or push was performed.")
		if n, err := io.WriteString(out, message); err != nil || n != len(message) {
			return errors.New("accepted locally but output incomplete. Check the accepted file or retry accept with the same inputs")
		}
	case "-h", "--help":
		flags.Usage()
	default:
		return errors.New("choose prepare, review or accept")
	}
	return nil
}
