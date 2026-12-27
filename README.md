# Workngn Next

Workngn Next is an open-source workspace for taking a coding task from a local Git checkout to a reviewed pull request. We are building it from scratch. The [original project](https://github.com/workngn/workngn) remains available separately.

**Early development.** There is no release yet. Use a disposable checkout for development. Keep your existing project data and credentials separate.

## Try a local review

Use macOS or Linux with Go 1.27 and Git. Start from a fresh copy.

```sh
git clone https://github.com/workngn/workngn-next.git
cd workngn-next
go run . -repo "$PWD"
```

Open [the local workspace](http://127.0.0.1:8787/). Choose **Use example**, create the ticket and run the local brief writer. Review the diff and accept the commit. Inspect the resulting branches with `git branch --list 'workngn/*'`.

The demo adds a Markdown task brief to a new local branch based on the current commit. The brief includes your ticket text, so use sample data. Your active branch, staged changes and uncommitted files stay in place. Accepting records your decision without merging or pushing. The demo does not call a provider. To try a text-only request with a dedicated ChatGPT profile, read [Codex setup, costs and limitations](docs/codex.md). Claude Code detection checks installation only.

Stop with Ctrl+C. Restart with the same checkout to reopen its ticket history. Workngn saves it outside the checkout in the user configuration directory under `workngn-next`. To choose another location, pass `-data` with a private folder outside the checkout.

Keep the generated branches. Back up the checkout with its Git history and the matching `state.json` together while the server is stopped. Workngn checks saved reviews against their Git commits on startup. If a commit is missing, restore the matching Git history before reopening the project.

Use a trusted computer and a regular, non-bare checkout with at least one commit. The server listens on IPv4 loopback and has no user login. Processes on your computer can access it.

## First milestone

We want to build Workngn with Workngn. The test is simple. Can someone start with a clean checkout of this repository and use the app to get a useful change through review?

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
