# Review a Codex brief or a single-file edit

Start with the [local demo](../README.md#try-a-local-review) if you want to review a Git change without a provider or account. Codex is optional and off by default.

**What leaves your computer?** Approval sends the displayed instructions and ticket to OpenAI. For a file edit, the request also contains the complete committed file, its path, the base commit and the Git blob ID. Review the entire request for sensitive data. Only share material you’re allowed to send. Workngn gives the CLI an empty working directory without project tools.

**What can it cost?** A request can use ChatGPT plan allowance or credits and may incur charges. Workngn cannot estimate your remaining allowance. This workflow refuses API key billing. Stopping after submission cannot undo usage.

## Prepare a dedicated profile

Use a trusted single-user Mac or Linux desktop with a browser, Go 1.27, Git and a regular checkout with a first commit. Run these commands in an interactive terminal at the root of the Workngn Next checkout. Stop any other Workngn process using the same data directory first.

Detection on PATH only reports that the executable exists. Workngn uses a separate profile so you can choose the account and review the plan before a run. It does not import your regular CLI sign-in.

Choose a trusted Codex executable outside the checkout. The adapter recognizes `0.180.0` and `0.180.0-alpha.5.1` and checks the CLI protocol and settings. A wrapper that depends on a shell-specific Node installation may fail because the CLI receives a minimal environment. In that case, set `CODEX_BIN` to the absolute path of the native executable.

```sh
REPO="$(pwd -P)"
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
go run . -repo "$REPO" -codex-bin "$CODEX_BIN" -codex-home "$PROFILE" -codex-login
```

The CLI opens ChatGPT sign-in in your system browser if needed. Complete it within five minutes. The command exits after confirming the account. Only the CLI manages sign-in data. Keep the profile private and out of Git, shared folders and ticket backups.

## Start an owner session

```sh
go run . -repo "$REPO" -codex-bin "$CODEX_BIN" -codex-home "$PROFILE"
```

Open the **private link** printed in the terminal within five minutes. It works once. Anyone who obtains it before you could approve spending. Keep it out of screen shares, recordings, chat and logs. The ordinary loopback URL cannot unlock Codex. Keep the browser session private.

Choose **New ticket**, then **Codex**. Check the ChatGPT plan and account fingerprint. The fingerprint identifies the connection without displaying an email address. If you see the wrong account, stop here. **Check Codex** refreshes readiness without starting a model request.

## Choose a brief or one file

- **Brief** is the default. Choose **Use example** or write an invented ticket. The result is a Markdown file such as `docs/tasks/WNG-1.md`. Each ticket has its own number.
- **Edit** requires an explicit file choice. In a fresh Workngn Next clone, try a title like “Underline header navigation links on hover” and a description like “Keep other link styles unchanged.” Select **Edit one tracked file instead of writing a brief** and enter `site/styles.css` as the path from the repository root.

Choose **Create ticket**. For edits, Workngn selects the file from the current Git commit. Staged, unstaged and unsaved changes are excluded. If the base changes, create another ticket at the new revision.

Choose a regular, non-executable, tracked `.go`, `.js`, `.ts`, `.tsx` or `.css` file with UTF-8 text, LF line endings and at most 32 KiB. Use a simple relative path with ASCII names. Symlinks, hidden and sensitive paths, and suspected credentials are rejected. Screening cannot guarantee that all private material is caught.

## Preview, approve and review

1. Choose **Preview request**. Workngn checks the model without submitting ticket or file text. Review the account, model, base commit, instructions and ticket. For edits, inspect the path, blob ID and every line of the file. Expand **Exact request text sent to OpenAI** to inspect the serialized text.
2. Choose **Cancel** to leave without submitting. Choose **Approve and run Codex** only if the disclosure and possible charges are acceptable. Approval lasts five minutes and permits one attempt. A new preview or **Check Codex** replaces it. A changed account, model or executable requires a fresh preview.
3. Review the proposed diff and commit. For edits, Workngn treats the response as replacement text for the selected file. It creates a separate local Git branch and does not run project tests or scripts. Treat the change as untrusted and check it before using it.
4. Choose **Accept result** and confirm to record the exact review locally. This does not merge the branch, push code or publish a pull request. Use `git branch --list 'workngn/*'` to inspect the local branches.

## Stop, recover or disconnect

- **Stop run** requests cancellation. Submitted usage can still count. If the connection drops, the run times out or the server stops, inspect the ticket, local branches and provider usage before approving another request. Workngn never retries a model request automatically.
- If a private link expires or the browser loses access, stop Workngn with Ctrl+C and restart it for a fresh link. If readiness fails, check the CLI version, ensure no process holds the private profile and repeat the sign-in command with the server stopped. Custom profiles, unsupported settings and API key accounts are refused.
- To disconnect, stop Workngn with Ctrl+C. Restart using `go run . -repo "$REPO"` without Codex flags. This invalidates pending approvals and the old browser session. The CLI retains its dedicated sign-in. Reopen with Codex enabled and use the new private link to review edits or accept a Codex result.

## What is stored locally?

Local clients can read brief tickets and their diffs. For a file edit, a locked client sees only the ticket ID, status and a locked placeholder. The unlocked owner can inspect the edit. The source and proposed changes live in Git. Workngn rebuilds the edit diff from Git rather than saving it in ticket history. The local ticket data still contains the title, description, path and revision identifiers. Keep it private.

Keep generated branches and [back up the checkout and ticket data together](../README.md#try-a-local-review). The browser access check cannot protect a compromised computer, browser or CLI.
