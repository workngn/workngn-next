# Workngn Next

Workngn Next is an open-source workspace for taking a coding task from a local Git checkout to a reviewed pull request. We are building it from scratch. The [original project](https://github.com/workngn/workngn) remains available separately.

**Early development.** There is no release yet. Use a disposable checkout for development. Keep your existing project data and credentials separate.

## First milestone

We want to build Workngn with Workngn. The test is simple. Can someone start with a clean checkout of this repository and use the app to get a useful change through review?

1. [Create a ticket and review a local Git change](https://github.com/workngn/workngn-next/issues/1). A deterministic example will exercise the workflow without a provider account.
2. [Run a real coding agent](https://github.com/workngn/workngn-next/issues/2). Show the chosen provider, scope and possible charges before starting.
3. [Publish the accepted commit as a draft](https://github.com/workngn/workngn-next/issues/3). Put the checks and merge result back on the ticket.
4. [Prove that work survives interruption and revision](https://github.com/workngn/workngn-next/issues/4).

The [milestone](https://github.com/workngn/workngn-next/milestone/1) tracks progress. An example run alone does not complete it.

## Design commitments

- The owner's working tree stays intact. Each run gets its own Git history.
- The reviewer can see the proposed changes and the exact commit. Acceptance, publication and merge are separate decisions.
- A coding agent never needs the maintainer's GitHub credentials.
- A failed or interrupted task must leave a clear recovery path.

After the first real change, we will focus on fresh installation, safe parallel runs, supervised planning and public beta readiness.

## Participate

Read [Contributing](CONTRIBUTING.md) to propose work, [Security](SECURITY.md) to report a vulnerability and [the AGPL-3.0 license](LICENSE) for the terms.
