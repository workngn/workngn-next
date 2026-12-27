# Review a Codex brief locally

Codex is optional and off by default. This experimental integration asks Codex for one Markdown task brief. Workngn writes the answer to a separate local Git branch for review. The CLI gets an empty working directory and no project tools. It cannot edit the checkout through this workflow.

**Approving sends the displayed instructions and ticket text to OpenAI.** A request can use ChatGPT plan allowance or credits and may incur charges. Workngn does not estimate your remaining allowance. It refuses API key billing. Use invented ticket text for your first test. The [local demo](../README.md#try-a-local-review) needs no provider account.

## Prepare a dedicated profile

Use a trusted single-user Mac or Linux desktop with a browser, Go 1.27, Git and a regular checkout with a first commit. Run these commands in an interactive terminal at the root of the Workngn Next checkout. Stop any other Workngn process using the same data directory first.

Choose a trusted Codex executable outside the checkout. The adapter recognizes `0.180.0` and `0.180.0-alpha.5.1` and checks the CLI protocol and settings. A wrapper that depends on a shell-specific Node installation may fail because the CLI receives a minimal environment. In that case, set `CODEX_BIN` to the absolute path of the native executable.

```sh
REPO="$(pwd -P)"
CODEX_BIN="$(command -v codex)"
PROFILE="$HOME/.workngn-next-codex"
"$CODEX_BIN" --version
```

Check the path and version before continuing. Choose a new profile path with an existing parent, outside both the checkout and the Workngn data directory. Workngn creates the private directory. Never point it at your usual Codex home or copy credentials into it.

```sh
go run . -repo "$REPO" -codex-bin "$CODEX_BIN" -codex-home "$PROFILE" -codex-login
```

The CLI opens ChatGPT sign-in in your system browser if needed. Complete it within five minutes. The command exits after confirming the account. Only the CLI manages sign-in data. Keep the profile private and out of Git, shared folders and ticket backups.

## Start and approve one ticket

```sh
go run . -repo "$REPO" -codex-bin "$CODEX_BIN" -codex-home "$PROFILE"
```

1. Open the **private link** in the terminal within five minutes. It works once. Anyone who obtains it before you could approve spending. Keep it out of screen shares, recordings, chat and logs. The ordinary loopback URL cannot unlock Codex. Keep the browser session private.
2. Choose Codex when creating a ticket. Check the plan and account fingerprint. The fingerprint identifies the connection without displaying an email address.
3. Choose **Preview request**. Review the instructions, exact ticket text, model, account and base commit. This check prepares a session without sending the ticket text. A new preview or **Check Codex** replaces the previous approval opportunity.
4. Choose **Approve and run Codex** only if you agree to the request and possible charges. Approval expires after five minutes and permits one attempt. A changed account, model, executable, ticket or base commit requires another preview.
5. Inspect the proposed `docs/tasks/WNG-1.md` file for the first ticket. Each ticket has its own number. The local commit records Codex as its source. **Accept result** records the reviewed commit locally. No merge or publication takes place.

## Stop, recover or disconnect

- **Stop run** requests cancellation. Submitted usage can still count. If the connection drops, the run times out or the server stops, inspect the ticket, local branches and provider usage before approving another request. Workngn never retries a model request automatically.
- If a private link expires or the browser loses access, stop Workngn with Ctrl+C and restart it for a fresh link. If readiness fails, check the CLI version, ensure no process holds the private profile and repeat the sign-in command with the server stopped. Custom profiles, unsupported settings and API key accounts are refused.
- To disconnect Workngn, stop it with Ctrl+C. Restart using `go run . -repo "$REPO"` without Codex flags. The saved ticket history remains readable. Restart with Codex enabled and unlock the owner session to accept a pending Codex review. Stopping the server invalidates browser access and pending approvals. The CLI retains its separate sign-in for later use.

The loopback workspace still allows local clients to read tickets and reviewed files. Owner approval protects provider operations. It does not protect against a compromised computer, browser or CLI. Keep the generated branches and back up the Git history and ticket data together.
