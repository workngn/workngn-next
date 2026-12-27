# Workngn Next for macOS

This local preview opens the personal workspace in a native window. Use it to keep projects, conversations, tickets and agent profiles on one Mac. Assigning work to an agent does not make a provider request. The File menu opens a trusted Git checkout in a separate window that starts offline by default.

## If your personal workspace won’t open

Workngn starts offline. If another copy is using your workspace, finish your work there, quit that copy and choose **Try Again**. If the folder is unavailable, check free space and reconnect any disconnected storage before retrying.

If opening still fails, the startup window offers three ways to continue without replacing your files.

- **Restore Backup…** checks a private JSON backup and restores it into a new folder.
- **Open Restored Copy…** checks and reopens a separate workspace you already created.
- **Create Empty Workspace…** starts fresh without a backup. Choose a private local folder outside Workngn, Git and synced storage, confirm creation, then choose **Open Copy**.

The separate window is called **Restored Copy**. It saves changes in the new, unencrypted `Workngn-Restored-…` folder. Keep the folder name and its contents intact. Workngn still tries your original workspace on the next launch. Choose **File → Open Restored Copy…** to return to the separate folder. See [restore a personal workspace](#restore-a-personal-workspace-into-a-new-folder) for backup and privacy details.

## Build locally

Use a trusted source tree with the personal workspace and the server's `-desktop` option. Build on macOS 13 or later with the Xcode command line tools and Go 1.27 installed. Run from the repository root.

```sh
out=$(mktemp -d)
desktop/macos/build.sh "$out"
open "$out/Workngn Next.app"
```

Choose a local output folder outside iCloud Drive and other synchronized locations. File Provider can add Finder metadata after signing, including in synced Desktop and Documents folders. That metadata can break strict signature verification. If this happens, build again in a fresh local folder as above. Verify the app after moving it.

```sh
codesign --verify --deep --strict "$out/Workngn Next.app"
```

The script builds for this Mac's architecture and refuses to overwrite an existing app. It signs the workspace helper, team bridge, publisher and bundle ad hoc for local development. This preview has no Developer ID signature, notarization or automatic updates. Keep it local. A build failure may leave an incomplete bundle. Choose a fresh output directory for the next build.

## Use the app

Double-click **Workngn Next**. The default offline mode works without an account, terminal, development tools, Git checkout or internet connection. Open a project, post a message and create a ticket from it. Use **Agents** to set up a local profile. Quit with Command-Q or close the last window.

The app shares `~/Library/Application Support/workngn-next/personal` with the personal workspace server. Stop other copies before opening the app. If another copy owns the folder, close it and select **Try again**. The app keeps the data folder when you quit or replace the bundle. Save a backup before changing builds.

Each launch starts the bundled helper on a fresh loopback port and obtains its address through a private pipe. WKWebView uses an ephemeral browser store. Main-frame navigation is limited to that local root and its fragment routes. Closing the app closes the server's input pipe, including when the parent process crashes. This is a single-user workspace. Local processes running as your user are trusted.

## Open the workspace in a browser

Choose **File → Open Workspace in Browser…** (Shift-Command-B), then **Open in Browser**. Your default browser opens the same saved workspace at its local home page. The Mac window stays open with its unsent drafts. Edits saved in either window appear in the other. The browser cannot use the Mac app’s Codex connection or view private results.

Keep the app open. Quitting or closing its last window stops the server. Connecting or disconnecting Codex restarts it. After a restart, use the File menu again to open the current address. The command is disabled until the local workspace is ready.

## Review an offline Git change

Choose **File → Open Git Checkout…** (Command-O). Select the root of a trusted regular Git checkout with at least one commit. Check the resolved folder path, leave the default of one offline job or choose two, then click **Open Checkout**. Your personal window and its drafts stay in place. Leave **Connect Codex for this checkout** unchecked for offline work. To request one supervised edit using an existing Workngn sign-in, follow [Codex Git review on Mac](../../docs/codex.md#review-one-file-in-the-mac-app).

Create a ticket and click **Run demo**. The built-in writer commits the ticket text to a Markdown brief on a new local branch. Review the diff before choosing **Accept result**. Acceptance saves your decision without changing your working files, merging or pushing. Avoid secrets in tickets. Local Git history retains the text. Use **Stop this job** to cancel an active run. See [offline Git jobs](../../docs/offline-jobs.md) for limits and recovery.

Only one checkout opens at a time. Close its window before choosing another folder or changing the job limit. Reopening the same checkout restores its tickets from a separate folder under `~/Library/Application Support/workngn-next/` keyed by the checkout path. Keep the repository and its branches. The personal backup excludes Git work.

If opening fails, close the Git window and try the checkout root again. For a busy checkout, close the other Workngn session using it first. If Git is unavailable, install Apple’s Command Line Tools and reopen the checkout. The personal workspace works without Git.

### Copy a personal ticket to a checkout project

1. Open a trusted checkout. In **Git Review**, choose **Project workspace** and create a project if needed. Keep both windows open.
2. In the original personal window, save the ticket and select **Copy to checkout…**. Choose a destination project, then **Review Copy**. Check the resolved checkout path, project, title and full description. Anyone with access to that project can read the copy. Leave out secrets and remove any private text quoted from a conversation.
3. Choose **Copy Ticket** to create an unassigned, normal-priority backlog ticket. The confirmation shows its new ID. Open **Project workspace** in Git Review and select that project. If the list has filters, clear them. Creating a Git review is a later, separate choice.

Only the saved title and description transfer. No source link, messages, profile, assignment, results or drafts transfer. No branch, commit, agent request or publication starts. Editing one ticket later leaves the other unchanged. Copies have their own local numbers, which can match a number in another workspace. Replies cannot be sent back to the personal conversation.

Cancel either sheet to leave both tickets untouched. If the ticket or checkout changed, refresh before reviewing again. On an uncertain result, check the destination first. An identical title and description in that project block a duplicate even after restart. Changing either text allows a separate copy. This action is available only from the Mac personal window, outside restored copies, team windows and ordinary browsers.

### Link a project ticket to Git

1. Open **Project workspace** from Git review. Create a project ticket from a message or reply if you want to report back to that thread. Personal tickets stay separate.
2. Open the project ticket and check the title and description shown under **Git review**. Anyone with local access can read this text. Choose **Create Git review** to copy it once to a separate backlog ticket. The assignment and project status stay intact. No job starts.
3. Choose **Open Git review** and check the ID. For example, project ticket WNG-1 can link to Git review WNG-2. Run the demo or [hand off files](#hand-off-files-to-your-own-tool) and review the diff. In a connected Git window you can also [switch to a supervised Codex edit](../../docs/codex.md#start-from-a-project-ticket) before starting work. The **Project ticket** link takes you back to the linked ticket.
4. After accepting a demo, choose **Preview reply** on the project ticket. For a private handoff or supervised edit, preview the reply in the Mac Git window instead. Confirm **Share in thread** only if you want to post the displayed summary. It includes both IDs and the local decision. It excludes ticket text, file paths and diffs. **View shared reply** takes you to that reply.

Sharing requires an original thread and matching project text. Later edits to the project title or description leave the Git ticket unchanged. Acceptance never merges or pushes.

### Hand off files to your own tool

1. In the Git window, create a local brief writer ticket and leave it in the backlog. The original ticket is visible to local clients, so leave out secrets. Select **Choose tracked files…** under **Use your own tool** before running the demo. Pick 1–8 regular, non-executable Go, JavaScript, TypeScript, TSX or CSS files up to 32 KiB each. Use Command-click for multiple files. Check **Choose more files in another folder** before continuing if you need to select files from a second folder.
2. Check every selected path and its full committed text, the exact task, base and destination. Exclude sensitive information. The automatic checks cannot detect every secret. The preview excludes staged and uncommitted changes. It expires in five minutes. **Go back** leaves the ticket available for a demo. **Prepare copy…** asks you to confirm creating a private, unencrypted copy on this Mac and reserves the ticket for manual work.
3. Copy the **Copy folder** path into Finder’s **Go → Go to Folder…** (Shift-Command-G). Open only that folder in your editor or terminal. Read `TASK.txt` and edit one or more of the selected files. Keep all other files in place, use LF line endings and avoid extra files. Workngn never opens a tool or submits a prompt. The folder does not sandbox your tool. Check what it can access, what it sends and how it charges you.
4. Choose **Review changes…** and confirm creating a local branch and commit. Compare the full diff. You can edit the same copy and **Review again…**. Earlier branches remain in Git. **Accept commit…** rechecks the selected commit and copy, then records a local decision without merging or publishing. Anyone with access to the checkout and its Git history can read the commit.

To work on two tickets, prepare the second ticket separately. Each has its own copy folder. Reopen the checkout and select the ticket by ID to continue. Only the Mac checkout window shows handoff details. If a check fails, refresh and inspect the task, file, branch and base before retrying. **Cancel handoff…** closes the ticket and preserves files and commits. If interrupted, inspect any partial copy and use a new ticket. Keep the checkout, its branches and its matching data folder together.

### Check a pull request without closing the workspace

Select the accepted ticket in **Git Review** and choose **View GitHub status…**. This works in the offline Mac build without a model connection. It reads the last verified result from this Mac. A pull request created elsewhere has no saved receipt. Coordinated Codex edits support preview only.

Choose **Refresh…** for a temporary update. Pick your private GitHub CLI configuration folder. Check the repository, pull request, base branch, accepted head, trusted CLI and folder before choosing **Read GitHub**. GitHub receives the repository, pull request number and commit ID. **Stop** cancels waiting. A request may already have reached GitHub.

The Mac sheet shows the state, check counts and any merge commit for that exact accepted head at the time shown. Missing checks and zero checks do not mean success. If the head or saved data changed, reopen the ticket and check the original result. The refresh cannot publish, merge or replace the saved snapshot. To persist a new result, close this checkout and use [the separate refresh command](../../cmd/workngn-publish/README.md#other-commands).

### Preview a GitHub draft

Open an accepted local brief, Codex edit of one to four files or manual handoff of one to eight files in **Git Review**. Choose **Preview GitHub draft…** to inspect the proposed draft while the checkout stays open. This option belongs to the Mac Git window. A browser cannot start it.

1. Use a trusted Homebrew installation of GitHub CLI 2 in `/opt/homebrew` or `/usr/local`. The app checks the resolved Homebrew package location, executable permissions, ownership and macOS signature. An ad hoc signature checks integrity only. Continue only if you trust the installation. For other installations use the [separate preview command](../../cmd/workngn-publish/README.md#preview-with-the-workspace-open).
2. Sign in separately with GitHub CLI using a private `GH_CONFIG_DIR` you own outside the checkout. Choose a folder without symbolic links or group or other permissions. In the folder picker press Command-Shift-G to enter its path. Never paste credentials into Workngn.
3. Enter the exact GitHub owner/repository and base branch and choose that configuration folder. Check the checkout, ticket, commit, destination, CLI and folder before choosing **Read GitHub**. The separate publisher uses this profile for GitHub reads. GitHub may see the ticket number and commit reference in a branch lookup. **Stop** cancels the check. A request already sent may have reached GitHub.
4. Inspect the destination, visibility, draft text, commit metadata, full changed files and exact diff in the native sheet. Check for private content, including the names of selected files you left unchanged. The page receives none of this preview. No branch is pushed, draft created or result saved.

For a coordinated Codex edit the sheet also shows each unchanged context file in full. Keep the Git objects for any earlier proposals. Publishing these edits is disabled, including in Terminal.

This is a snapshot. A changed workspace, mismatched remote base, missing review branch or unavailable profile can prevent verification. Keep the original checkout and handoff folder, check access and retry while the workspace is idle. For supported tickets, close the Git window before using the separate command to create a draft or replace a saved result. Publishing requires another review and explicit approval.

### Why publication still needs Terminal

Current Mac builds have no approved Developer ID signing team for in-app publishing. The app keeps GitHub preview read-only. Use the [terminal publisher](../../cmd/workngn-publish/README.md) for supported accepted changes. Coordinated Codex edits remain preview-only everywhere.

Developers can run `WORKNGN_DRAFT_VERIFY=1 desktop/macos/test.sh --headless` to compile the Mac signature verifier and check that an ad hoc launch refuses the private publishing session. This switch does not enable delivery. The [private session notes](../../internal/publish/SESSION.md) describe the missing signing evidence and simulated tests.

### Read a saved GitHub result

If you [publish an accepted file handoff or refresh its result](../../cmd/workngn-publish/README.md) with the separate owner command, reopen the checkout and select that ticket in the Mac window. **GitHub · Saved result** shows the pull request address, state, check counts when available, merge commit if merged and the time of the last update. Copy the address to open it yourself. Reading this saved result uses only a local snapshot. Other browser windows cannot read the result.

If the snapshot is missing or cannot be verified against the ticket and accepted commit, check the matching data folder and Git history. Close the checkout before using the owner command to refresh the saved result. Keep the data folder private because saved results can identify private repositories.

## Back up your personal workspace

Choose **File → Back Up Workspace…** while the workspace is open. Read the privacy notice, choose **Choose Folder…**, then select a private local folder and click **Save Backup**. Use a folder outside the Workngn data directory, without symbolic links. Keep it away from shared or synced locations. Each backup gets a new name beginning with `Workngn-` and ending in `.json`.

**Anyone with the unencrypted file can read its contents.** It includes saved messages, replies, linked tickets, agent instructions, manual handoffs and results, including unshared answers. It excludes the dedicated Codex sign-in, session credentials and Git data. Unsent drafts stay in the current window. Save a project first and let active tasks finish. If a write overlaps the backup, try again when the workspace is idle.

### Check a copy offline

Choose **File → Check Workspace Backup…**, select a saved JSON file and choose **Check Backup**. Cancel leaves your unsent drafts in place. The app uses its bundled validator offline. It never imports the file, changes your workspace or starts an agent.

The result shows message and ticket counts and the number of acceptance decisions. Messages include replies. Each accepted checklist, handoff answer or Codex result counts once, even if you also shared it. The check verifies the saved format and internal links. It cannot tell you whether the copy is the latest version or who made it.

Choose a fully downloaded private file on local storage outside the app’s data folder, up to 128 MiB. Avoid aliases, symbolic links, hard links and files readable by other accounts. If a task was still running or the file changed during the check, save a fresh backup after work finishes. Keep the original if validation fails. Try the version of Workngn that saved it.

### Restore a personal workspace into a new folder

1. In the personal window, choose **File → Restore Workspace Copy…**. Select a trusted, private JSON backup. You can do this even when the current workspace could not load.
2. Select a local destination you own outside the Workngn data directory, any Git checkout and shared or synced storage. Choose **Restore Copy**. The app validates the copied file offline before making a new `Workngn-Restored-…` folder available. It never replaces a folder or switches your default workspace.
3. Check the location and counts. **Done** keeps the copy without opening it. **Open Copy** opens a separate offline window labeled **Restored Copy**. Verify your projects, messages, ticket links and decisions. Your original workspace and unsent drafts stay where they were.
4. Changes in the restored window are saved only in that folder. Keep the folder name and `personal.json` intact. After closing the copy, use **File → Open Restored Copy…** in the personal window to select the same folder again. Only one restored window can be open at once.

Treat the new folder as private. The file is unencrypted. It contains saved personal work, including unshared results. The restored window has no Codex connection or Git review bridge. It cannot show private results that require unlocking the original owner session. To back up changes to the copy, close that window and preserve its entire folder separately. **Back Up Workspace…** still backs up the default personal workspace.

### Recover a Git workspace

A Git checkout and its review data are a pair. Before changing builds, stop the app, close any local server and pause other writers. Preserve the entire checkout including hidden `.git` history, local review branches and unsaved working files, plus its matching private data folder. That folder includes `state.json`, any `workspace.json` and potentially private handoff material. Keep it separate from profiles and personal backups.

The Mac app uses a folder under `~/Library/Application Support/workngn-next/` named for the SHA-256 of the exact canonical checkout path. From the root of a trusted checkout, this command prints just the folder name.

```sh
printf '%s' "$(pwd -P)" | shasum -a 256 | cut -d ' ' -f 1
```

Rehearse recovery on an isolated machine or volume with the same absolute checkout path and an empty matching data location. Preserve owner-only permissions. Stop if either target exists. Restore the checkout and data together, open **File → Open Git Checkout…** offline and verify the accepted patch, linked thread and uncommitted files. A different path or missing reviewed commit can prevent recovery. Do not rewrite the stored path, discard review branches or combine snapshots to bypass verification.

For rollback, keep the current build and data intact. Test the previous build with its matching pre-update backup in isolation. Stop on a format error or changed review and keep both sets of files.

## Optional Codex text tasks

1. Save or copy your drafts. In **Agents**, choose **Set up Codex**, or use **Workngn Next → Codex…**. Cancel keeps your current window and drafts. Switching modes restarts the local server and discards unsent work.
2. Select a detected CLI, check its resolved path and choose **Review Selection**. Use **Choose File…** for other installations. [Detection](../../docs/codex.md#connect-in-the-mac-app) checks only file metadata. Choose **Trust and Connect** only if you recognize the executable. It runs with your Mac account permissions. Use a supported installation you control.
3. If prompted, choose whether to open the browser to sign in with ChatGPT. Workngn uses a separate profile at `~/Library/Application Support/workngn-next/mac-codex`. Connecting checks the account. It sends no task.
4. Assign a ticket to a Codex agent, preview the request and approve only the text you want to send. A run may use your plan allowance or incur charges. Stopping cannot undo usage or charges.
5. Use **Manage Codex** to disconnect. Quitting also ends this connection. Reopening starts offline. Disconnecting leaves the dedicated CLI sign-in on disk.

The dedicated profile runs one request at a time. You can [review other tickets](../../docs/codex.md#supervise-several-tickets) while it runs. Disconnecting stops the active request and clears pending previews. Reconnecting never starts work automatically.

The native process keeps a temporary owner key in memory and supplies it to the helper through its private input pipe. The app checks the active window, server origin and permitted operation before forwarding a request. The page receives the response without the owner key.

## Run the macOS CI checks locally

```sh
desktop/macos/test.sh --headless
```

The macOS job runs this check on pull requests and pushes to main. It tests URL and launch message handling, builds the native app, verifies the ad hoc signatures with strict checking and compiles the WebKit test entry point. It starts the packaged helper with disposable data and an empty tool path to check the workspace page and API, lock conflicts and shutdown when the input pipe closes.

The headless activity test uses the native owner bridge and a simulated CLI. It checks that a stop request must match both the ticket and the running request. After a restart it recovers the selected message, checks the preview excludes the other project and gives fresh approval to run again.

The headless backup tests measure personal restore and Git recovery using small synthetic fixtures. They check private permissions, invalid files, collisions, links, stale selections, a decision and its source conversation, edits isolated from the default workspace, a missing Git commit and a moved checkout. The times describe the fixtures only. A separate disposable Git fixture checks the packaged offline helper, including a busy checkout and missing Git.

The upgrade check restores a synthetic personal workspace saved before channel read positions existed. It checks that opening the file leaves it untouched, then shares a checklist, marks a reply read and backs up the updated workspace. After restoring the second backup and restarting the helper, it checks unread replies, goal dependencies, ticket history and decisions. Keep the pre-upgrade backup for rollback. An older build may reject the updated file.

A second fixture was saved by the local helper at `d56fc20` before sprints existed. The native bridge starts a sprint, swaps one ticket for another and assigns two tasks to different agents. The check compares scope history and assignment records after restart and restore. It also verifies that a backup with inconsistent scope history cannot create a restored copy.

For a manual desktop release check, cancel each picker once with a draft in the personal window. Restore a disposable backup, open the copy, post a message and confirm that it appears only in the restored window. Close the copy and reopen it through the File menu. Confirm the message persists and the original draft is intact. Quit with the copy open and verify that its folder can be reopened. These window interactions require a signed-in desktop session.

## Test the packaged app in a desktop session

```sh
desktop/macos/test.sh
```

Run this in a signed-in macOS desktop session. The tests check launch messages and URL restrictions, build and verify the app, then compile a separate test entry point and bundle identifier with disposable data. The invisible test window opens the real embedded page, saves a sample project, checks route restrictions, quits and reopens. The test also checks a busy workspace, retries after lock release and kills the test app before reopening the saved project. A `Killed: 9` diagnostic at the simulated crash is expected. The test also cancels discovery and trust with an unsent draft, checks installation selection, then uses the simulated CLI to connect, run an approved sample task, check isolation and disconnect. It cancels a backup, saves a second attempt to a disposable folder and checks cancellation, a damaged file and the valid counts while preserving a draft. It reopens the copy offline to check the thread, ticket links and decisions. The Git window test cancels opening once, rejects an invalid folder and runs and accepts a real offline brief. It reopens the same checkout with the default limit and verifies its decision, dirty files and the unsent personal draft. With the simulated CLI, it also checks the separate Git opt-in, native approval, targeted stop, retry, accepted edit and privacy of the ordinary workspace view. The final line should be `Passed restore`.

Run `node tools/linked-reviews.cjs` with `@playwright/test`, Chromium and WebKit installed to check project links, concurrent changes and sharing in two windows with a disposable checkout.

To exercise the handoff page separately, run `node tools/file-handoff.cjs` from the source root with `@playwright/test`, Chromium and WebKit installed. It uses disposable Git and a local helper, with simulated native selection and confirmations.

Run `node tools/git-codex.cjs` with the same browser prerequisites to check stale approval rejection, disclosure, targeted cancellation, linked revisions and sharing against a disposable Git checkout and the simulated CLI. It simulates the native bridge. No live sign-in or model request is required.

## Try a local team on this Mac

This exercise requires a separate operator and invented data only. The operator can approve either test account and read the database, including direct messages. No personal projects, drafts, provider credentials or sign-in cookies transfer to the team.

1. In the personal window choose **Local team** or **File → Local Team Workspace…**. The guide includes commands for a temporary [staging server](../../hosted/STAGING.md) with Go 1.27 and PostgreSQL 19. Use [local team storage](../../hosted/LOCAL.md) instead if test work should survive restarts. Keep the operator’s Terminal open.
2. Choose **Open team window…** and enter this run’s full HTTPS address and the 64 lowercase hexadecimal characters after **Certificate SHA-256** from that Terminal. Confirm **Connect locally**. Each window checks the certificate, hostname and time over TLS 1.3 on `127.0.0.1`. No DNS, proxies, certificate installations or browser exceptions are needed. If verification fails, close the window and check the current values.
3. Choose **Sign in** and compare the entire reference with Terminal before approving the intended alias. Deny unfamiliar requests. Return to the personal window and repeat for a second test account. The app bundles the team interface and uses an independent, memory-only session per window. Use the separate browser exercise for export downloads.
4. Membership changes take effect on the next request. If access expires, sign in again and have the operator verify the new reference. Choose **Sign out** while connected to revoke the server session. Closing a window drops its cookies and unsent drafts but does not revoke the session on the server. Type `quit` in Terminal to stop the operator’s server. The temporary server removes its database on exit.

### Headless team checks

From the repository root with the project's Playwright browsers and trusted PostgreSQL 19 tools available, run the following. The browser check uses a test stand-in for the WebKit message handler and exercises the real helper and stage. It checks local resources, approval, denial, cancellation, session resume, revocation and sign-out. Native dialogs still need a separate interactive check.

```sh
go test -race ./cmd/workngn-team-bridge
desktop/macos/test.sh --headless
node tools/team-entry.cjs
out=$(mktemp -d)
go build -o "$out/workngn-team-bridge" ./cmd/workngn-team-bridge
"$out/workngn-team-bridge" -bundle > "$out/Team.html"
(cd hosted && go build -o "$out/workngn-stage" ./cmd/workngn-stage)
node tools/team-window.cjs "$out/workngn-stage" "$(pg_config --bindir)" "$out/workngn-team-bridge" "$out/Team.html"
```
