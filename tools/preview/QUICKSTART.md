# Workngn Next local preview

Use only a build you made or trust. These test archives have no release signature or notarization. Keep your system protections enabled.

## Mac app in the Apple silicon ZIP

On macOS 13 or later, use a trusted test account with invented data. If you have existing work, back it up before opening another version. Quit any running copy, including the browser server. Extract the ZIP into a fresh folder and open **Workngn Next.app**. Stop if macOS cannot verify or open the app. Leave system protections enabled.

Start offline without Go, Git or sign-in. Create a project, post in **#general**, create a ticket from a reply and restart to check your work. Use **File → Back Up Workspace…** to save a private copy before updating. **File → Check Workspace Backup…** checks the backup without restoring it. For optional Git review, choose **File → Open Git Checkout…** and select a disposable repository. Leave Codex disconnected for offline tests.

## Open your own workspace in a browser

On a trusted computer, open a terminal in the extracted folder. You need a browser. This path works offline without Git, Go, an account or provider software.

```sh
./workngn-next
```

Open the printed address. If the default port is busy, run `./workngn-next -listen 127.0.0.1:0` and open the address it prints.

Create a project and post “Choose a venue” in **#general**. Reply in the thread, then create a ticket from the message. Set its priority and assign it to yourself. Try saving an agent and assigning the ticket to it. Assignment records a plan only. It cannot start a provider or spend money.

To try the offline tool, open the linked ticket, choose messages under **Local checklist**, preview the selection and approve creation. Review and accept the checklist. Sharing it with the original thread is optional.

To turn a checklist into tickets, choose **From accepted checklist** under **Plan subtasks**. You can also **Start blank plan**. Edit up to 20 tasks, assign them and choose dependencies before selecting **Create subtasks**. Dependencies are fixed after saving. Track progress on the parent ticket. In **Board** or **List**, filter **Subtasks** by **Ready** or **Waiting**. Follow a blocker link to see which ticket needs to finish. **Agents** shows the same links under **Assigned tickets**. No assignment runs a tool.

**Codex is optional.** This command starts the offline browser workspace. The Mac app starts offline too and offers **Agents → Set up Codex**. Quit one before opening the other. They share the default personal data folder. For a supported CLI and dedicated profile, follow the [owner setup guide](https://github.com/workngn/workngn-next/blob/main/docs/codex.md) matching your build. A personal request sends approved task and profile text, optional messages and revision context to OpenAI. It may use plan allowance or credits and incur charges. Never share the private terminal link.

Use invented data. The browser connects over IPv4 loopback. Other processes and users on this computer can reach the workspace. Data is unencrypted. Keep credentials out of messages and instructions. Personal Codex results are saved in the same data file. The app limits unshared results to an unlocked owner, but anyone able to read the file can see them. Sharing posts the full result as an ordinary local message.

### Restart, back up and restore

Press Ctrl+C to stop. Run the same command to resume. After your first change, `personal.json` lives under `workngn-next/personal` in your user configuration folder. On macOS this starts at `~/Library/Application Support`. On Linux it starts at `$XDG_CONFIG_HOME` or `~/.config`. You can choose a separate private folder with `-data "/absolute/path/to/private-folder"`. Use the same folder each time.

Stop the app before backing up the folder or changing versions. Keep the backup and your previous installation. Extract the verified replacement into a new directory. Restore a private copy of the backup with owner-only permissions, run the new binary with `-data` pointing to the copy and verify the saved ticket, thread and assignment.

Keep the dedicated CLI profile separate from data backups. Older builds may reject files containing newer checklist or task results. To roll back, use a separate copy of the backup made before updating. Keep the newer data for later recovery.

## Optional code review

Stop the personal server first. This workflow needs Git and a disposable Git checkout with at least one commit. Its root page is the review screen. The `/workspace/` page has its own checkout-specific data, separate from the personal workspace. Workspace assignments do not start reviews.

From the extracted folder, substitute absolute paths for your own checkout and a new private data folder outside it. Keep the data folder outside this installation as well.

```sh
./workngn-next -repo "/path/to/checkout" -data "/path/to/private-data"
```

Paste the printed loopback address into your browser. If the default port is busy, add `-listen 127.0.0.1:0` to use a free port. Use invented text on a trusted machine. Other local processes can access demo tickets.

Choose **Use example**, create a ticket and choose **Run demo**. Inspect the Markdown brief in the diff and accept the commit. In the checkout, `git branch --list 'workngn/*'` shows the local branch. Your current branch stays in place. Accepting does not merge or publish.

Press Ctrl+C to stop. Reuse both paths to resume. Before updating, stop the app and back up the checkout including Git history and the matching data folder together. Extract the verified replacement into a fresh folder, run it with the same paths and check your saved ticket. Keep the old installation and backups until you have verified the update.

The separate handoff and GitHub publishing commands are optional. Read `./workngn-handoff prepare -h` and `./workngn-publish -h` before using them. Publishing may send code and ticket text to GitHub.
