# Publish an accepted task brief

This command runs separately from the workspace. Use a trusted Mac or Linux computer and stop the workspace first. Only single-file task briefs created by the demo or Codex are supported. The remote base must still equal the parent of the accepted commit. Keep the local review branch and its Git objects.

Build from the trusted Workngn Next source tree. Run the command in a private terminal. Preview displays the entire brief.

```sh
go build -o /path/to/workngn-publish ./cmd/workngn-publish
```

Replace the example paths and values. Use the checkout and data folder that the workspace opened, the full accepted commit SHA and the exact case of the GitHub repository. The data directory contains `state.json` and must be private to the owner. The command supports version 1 histories up to 64 MiB. Git and the GitHub CLI must be trusted executables outside the checkout. The owner’s separate, private GitHub CLI configuration must already support authentication. Do not pass secrets on the command line. Local receipt verification uses system Git.

```sh
/path/to/workngn-publish preview \
  -repo /path/to/checkout -data /path/to/tickets \
  -ticket WNG-1 -commit FULL_ACCEPTED_SHA \
  -repository OWNER/REPOSITORY -base main \
  -git /usr/bin/git -gh /path/to/gh -gh-config /path/to/private-gh-config
```

- **preview** is the default. It contacts GitHub for the base, repository visibility, branch and matching pull request. It does not push.
- **draft** takes the same flags. It shows a new preview, then reads one confirmation directly from the controlling terminal. Review the destination, visibility, branch, exact diff, ticket ID and commit metadata. The confirmation expires after two minutes. Anything except the displayed phrase cancels. The branch can be visible before draft creation. If delivery is uncertain, check GitHub, then preview again. A matching draft is reused. A saved receipt for this destination makes a repeat draft command refresh its status.
- **refresh** takes the same flags. It checks the exact pull request and accepted head before and after fetching GitHub check runs and commit statuses. It records draft, open, closed or merged status. Missing, inconsistent or oversized check results are unavailable. The limit is 1,000 items of each kind. A changed head or destination stops refresh. The previous snapshot remains on disk.
- **status** reads the last local snapshot offline. Supply only `-repo`, `-data`, `-ticket` and `-commit`. Check the displayed timestamp. A snapshot does not certify current checks or merge eligibility.

The private receipt is `publication-<commit>.json` beside `state.json`. It contains the PR URL, repository, branches, ticket ID, commit, state, merge commit when available, check counts and timestamp. The first draft receipt has no check results until refresh. The command does not edit ticket history, merge, publish a release or follow a different PR head.

## View a saved result on the ticket

Restart the workspace with the same checkout and data directory. To see saved GitHub results without enabling Codex, run this from the Workngn Next source directory in an interactive terminal.

```sh
go run . -repo /path/to/checkout -data /path/to/tickets -receipts
```

Open the private link printed in your terminal within five minutes. Keep it private. This session can view saved publication results for accepted briefs, but cannot read source edits or run a provider. If you already start with Codex, omit `-receipts` and use the regular private link.

The ticket shows the last recorded pull request state, check counts, merge commit when available and the time saved. Opening the ticket reads the local file only. To update it, stop the workspace and run the publisher’s `refresh` command before restarting. Unknown checks and zero reported checks do not mean that checks passed.
