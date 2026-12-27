# Workngn Next

**The all-in-one workspace for people and agents.**

We’re building an open-source desktop and web app where a conversation can become a task, a person or agent can take it on, and the result comes back to the thread. Start on your own computer. Shared workspaces and optional hosting are part of the [product roadmap](docs/roadmap.md).

Workngn Next is a new implementation. The [original project](https://github.com/workngn/workngn) remains available separately.

**Early development.** There is no release yet. Use a disposable checkout for development. Keep your existing project data and credentials separate.

## Try a local review

Use macOS or Linux with Go 1.27 and Git. Start from a fresh copy.

```sh
git clone https://github.com/workngn/workngn-next.git
cd workngn-next
go run . -repo "$PWD"
```

Paste `http://127.0.0.1:8787/` into your browser’s address bar. Choose **Use example**, create the ticket and run the local brief writer. Review the diff and accept the commit. Inspect the resulting branches with `git branch --list 'workngn/*'`.

The demo adds a Markdown task brief to a new local branch based on the current commit. The brief includes your ticket text, so use sample data. Your active branch, staged changes and uncommitted files stay in place. Accepting records your decision without merging or pushing. The demo does not call a provider.

**Optional Codex review.** With a dedicated CLI profile, request a brief or a proposed edit to one tracked file. Review the full committed text before sending it to OpenAI. An approved run may use ChatGPT allowance or credits and incur charges. Read [Codex setup, costs and limitations](docs/codex.md) first. [Claude Code](docs/claude.md) detection checks installation only.

Stop with Ctrl+C. Restart with the same checkout to reopen its ticket history. Workngn saves it outside the checkout in the user configuration directory under `workngn-next`. To choose another location, pass `-data` with a private folder outside the checkout.

Keep the generated branches. Back up the checkout with its Git history and the matching `state.json` together while the server is stopped. Workngn checks saved reviews against their Git commits on startup. If a commit is missing, restore the matching Git history before reopening the project.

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
