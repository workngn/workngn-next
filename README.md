# Workngn Next

**The all-in-one workspace for people and agents.**

We’re building an open-source desktop and web app where a conversation can become a task, a person or agent can take it on, and the result comes back to the thread. Start on your own computer. The personal workspace runs offline after setup. A separate [two-person staging test](#shared-workspace-staging-test) exercises team access. There is no hosted service or signup.

Workngn Next is a new implementation. The [original project](https://github.com/workngn/workngn) remains available separately.

**Early development.** There is no public release yet. Use sample data on a trusted computer. Keep credentials and sensitive work out of this preview.

## Start a personal workspace

On macOS or Linux, install Go 1.27. Unpack the [source ZIP](https://github.com/workngn/workngn-next/archive/refs/heads/main.zip) and open a terminal in the top-level folder containing `main.go` and `go.mod`. No Git checkout, account or subscription is required.

- **Mac app.** On macOS 13 or later with the Xcode command line tools, follow the [Mac build guide](desktop/macos/README.md#build-locally). Open the app and start with the Book club example below.
- **Browser.** Start the local server with these commands.

```sh
go build -o workngn-next .
./workngn-next
```

Open the address printed in the terminal, usually `http://127.0.0.1:8787/`. If that port is busy, run `./workngn-next -listen 127.0.0.1:0` and open the new address. Keep the terminal open.

1. Create a project called **Book club**. Its first channel is **#general**.
2. Send “Choose a meeting place” and reply in the thread with “Check wheelchair access.”
3. Create a ticket from the message. Set the priority to **High**, leave the ticket unassigned and find it on the project board.
4. On the saved ticket, choose **Create and assign an agent…**. Name your planner, enter a role and choose **Local demo** for assignment only. If you already have profiles, choose one in **Edit ticket**. Check **Activity** on the ticket for changes to assignment, status and priority.
5. Open the project and choose **Search project messages** or press Command-K on Mac or Ctrl-K elsewhere. Search for “wheelchair” and open the matching reply. Use the arrow keys and Enter to navigate results. Search covers posted messages in this project and keeps the query in this tab.

Assignment records who should handle the work. It never starts a provider or incurs a charge.

**Share ticket progress.** Open a personal ticket linked to a message and choose **Share progress…**. Check the destination and the exact reply before choosing **Post reply**. The reply includes the ticket ID, status and assignment, with a link to that ticket. The original message, description, drafts and approvals stay out of the reply. Editing a ticket never posts automatically. Use **View last update** to return to the reply. You can share again when the status or assignment differs from the last update. Earlier builds may reject a workspace containing progress replies.

**Catch up on a personal channel.** The channel count includes all posts and replies since you last marked it read, including your own posts from any window. Choose **First new** to jump to the first message or follow the reply link to a specific thread. **Mark channel read** covers the whole channel through the latest message in the displayed count. A newer post stays new. Opening a channel or thread never clears the count.

The personal workspace remembers one message ID per channel across windows and restarts. When opening older data, Workngn starts with existing messages read and saves that starting point on the next workspace change. Back up your data before upgrading. Earlier builds may reject a workspace saved with read positions.

**Try an offline checklist.** On the linked ticket, choose **Choose messages** under **Local checklist**. Select lines to turn into tasks and open questions. Preview the selection, approve creation and review the result. You can revise the selection or add a planning note before accepting. **Share in original thread** posts a reply from you with a link to the ticket. This is a fixed formatting tool. It runs without a model or network access.

**Estimate a personal ticket.** In **New ticket** or **Edit ticket**, enter 0–999 whole story points or leave the field blank. Zero counts as estimated. Clear the field to remove an estimate. **Activity** records each change. The sprint plan, active sprint and backlog review show the selected total and the number of unestimated tickets, including Done tickets. Search only changes which choices you see. If another window changes an estimate, reopen the editor or review before saving. **Sprint history** keeps the estimates at completion. Earlier sprints without a snapshot show that estimates were not recorded.

**Plan a sprint.** In a personal project, open **List** or **Board** and choose **Plan sprint**. Give it a name and goal, optionally set a target date, then select existing tickets. Each project can have one planned or active sprint. You can save an empty plan and add tickets later. Before you start, **Edit sprint** changes membership without changing ticket statuses or removing tickets from the project.

Choose **Start sprint** after adding at least one ticket. Open **Sprint tickets** to check progress and jump to a ticket. The count includes the whole sprint even when the list or board is filtered. The target date is for reference only. Nothing starts or completes automatically.

**Refine an active sprint.** Open **Backlog** to compare remaining tickets with unplanned work. Search by ID or title and press Enter to focus the first match. Use Space to add or remove a ticket. Selections survive changes to the search. Done tickets stay in place and the sprint must keep at least one ticket. Choose **Review changes**, then **Apply changes** to save without changing statuses or assignments. **Sprint tickets** shows when each ticket was added or removed. **Sprint history** keeps these changes after completion.

Choose **Complete sprint** to review the result. If work is unfinished, leave those tickets outside a sprint or move them together to a new planned sprint. **Sprint history** keeps the completion counts even if tickets reopen. If another window changed the sprint or ticket list, copy your edits before closing and refreshing. Back up the workspace before upgrading. Earlier builds may reject files containing sprints, scope changes or story points.

**Split the work.** Under **Plan subtasks**, choose **From accepted checklist** or **Start blank plan**. For the book club, assign “Choose a meeting place” to yourself and make “Check wheelchair access” depend on it. Questions stay separate. Review the titles, assignments and dependencies, then choose **Create subtasks** once. Cancel discards the draft.

You can save one plan of 1–20 tasks per open parent ticket in a personal or checkout workspace. New tickets start in the backlog with the parent’s priority and link to its original conversation, if any. The message still opens the parent. You can edit individual tickets and change assignments. Mark the first task **Done** to see the second become **Ready** on the parent. This tracks progress only. A provider request still needs separate approval.

**Group existing tickets.** On an open ticket outside a plan, choose **Use existing tickets**. This option appears when the same project has another standalone ticket. Search by title or ID, choose 1–20 tickets and select **Review selection**. Check the names, statuses and priorities before choosing **Link tickets**. Completed standalone tickets count toward progress. A ticket can belong to only one plan, including completed plans. You can change dependencies later, but membership is fixed. Linking preserves each ticket and its original conversation without starting work.

**Change the order of work.** On a parent ticket with at least two subtasks, choose **Edit dependencies**. Open **Depends on** for a subtask, pick which other tasks in this plan must finish first and review the changes. Choose **Save dependencies**. Loops are blocked. If another window changed the plan, a ticket or an assigned agent, close the editor and refresh before trying again. Changing a dependency updates readiness without reopening tickets or starting work.

**Supervise goals.** In a project, choose **Goals** beside **List** and **Board**. This view includes every saved plan in the project, regardless of ticket filters. Check who owns each task and follow the links to blockers, reviews or stopped attempts. When the same agent has several ready tasks, open a ticket to change its priority or assignment. Ready means the dependencies are done. You still choose whether to start work. Finishing all subtasks leaves the parent open for your decision. Reopening a dependency flags affected work without changing other ticket statuses.

**Find independent work.** In a project with a plan, choose **List** or **Board** and set **Subtasks** to **Ready** or **Waiting**. Ready shows unfinished subtasks with no open dependencies. Waiting shows the tickets that still need to finish. Use the ticket IDs to open a blocker or the parent. Combine this filter with search, assignee, priority and status. Choose **Any** to include ordinary tickets and finished tasks. In **Agents**, check the same links under **Assigned tickets**. Reopening a dependency updates other open views without starting or approving a run.

**Find work for a goal.** In a personal project, choose a **Linked goal** to see its subtasks. Combine **Assignee** with **Blocking others** and **Ready** to find work you can do now that will unblock another ticket. **Has dependencies** includes subtasks whose prerequisites are already done. **No dependencies** finds subtasks with no prerequisites. If nothing matches, press Enter in Search to focus **Show all subtasks** for that goal. Press Enter again to clear the other filters.

**Save a ticket view.** In a personal project, choose **Board** or **List**, set the filters and choose **Save view…**. Review the search text before naming the view. Anyone with access to the local workspace or its backups can read it. Open **Saved views** in the same project to apply, rename or delete a view, including after a restart. Opening a view changes only this tab. A saved view follows the goal through title changes and uses the latest dependencies and assignments. To keep different filters, save a new view. Deleting a view leaves tickets and current filters in place.

Back up your personal workspace before upgrading. Earlier builds may reject files containing saved views.

**Catch up across projects.** Open **Inbox → Messages** to find channels with new posts or replies. Each channel shows up to three links, covering the first new message, first new thread reply and latest activity. Follow a link to that exact post or reply. Use **Next new** to keep reading and **Back to messages** to return. **Mark channel read** covers all posts and replies in that channel through the displayed count, including ones between the previews. The Inbox sidebar badge still counts ticket decisions only.

**Follow work across projects.** Open **Inbox** for reviews, stopped tasks and accepted results awaiting a reply. Running tasks appear separately. Choose the result to open the relevant part of its ticket or **Thread** to see the original message. Accepting and sharing still happen on the ticket. To open a private Git review, use **Project workspace** in the Mac Git window for that checkout.

**Use your own tool.** On an open personal ticket, choose **Prepare handoff** to review and copy a prompt. Paste an answer yourself, revise it and decide whether to share it in the original thread. Anyone with local workspace access can read saved prompts and answers before you share them. See [manual handoff](docs/manual-handoff.md).

**Optional personal Codex tasks.** [Connect on Mac](docs/codex.md#connect-in-the-mac-app) or [start a browser owner session](docs/codex.md#prepare-a-dedicated-profile). Assign an open ticket to a Codex profile and review the exact disclosure before deciding whether to send it to OpenAI. No Git checkout is needed. Usage or charges may apply. A [Git review](#try-a-local-review) is a separate workflow.

The [Mac desktop preview](desktop/macos/README.md) starts offline every time. Its optional Codex setup has been tested with a simulated CLI. To connect, choose **Agents → Set up Codex**. Save drafts before switching modes. The app and browser server share the default personal data folder. Quit one before starting the other.

### Personal data and recovery

Use a trusted single-user computer. Workngn listens on IPv4 loopback and checks the browser origin. Other local processes and users on the same machine can reach the workspace. There is no local sign-in. Files are stored as unencrypted JSON. Never put passwords or provider credentials in messages or agent instructions. Personal Codex results are saved locally with the workspace. Before sharing, the app shows their text only to the unlocked owner. Anyone with access to the data file can read it. After sharing, anyone with local workspace access can read the reply.

Quit the Mac app or press Ctrl+C in the browser server’s terminal to stop. After the first change, the default data file is `personal.json` inside the following folder.

- macOS uses `~/Library/Application Support/workngn-next/personal/`.
- Linux uses `$XDG_CONFIG_HOME/workngn-next/personal/` or `~/.config/workngn-next/personal/` when that variable is unset.

On Mac, [restore a personal backup in a separate offline window](desktop/macos/README.md#restore-a-personal-workspace-into-a-new-folder). The original workspace stays in place.

Use `-data "/absolute/path/to/private-folder"` to choose a different folder. Keep it outside the application and any repository. Stop the app before copying the whole folder to a private backup. To test a restore, copy the backup into a fresh private folder, preserve owner-only file permissions and launch with `-data` pointing to the copy. Check the project, conversation, ticket link and agent assignment before replacing existing data. Never combine two workspace files. If the app detects an outside change, stop and inspect both copies before continuing.

Back up the data **before** changing builds. Test the restore on a disposable copy. After linking existing tickets, builds without this feature will reject that workspace. Older builds may also reject the `plans` or `ticketActivity` fields or newer checklist, manual handoff and Codex result history. Existing tickets start recording changes to assignee, status and priority after the update. Earlier changes are unknown. To roll back, use the older build with a separate copy of its matching pre-update backup. Keep the newer data so you do not lose later work. Back up the data folder separately from the dedicated Codex profile.

## Shared workspace staging test

The [two-browser walkthrough](hosted/BROWSER.md#try-two-people-locally) runs separately from the personal app. It uses a temporary PostgreSQL database, local HTTPS and two test identities. The owner invites a member who opens the workspace in a second browser at phone width. They reply, make a ticket from the conversation, compare conflicting edits and verify that removing access clears the member’s view.

The test uses synthetic data. It does not share your personal projects or provide a hosted account. Running the staging client outside the test requires an operator to configure [identity verification and storage](hosted/BROWSER.md#mount-the-client). See the [roadmap](docs/roadmap.md) for remaining team and hosting work.

## Try a local review

In the Mac app, choose **File → Open Git Checkout…** to keep your personal workspace open while you review a project. Before running the demo, you can [hand off up to eight committed files to your own tool](desktop/macos/README.md#hand-off-files-to-your-own-tool), review the resulting diff and accept the commit locally.

For the browser workflow, stop the personal server and use macOS or Linux with Go 1.27 and Git. Start from a fresh disposable checkout.

```sh
git clone https://github.com/workngn/workngn-next.git
cd workngn-next
go run . -repo "$PWD"
```

Paste `http://127.0.0.1:8787/` into your browser’s address bar. Choose **Use example**, create the ticket and run the local brief writer. Review the diff and accept the commit. Inspect the resulting branches with `git branch --list 'workngn/*'`.

The demo adds a Markdown task brief to a new local branch based on the current commit. The brief includes your ticket text, so use sample data. Your active branch, staged changes and uncommitted files stay in place. Accepting records your decision without merging or pushing. The demo does not call a provider.

The built-in brief writer runs one job at a time by default. On Mac you can [enable two offline Git jobs](docs/offline-jobs.md) at startup and stop or review each ticket separately.

**Optional Codex review.** The [Mac checkout window](docs/codex.md#review-one-file-in-the-mac-app) can use an existing Workngn sign-in for a supervised edit of one to four tracked files. The browser supports the same selection and can also request briefs. The combined source limit is 32 KiB. Coordinated edits stay local. Review the full committed text before sending it to OpenAI. An approved run may use ChatGPT allowance or credits and incur charges. Read [Codex setup, costs and limitations](docs/codex.md) first. [Claude Code](docs/claude.md) detection checks installation only.

Stop with Ctrl+C. Restart with the same checkout to reopen its ticket history. Workngn saves it outside the checkout in the user configuration directory under `workngn-next`. To choose another location, pass `-data` with a private folder outside the checkout.

With `-repo`, the root address opens review. The same address followed by `/workspace/` opens a separate workspace for this checkout. It saves conversations, tickets and agent profiles in `workspace.json` beside the review history. Personal data stays separate. Assigning a workspace ticket does not create or run a review ticket. Use **Create Git review** on an open project ticket to copy its title and description to the Git backlog. [Return to the project ticket and share an acceptance summary](desktop/macos/README.md#link-a-project-ticket-to-git) only when you choose.

[Recover a Git workspace on Mac](desktop/macos/README.md#recover-a-git-workspace). Keep the generated branches. Back up the checkout with its Git history and the entire matching data folder, including `state.json` and any `workspace.json`, together while the server is stopped. Workngn checks saved reviews against their Git commits on startup. If a commit is missing, restore the matching Git history before reopening the project.

Use a trusted computer and a regular, non-bare checkout with at least one commit. The server listens on IPv4 loopback. Local processes can access the demo and brief tickets. Codex operations and file edit details require an unlocked owner session.

## Development priorities

[The first personal workspace journey](https://github.com/workngn/workngn-next/issues/47) starts with an empty workspace, a project and a conversation. It should work offline without a repository, a provider account or a subscription. We also test a software project by using Workngn to develop itself.

### Build Workngn with Workngn

The coding workflow starts with a clean checkout and ends with a useful change that has passed review. See [how to hand off a file](cmd/workngn-handoff/README.md) and [how to publish an accepted change](cmd/workngn-publish/README.md).

1. [Create a ticket and review a local Git change](https://github.com/workngn/workngn-next/issues/1). A deterministic example exercises the workflow without a provider account.
2. [Run a real coding agent](https://github.com/workngn/workngn-next/issues/2). Show the chosen provider, scope and possible charges before starting.
3. [Publish the accepted commit as a draft](https://github.com/workngn/workngn-next/issues/3). Put the checks and merge result back on the ticket.
4. [Prove that work survives interruption and revision](https://github.com/workngn/workngn-next/issues/4).

The [milestone](https://github.com/workngn/workngn-next/milestone/1) tracks progress. An example run alone does not complete it.

## Design commitments

- The owner's working tree stays intact. Each run gets its own Git history.
- The reviewer can see the proposed changes and the exact commit. Acceptance, publication and merge are separate decisions.
- A coding agent never needs the maintainer's GitHub credentials.
- A failed or interrupted task must leave a clear recovery path.

See the [public roadmap](docs/roadmap.md) for setup, team workflows, the hosted beta and production readiness.

## Participate

Read [Contributing](CONTRIBUTING.md) to propose work, [Security](SECURITY.md) to report a vulnerability and [the AGPL-3.0 license](LICENSE) for the terms.
