# Use your own tool for a personal ticket

Manual handoff works in the personal browser workspace and Mac app. It needs no account or Git checkout. You decide whether to use another tool. Workngn never launches it, signs you in, sends a request or reads the clipboard.

## Prepare a prompt

1. Open a ticket that is still in progress or waiting for review, or choose one from the backlog. Under **Manual handoff**, select **Prepare handoff**.
2. If the ticket came from a conversation, choose up to five messages from that thread. None are selected by default. Check the ticket title and description too. Creating a ticket from a message can put its first line in the title.
3. Select **Preview prompt**. Read the entire text, including any assigned agent’s name, role and instructions. Cancel and edit the ticket or agent if it contains private information.
4. Choose **Copy prompt** to write that exact text to your clipboard. If the browser blocks clipboard access, use the device’s copy command on the selected text. Clipboard history and syncing may keep a copy.
5. If you use another tool, open it independently. Check its account, privacy settings, permissions and charges before pasting anything.

## Review an answer

Paste the answer into Workngn yourself. Check for sensitive information and select **Save for review**. Use plain text up to 15,000 characters. Workngn labels the answer **User supplied, unverified**. It cannot verify the source or accuracy.

**Anyone with access to the local workspace can read saved prompts and answers, even before acceptance.** The app stores them unencrypted with the ticket and agent details. Only saved versions survive restart. Nothing appears as a thread reply until you share it.

- To request changes, choose **Prepare revision**. The next prompt includes your feedback, the previous answer and the messages you select this time. Saving the new version preserves earlier answers and prompts.
- To finish, choose **Accept answer** and confirm **Accept locally**. This ends revisions for the handoff. If the ticket or profile changed, review the new context before preparing another version.
- On a linked ticket, **Share answer in thread** shows the exact reply and its attribution. **Post reply** shares it once under your name in the original thread.

A stale preview cannot replace newer work. Keep a copy of any unsaved answer, close the dialog, refresh the ticket and review the latest version before continuing.

## Hand off an implementation and its test

Use the [Mac Git checkout window](../desktop/macos/README.md) for a Git ticket. Select up to eight tracked, regular Go, JavaScript, TypeScript, TSX or CSS files, each up to 32 KiB. For example, select an implementation and its test together. Read the task, destination, revision and full contents of every file before confirming. Workngn screens for common sensitive names and text. You still need to check for private information yourself.

Open only the displayed `files` folder in your editor. Each ticket has its own private working copy containing `TASK.txt` and the chosen files from one commit at their original relative paths. Staged and unstaged edits stay in the checkout. The copy has no Git metadata, hooks, configuration or other project files. It may lack dependencies needed to run tests. Your editor or external tool retains its own permissions, account and costs.

Edit one or more of the chosen files. Leave `TASK.txt` and the folder structure intact. Remove editor backups and temporary files before review. Review creates a local branch and shows the complete diff of changed files. Unchanged files can serve as context. If the copy changes, review it again. If the checkout moves to another commit, preserve your edits and start a fresh ticket against that revision.

Acceptance records the exact reviewed commit locally. It leaves your checkout and index untouched. Reopen the ticket to resume a prepared copy or review. Cancellation preserves files and branches. After an interruption, inspect the partial folder before starting a new ticket. Only a separate [publisher command](../cmd/workngn-publish/README.md) can open a GitHub draft from an accepted Mac handoff. Review the entire contents of each changed file and every selected path in the commit message before approving publication.

The [standalone handoff command](../cmd/workngn-handoff/README.md) also supports up to eight selected files. Its decisions stay local and are ineligible for publication through Workngn.
