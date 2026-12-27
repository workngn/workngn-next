# Publish an accepted brief or source change

This command runs separately from the workspace. Use a trusted Mac or Linux computer. Use `-while-open` to preview a change or check an existing pull request without stopping the workspace. Stop it before commands that save or publish a result. Choose an accepted demo or Codex brief, a single-file Codex source edit, or a [Mac handoff of one to eight files](../../desktop/macos/README.md#hand-off-files-to-your-own-tool) accepted in the Git window. The remote base must still equal the parent of the accepted commit. Keep the local review branch and its Git objects.

**Coordinated Codex edits are preview only.** Use `preview` or `preview -while-open` with the accepted ticket and commit. Keep the Git objects for earlier proposals available. The publisher checks each revision, the ordered file list and the original blobs against the accepted commit and destination base. The preview shows each changed file and unchanged context file in full. Context already exists on the base branch. The commit names every selected file. Keep the preview private.

For these edits the displayed branch, title and body are examples. There is no approval prompt, upload or publication receipt. Draft creation, status and refresh are disabled.

For a Mac file handoff, use the original checkout and keep the handoff folder intact. Find the folder named `handoff-WNG-…` that contains the editable `files` directory. Its parent, which contains `state.json`, is the `-data` directory. The publisher verifies the original task, ordered file selection, committed blobs, review and acceptance records against the exact commit. A standalone `workngn-handoff` folder has no accepted desktop ticket and cannot be published this way.

The commit identifies a manual edit and includes a fingerprint tying it to the private handoff. The publisher leaves the task text and local folder paths out of the draft. **Every selected path appears in the commit message**, including filenames you used only for context. Review every changed file in full for private content, including unchanged lines and any instructions copied into it. The preview lists changed files in selection order and shows the exact Git diff separately. If any of those paths or contents should stay private, cancel the draft.

On Mac, [preview a draft in the Git window](../../desktop/macos/README.md#preview-a-github-draft) with a supported GitHub CLI installation and an existing private profile. The app bundles this separate publisher for read-only checks. Creating a draft still requires a terminal.

Build from the trusted Workngn Next source tree. Run the command in a private terminal. Preview displays each resulting changed file, diff, commit metadata, destination, visibility and draft text. Review all of it before sharing the branch. For a source edit, Workngn reconstructs the diff from Git using the exact base, paths and original blobs recorded on the ticket. For a multi-file handoff, it rebuilds the accepted commit from the destination base and selected changes in an isolated repository. Any mismatch stops publication. It leaves staged and working files out of the publication.

```sh
go build -o /path/to/workngn-publish ./cmd/workngn-publish
```

Replace the example paths and values. Use the checkout and data folder that the workspace opened, the full accepted commit SHA and the exact case of the GitHub repository. The data directory contains `state.json` and must be private to the owner. The command supports version 1 histories up to 64 MiB. Git and the GitHub CLI must be trusted executables outside the checkout. The owner’s separate, private GitHub CLI configuration must already support authentication. Do not pass secrets on the command line. Local receipt verification uses system Git.

```sh
/path/to/workngn-publish preview -while-open \
  -repo /path/to/checkout -data /path/to/tickets \
  -ticket WNG-1 -commit FULL_ACCEPTED_SHA \
  -repository OWNER/REPOSITORY -base main \
  -git /usr/bin/git -gh /path/to/gh -gh-config /path/to/private-gh-config
```

## Preview with the workspace open

Run the command above in a separate private terminal. The `-while-open` option reads one saved, accepted Git ticket from the private data folder. It uses the publisher’s existing GitHub CLI configuration to contact the destination. No access code or browser connection is needed. It does not write to the workspace, push code, save a receipt or authorize publication.

A new Git ticket save, even on another ticket, can invalidate the preview. A changed file, moved branch or changed destination can also stop it. Check the accepted ticket, original copy and destination, then retry. The preview describes the last verified snapshot. Work can continue changing after it appears.

## Check an existing pull request with the workspace open

In Mac Git Review, choose **View GitHub status…** on the accepted ticket. Or use a private terminal. First read the verified local result offline.

```sh
/path/to/workngn-publish status -while-open \
  -repo /path/to/checkout -data /path/to/tickets -ticket WNG-1
```

The JSON includes the saved receipt and a snapshot fingerprint. Check the pull request URL, base branch and full accepted commit. To contact GitHub, use those exact values and the fingerprint in a separate read.

```sh
/path/to/workngn-publish refresh -while-open \
  -repo /path/to/checkout -data /path/to/tickets \
  -ticket WNG-1 -commit FULL_ACCEPTED_SHA -snapshot SNAPSHOT_FINGERPRINT \
  -repository OWNER/REPOSITORY -base main \
  -git /usr/bin/git -gh /path/to/gh -gh-config /path/to/private-gh-config
```

This result is temporary. The command sends GitHub the repository, pull request number and accepted commit ID. It checks that exact head before and after fetching check runs and commit statuses. A changed head, destination, pull request state during the check, or replaced local record stops the refresh. Start again from the offline lookup. Check counts describe the accepted commit at the displayed time. They do not certify merge eligibility.

## Other commands

Close the Mac Git window or stop the server using this data folder. Omit `-while-open` and use the same checkout, ticket, commit and destination. Publication requires a fresh preview and your separate approval.

- **preview** is the default. It contacts GitHub for the base, repository visibility, branch and matching pull request. It does not push.
- **draft** takes the same flags. It shows a new preview, then reads one confirmation directly from the controlling terminal. Review the destination, visibility, branch, exact diff, ticket ID and commit metadata. Incomplete preview output blocks confirmation. The confirmation expires after two minutes. Anything except the displayed phrase cancels. The branch can be visible before draft creation. If delivery is uncertain, check GitHub, then preview again. A matching draft is reused. A saved receipt for this destination makes a repeat draft command refresh its status.
- **refresh** takes the same flags. It checks the exact pull request and accepted head before and after fetching GitHub check runs and commit statuses. It records draft, open, closed or merged status. Missing, inconsistent or oversized check results are unavailable. The limit is 1,000 items of each kind. A changed head or destination stops refresh. The previous snapshot remains on disk.
- **status** reads the last local snapshot offline. Supply only `-repo`, `-data`, `-ticket` and `-commit`. Check the displayed timestamp. A snapshot does not certify current checks or merge eligibility.

The private receipt is `publication-<commit>.json` beside `state.json`. It contains the PR URL, repository, branches, ticket ID, commit, state, merge commit when available, check counts and timestamp. The first draft receipt has no check results until refresh. The command does not edit ticket history, merge, publish a release or follow a different PR head.

## View a saved result on the ticket

Restart the workspace with the same checkout and data directory. To see saved GitHub results without enabling Codex, run this from the Workngn Next source directory in an interactive terminal.

```sh
go run . -repo /path/to/checkout -data /path/to/tickets -receipts
```

Open the private link printed in your terminal within five minutes. Keep it private. This session can view saved results for accepted briefs. It cannot view source edits, their publication results or run a provider. For a manual file handoff, reopen the same Mac Git window and select the accepted ticket. For a single-file Codex source edit, omit `-receipts`, [start with Codex](../../docs/codex.md) and use its private terminal link. Viewing a saved result does not start a model request.

The ticket shows the last recorded pull request state, check counts, merge commit when available and the time saved. Opening the ticket reads the local file only. To replace the saved snapshot, stop the workspace and run the publisher’s `refresh` command before restarting. Unknown checks and zero reported checks do not mean that checks passed.
