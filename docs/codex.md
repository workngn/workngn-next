# Work with Codex on a personal ticket or a Git review

The [Mac app](#connect-in-the-mac-app) and the [browser app](#prepare-a-dedicated-profile) can request a plain-text result on a [personal ticket](#run-a-personal-task) without Git. Both start offline by default. Quit one before starting the other because they share the default personal data folder.

Start with the [local demo](../README.md#try-a-local-review) if you want to review a Git change without a provider or account. Codex is optional and off by default.

**What leaves your computer?** Approval sends the displayed instructions and ticket to OpenAI. A personal request includes the agent profile, any selected thread messages and, for revisions, the previous result and your feedback. For a file edit, the request also contains the complete committed file, its path, the base commit and the Git blob ID. Review the entire request for sensitive data. Only share material you’re allowed to send. Workngn gives the CLI an empty working directory without project tools.

**What can it cost?** A request can use ChatGPT plan allowance or credits and may incur charges. Workngn cannot estimate your remaining allowance. This workflow refuses API key billing. Stopping after submission cannot undo usage.

## Connect in the Mac app

The [Mac preview](../desktop/macos/README.md) uses a dedicated Codex CLI profile at `~/Library/Application Support/workngn-next/mac-codex`. Your usual CLI account and browser workflow profile stay separate. Detecting an executable cannot tell Workngn whether this profile is signed in. Setup has been tested with a simulated CLI. Live sign-in still needs owner verification.

1. Save drafts before switching modes. Switching reloads the workspace, discards drafts and stops active runs. Choose **Agents → Set up Codex** or **Workngn Next → Codex…**.
2. Select a detected executable, verify the resolved path and choose **Review Selection**. If your installation is missing, use **Choose File…** to locate the executable manually. Supported versions are `0.180.0` and `0.180.0-alpha.5.1`. Check the resolved path. The program runs with your Mac account permissions and can access this profile.
3. Choose **Trust and Connect** to check the profile. An existing valid ChatGPT sign-in can be reused. If prompted, choose **Sign in with ChatGPT**, finish in the system browser within five minutes and return to Workngn. Choose **Reopen offline** to decline or **Cancel and reopen offline** to stop waiting. Close any leftover sign-in tab.
4. Look for **Codex ready** under **Agents**. The Mac app handles owner access internally. No terminal link is needed. [Preview a personal task](#run-a-personal-task) and verify the account and plan before approval. Connecting never authorizes a task.

Both Mac setup windows check for executables inside the ChatGPT and Codex app bundles in `/Applications` and `~/Applications`, plus `/opt/homebrew/bin/codex` and `/usr/local/bin/codex`. Workngn follows links and lists each underlying file once. It skips missing, non-executable and group- or world-writable files. Detection checks file metadata only. It cannot verify the program, version or account. Cancel before confirming trust to keep the workspace and drafts unchanged.

If setup fails, **Try again** opens the offline workspace. Check the executable and profile, then start setup again. If the account is wrong, cancel the request and disconnect. Disconnecting keeps the dedicated sign-in, even if you later choose a different executable. Never replace profile files while the app is running or copy credentials into this folder.

### Limit requests for one Mac connection

Before **Trust and Connect**, enter a whole number from 1 to 9999 under **Maximum Codex requests this session**, or leave it blank for no request limit. The choice applies to this personal or Git connection. Every task still needs individual approval. The owner sees the remaining count before sending, including the request under consideration. Ordinary browser windows do not receive that count.

Workngn counts a request when it sends it to the CLI. A stopped or failed request can still count after that point. Previews, rejected confirmations and local validation failures before sending use none. If another task used a request, preview again to check the new count. At zero you can still review and accept existing results.

The count tracks submissions only. It cannot limit charges or measure provider usage or plan balance. Checking the account keeps the count unchanged. Disconnecting or quitting ends the session. Reopening the app starts offline, with no request queued and no saved limit. Set a new limit when you reconnect.

<a id="review-one-file-in-the-mac-app"></a>

## Review tracked files in the Mac app

The Git window starts offline. This optional workflow uses the Mac profile you set up above. It has been tested with a simulated CLI and a disposable checkout. A live account has not been verified.

1. Save your personal drafts and disconnect Codex in the personal workspace. This leaves the dedicated sign-in on disk. Only one connection can use it at a time.
2. Choose **File → Open Git Checkout…** and select the root of a trusted regular checkout. Verify the path. Select **Connect Codex for this checkout** and **Open Checkout**. Select a trusted Codex executable and choose **Review Selection**, or locate it with **Choose File…**. Check the checkout, executable and existing profile paths before choosing **Trust and Connect**. Connecting checks the account without submitting a ticket. If sign-in is missing, close Git review and set up the personal connection first.
3. Choose **New ticket**. The local brief writer remains selected by default. Select **Codex**, check the plan and account fingerprint, then choose **Choose tracked files…**. Pick one to four non-sensitive Go, JavaScript, TypeScript, TSX or CSS files totaling up to 32 KiB. Use **Choose more files in another folder** to include a related test. Workngn uses the committed version. Uncommitted changes stay local.
4. Enter the task, choose **Create ticket**, then **Preview request**. Check every selected path, blob and line of text, plus the instructions, ticket, prompt, commit, account, model and CLI version. On a revision the input is the previous proposal and your feedback. Cancel if anything is unexpected.
5. Choose **Continue to Mac confirmation…** to review the native confirmation. **Go Back** sends nothing. **Send Once** submits the displayed request to OpenAI. It may consume ChatGPT allowance or credits and incur charges. **Stop run** targets that ticket and cannot undo usage already incurred. A stopped or expired request needs a new preview and approval. Check usage before retrying after an interruption.
6. Inspect the proposed diff and local commit. Choose **Request revision** for another ticket with its own approval, or **Accept result** to record your decision. Workngn does not merge or publish the commit. Close the Git window to disconnect.

Other local browser clients see the edit ticket ID and status. The Git window uses a native connection to see the file and review. Keep the data folder and checkout private because local files and Git history can contain the task and source text.

### Start from a project ticket

In a connected Mac Git window, [create a Git review from a project ticket](../desktop/macos/README.md#link-a-project-ticket-to-git). Open that Git review while the project ticket is open and still matches the copied text. If the window is offline, leave this review unstarted, save your drafts and close the Git window. Reopen the same checkout with **Connect Codex for this checkout** selected. Reopen the linked review.

1. Before starting a local brief or preparing a manual copy, choose **Choose files for Codex…** and select 1–4 tracked files.
2. Check the native sheet’s checkout path, original project and Git ticket IDs, committed base, selected paths and ticket text. Cancel the picker or choose **Keep Offline** to leave the brief and manual handoff options available.
3. **Switch to Codex** permanently reserves this Git review for a supervised edit. The project ticket, assignment and thread stay in place. Switching does not send a model request or consume a request slot. The switch is blocked if the session limit is exhausted, the commit changes or another job starts on this ticket. A failed local brief can be retried offline and cannot be converted.

If someone changes the project ticket text or closes the ticket, refresh and review the project before trying again. A preview or run requires the open ticket’s title and description to match. A rejected approval cannot be replayed.

Use **Preview request** and the Mac confirmation above for each proposal. If you request a revision, the project link follows the new ticket. Check the previous proposal and feedback before approving that request separately. The original project conversation and ticket remain visible to local workspace clients. They can follow review IDs and status without seeing the file, diff or revision feedback through the workspace.

In the checkout’s project workspace, open **Agents → Checkout edits** to follow linked edits across projects. Running edits appear first. **Open Git review** takes you to the current proposal. Use **Project ticket** to return to its Git review section in the original project. Opening either link starts no work. The connected Mac Git window is required to see the private changes.

After accepting the latest proposal, review the exact reply in the connected Git window. If the project text still matches and the ticket came from a thread, choose **Share in thread…** and confirm on Mac. This posts only the two IDs and the local acceptance decision. You can leave the thread unchanged.

## Prepare a dedicated profile

The remaining setup commands are for the browser app.

Use a trusted single-user Mac or Linux desktop with a browser. Start in an interactive terminal in the directory containing a trusted `workngn-next` binary. If building from source, run `go build -o workngn-next .` with Go 1.27 at the root of the source tree. Only Git review requires Git and a regular checkout with a first commit.

Stop any copy using the same data directory. [Back up the personal workspace](../README.md#personal-data-and-recovery) before switching versions. Use the same `-data` folder each time if you selected a custom location.

Detection on PATH only reports that the executable exists. Workngn uses a separate profile so you can choose the account and review the plan before a run. It does not import your regular CLI sign-in.

Choose a trusted Codex executable outside the checkout. The adapter recognizes `0.180.0` and `0.180.0-alpha.5.1` and checks the CLI protocol and settings. A wrapper that depends on a shell-specific Node installation may fail because the CLI receives a minimal environment. In that case, set `CODEX_BIN` to the absolute path of the native executable.

```sh
CODEX_BIN="$(command -v codex)"
PROFILE="$HOME/.workngn-next-codex"
printf '%s\n' "$CODEX_BIN"
```

If the path is blank, stop and locate a supported executable. Check that you trust the printed path before running the version check.

```sh
"$CODEX_BIN" --version
```

Keep using the same terminal so the variables stay set. Choose a new profile path with an existing parent, outside both the checkout and the Workngn data directory. Workngn creates the private directory. Never point it at your usual Codex home or copy credentials into it.

```sh
./workngn-next -codex-bin "$CODEX_BIN" -codex-home "$PROFILE" -codex-login
```

The CLI opens ChatGPT sign-in in your system browser if needed. Complete it within five minutes. The command exits after confirming the account. Only the CLI manages sign-in data. Keep the profile private and out of Git, shared folders and ticket backups.

## Start an owner session

```sh
./workngn-next -listen 127.0.0.1:0 -codex-bin "$CODEX_BIN" -codex-home "$PROFILE"
```

Open the **private link** printed in the terminal within five minutes. It works once. Anyone who obtains it before you could approve spending. Keep it out of screen shares, recordings, chat and logs. The ordinary loopback URL cannot unlock Codex. Keep the browser session private.

This command starts a personal workspace on a free local port. For Git code review instead, [start with a checkout](#start-a-git-review).

## Run a personal task

1. Open **Agents** and create a profile using Codex. Enter its role and instructions. In a project, write “The book club starts at noon” and create a ticket from that message. Give it a title such as “Draft a short reminder” and assign the open ticket to the Codex agent.
2. On the ticket, choose **Check connection** if needed, then **Prepare request**. Select up to five messages from the linked thread. You can also choose none. A ticket without a linked conversation can request text, but has no original thread to share it in.
3. Choose **Preview request**. Check the account fingerprint, plan, model, instructions, title, description, agent identity, role and selected messages. Expand **Exact task JSON**. No files or project tools are included. Cancel if any information should stay private or the account is wrong.
4. **Approve and run Codex** permits a single attempt within five minutes. A new preview replaces the previous one for that ticket. Checking the connection or restarting clears all previews. Each attempt may incur usage or charges. **Stop run** cancels the local request. If interrupted, check provider usage before trying again.
5. Review the result. To make a change, choose **Request revision**, enter feedback and check the previous result and selected messages in a new preview. Each revision needs fresh approval. A failed revision leaves the earlier draft available.
6. **Accept result** records your decision and ends revision on that ticket. **Share in original thread** separately posts the full accepted text as a reply from you, linked to the ticket. Verify the content before sharing.

### Review run history

On a personal ticket, open **Run history** with the owner connection unlocked. Runs are numbered within that ticket, newest first. Expand a run to see its start time, agent, model, selected messages, feedback and any result. A revision names the run it was based on. You can read earlier drafts even when the session has no requests left.

If a revision stops, check usage before trying again. You can still accept the last successful result. **View in thread** opens its exact reply after you share it. The unsuccessful attempts stay in the history.

### Start from Goals

Open **Goals** in a personal project with subtasks assigned to Codex agents. The owner can see which ticket holds the profile and any remaining session requests. For an open goal with all dependencies for a subtask done, choose **Prepare Codex request…** on that subtask. Select any messages and preview the request. Only **Approve and run Codex** starts the task. The separate **Prepare checklist…** tool works offline.

Keep a draft while the profile is busy. If the plan changes, check dependencies and preview again. Use **Stop run** for a single active request. **Recover stopped request** restores saved message choices or feedback when available and requires a new preview and approval. Follow **Review · Codex task** to the ticket for the full result, revision, acceptance and optional sharing. **Back to goal** returns to the same subtask. Acceptance leaves ticket status and dependencies unchanged.

### Supervise several tickets

Open **Agents → Codex activity** with the owner connection unlocked. The active run appears first, followed by stopped attempts across projects and work waiting for review. Check the project, ticket number and agent before acting. Select a ticket to open its Codex section. **More tickets** shows the remaining entries.

**Stop run** targets only the running request on that row. It cannot undo charges. After an interruption or an unconfirmed result, check usage first. When available, **Recover choices…** opens the saved message selection and feedback on the ticket. You can keep a local draft while another run is active. Sending requires a new preview and explicit approval.

While one ticket runs, open a second ticket assigned to a Codex agent. Choose **Prepare local draft** to select messages or write revision feedback. Choose **Keep draft** to save those choices in this window. This step does not contact the CLI or queue a run. Once the profile is idle, choose **Open draft**, then **Preview request**. Check the full disclosure before approving.

Choose **Keep preview** to leave a request open while preparing another ticket. In **Agents**, open **Codex activity** to find the ticket, then choose **Review preview** to check the details before approving. Each ticket has its own five-minute deadline and review history. Keeping a preview starts no work. **Discard preview** revokes that exact preview on the server. A newer preview on the same ticket remains valid.

With a Mac request limit, sending one request clears earlier approvals. In **Codex activity**, look for **Needs new preview**. Choose **Open draft** to recover the selected messages and revision feedback from a kept preview. Review the inputs, choose **Preview request** and approve the new request separately. When a kept preview expires, its message choices and feedback also become a draft. With no requests remaining, you can still open a draft to copy feedback.

Drafts stay in memory in the current window. Checking the connection, disconnecting or reloading clears them. Changes to the ticket, agent or prior result also discard the draft. Copy feedback you need before leaving.

The dedicated CLI profile handles one operation at a time, including previews and connection checks. There is no queue. If you try to approve another ticket while the profile is busy, wait for the active request to finish, then preview and approve that ticket again.

If the last run stopped with selected messages or revision feedback, **Recover stopped request** opens those choices, even after a restart. For an earlier attempt, open **Run history**, expand the run and choose **Recover choices from run**. Recovery needs an open ticket, an available request, the same assigned agent and a matching previous result. If you already have a draft or preview, review or discard it first. Check the current ticket and agent details in a fresh preview. Each attempt needs separate approval and may incur charges.

While a request runs, you can review, accept or share a saved result on another ticket. **Stop run** targets the specific running request. It leaves other tickets and their unexpired previews alone. Workngn records interrupted requests as failed and never restarts them automatically. Parallel runs would require separate isolated profiles and are not available in this version.

The separate **Local checklist** tool only formats selected lines on this device. It cannot call Codex or apply agent instructions.

## Start a Git review

Stop the personal server with Ctrl+C. Set `REPO` to the absolute path of a disposable checkout outside your private profiles and data.

```sh
REPO="/absolute/path/to/checkout"
./workngn-next -repo "$REPO" -listen 127.0.0.1:0 -codex-bin "$CODEX_BIN" -codex-home "$PROFILE"
```

Open the new one-time private link. The checkout and its ticket history are separate from the personal workspace. Choose **New ticket**, then **Codex**. Check the ChatGPT plan and account fingerprint. The fingerprint identifies the connection without displaying an email address. If you see the wrong account, stop here. **Check Codex** refreshes readiness without starting a model request.

<a id="choose-a-brief-or-one-file"></a>

## Choose a brief or a source edit

- **Brief** is the default. Choose **Use example** or write an invented ticket. The result is a Markdown file such as `docs/tasks/WNG-1.md`. Each ticket has its own number.
- **Edit** requires an explicit file choice. In a fresh Workngn Next clone, try a title like “Underline header navigation links on hover” and a description like “Keep other link styles unchanged.” Select the edit option and enter `site/styles.css` under **Repository paths, one per line**. To coordinate an implementation and its test, enter both repository-relative paths on separate lines.

Choose **Create ticket**. For edits, Workngn selects all files from the same Git commit. Staged, unstaged and unsaved changes are excluded. If the base changes, create another ticket at the new revision.

Choose one to four regular, non-executable, tracked `.go`, `.js`, `.ts`, `.tsx` or `.css` files with UTF-8 text, LF line endings and at most 32 KiB combined. Use a simple relative path with ASCII names. Symlinks, hidden and sensitive paths, and suspected credentials are rejected. Screening cannot guarantee that all private material is caught.

## Preview, approve and review

1. Choose **Preview request**. Workngn checks the model without submitting ticket or file text. Review the account, model, base commit, instructions and ticket. For edits, inspect every path, blob ID and line of text. Expand **Exact request text sent to OpenAI** to inspect the serialized text.
2. Choose **Cancel** to leave without submitting. Choose **Approve and run Codex** only if the disclosure and possible charges are acceptable. Approval lasts five minutes and permits one attempt. A new preview or **Check Codex** replaces it. A changed account, model or executable requires a fresh preview.
3. Review the proposed diff and commit. For edits, Workngn checks the complete replacement text for every file. It creates a separate local Git branch and does not run project tests or scripts. Treat the change as untrusted and check it before using it.
4. Choose **Accept result** and confirm to record the exact review locally. This does not merge the branch, push code or publish a pull request. Use `git branch --list 'workngn/*'` to inspect the local branches.

### Coordinated changes

One approval sends all selected files in one request. A context file can stay unchanged. Workngn requires an ordered replacement for every selected path, with at most 32 KiB of source in total. It refuses incomplete responses, unexpected paths and entirely unchanged work. Review the whole diff, including tests, before accepting the single commit. A revision sends the previous complete proposal and your feedback for fresh approval. Its diff still compares against the original base.

After acceptance you can [preview the coordinated edit](../cmd/workngn-publish/README.md) against a GitHub base. The preview shows changed files and unchanged context. Publishing coordinated edits is disabled. Keep the local checkout, Git objects and private data together for later review. Back up your project data before upgrading. Older builds cannot open history containing these multi-file tickets.

## Stop, recover or disconnect

- **Stop run** requests cancellation. Submitted usage can still count. If the connection drops, the run times out or the server stops, inspect the ticket, local branches and provider usage before approving another request. Workngn never retries a model request automatically.
- If a private link expires or the browser loses access, stop Workngn with Ctrl+C and restart it for a fresh link. If readiness fails, check the CLI version, ensure no process holds the private profile and repeat the sign-in command with the server stopped. Custom profiles, unsupported settings and API key accounts are refused.
- **Mac app.** Save drafts, then choose **Agents → Manage Codex → Disconnect** to reopen offline. Quitting also ends owner access. Either action invalidates pending approvals and stops active runs. Saved results and the dedicated CLI sign-in remain on disk. Connect again to review unshared results. [Back up the personal data folder](../README.md#personal-data-and-recovery) with the app closed. Exclude the adjacent `mac-codex` folder.
- **Browser app.** To disconnect, stop Workngn with Ctrl+C. Restart using `./workngn-next` for personal work or `./workngn-next -repo "$REPO"` for Git review without Codex flags. This invalidates pending approvals and the old browser session. The CLI retains its dedicated sign-in. Reopen with Codex enabled and use the new private link to review edits or accept a Codex result.

## What is stored locally?

**Personal workspace.** The unencrypted `personal.json` includes project messages, agent profiles, assignment, selected message references, feedback, results and decisions. Other local clients can read the workspace and see task status. The app requires an unlocked owner session to view unshared Codex output. That restriction does not protect the file from someone with filesystem access. Shared replies become ordinary messages visible throughout the local workspace. Never include the dedicated CLI profile or private links in a workspace backup.

**Git review.** Local clients can read brief tickets and their diffs. For a file edit, a locked client sees only the ticket ID, status and a locked placeholder. The unlocked owner can inspect the edit. The source and proposed changes live in Git. Workngn rebuilds the edit diff from Git rather than saving it in ticket history. The local ticket data still contains the title, description, path and revision identifiers. Keep it private.

Keep generated branches and [back up the checkout and ticket data together](../README.md#try-a-local-review). The browser access check cannot protect a compromised computer, browser or CLI.
