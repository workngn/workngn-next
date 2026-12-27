# Source release candidates

The [Source candidates workflow](../../../.github/workflows/source-candidates.yml) prepares source for review. It has read-only repository and Actions permissions. It never creates tags or GitHub releases, installs apps, deploys or uploads Mac builds. Treat Actions artifacts as visible to anyone allowed to read the workflow.

| Channel | When it runs | Candidate name |
| --- | --- | --- |
| Canary | Daily | `canary-YYYY-MM-DD-FULL_SHA` |
| Beta | Every two Dubai calendar days starting 2026-12-28, including Dec 30 and Jan 1 | `beta-YYYY-MM-DD-FULL_SHA` |
| Test | A successful main push Checks run for a marked feature | `test-FULL_SHA` |
| Stable | Mondays or owner dispatch on main | Blocked pending verified production evidence |

The scheduled run targets **08:30 Asia/Dubai** (04:30 UTC), ahead of the manager's **09:00** review. GitHub can delay or skip a run. The original workflow run creation date in Dubai determines the slot, including on retries. Channels run independently. A blocked stable job can turn the workflow red while canary and beta still succeed.

## Mark a key feature

Include this trailer after a blank line in the final main commit message. For squash merges keep it in the squash message. Merge one key feature per push. The checked push tip determines the candidate.

```text
Key-Feature: true
```

Only completed successful Checks for a main push in this repository can trigger a test. Test uses the triggering SHA even if main advances. Scheduled and dispatched runs use the main SHA captured by Actions. All channels recheck the latest push run of `checks.yml` for that exact SHA. Missing, pending or unsuccessful checks stop preparation. Checkout credentials are discarded. No PR code or upstream artifact is used as an input.

## Manager review

1. At 09:00 inspect the individual channel jobs and compare the full SHA to the intended main revision. A missing run is missing evidence. If Checks were pending, rerun the original job once that exact revision passes. A rerun preserves its date and SHA.
2. Jobs serialize by channel and SHA. The workflow skips an existing, unexpired candidate of the same name from this workflow. Lookup errors fail the job. Retention is 14 days, subject to repository limits. Expired or removed artifacts can be regenerated. This is temporary deduplication, not a publication ledger.
3. Download the Actions artifact into an empty directory. Expect exactly `source.tar`, `NOTES.md` and `SHA256SUMS`. The tar contains committed source under a versioned folder. Packaging rejects links, submodules, app bundles and files outside the reviewed source type list in [channels.mjs](channels.mjs). Review additions to that list alongside any new file types.
4. Check the files before extraction. On Linux substitute `sha256sum -c SHA256SUMS` for the first command.

```sh
shasum -a 256 -c SHA256SUMS
git get-tar-commit-id < source.tar
cat NOTES.md
```

Match the embedded commit to the full SHA in the run and notes. Checksums detect damage. They cannot establish publisher identity. Review the commit and diff separately. Notes summarize the checked tip only.

## Stable and local Mac evidence

Manual dispatch requests only the stable gate. The original and retrying actors must both be the designated owner. The login defaults to the repository owner. For an organization the maintainer must designate an individual using the repository variable `RELEASE_OWNER`.

Stable deliberately fails closed, including on owner dispatch. No production evidence verifier exists yet. No checkbox, local Markdown report or successful CI run can approve a stable build. Keep the decision with the owner until production signing, notarization, live account and manual installation, upgrade and rollback evidence can be verified against the exact production artifact.

For a **local Mac rehearsal only**, follow the [preview build and evidence procedure](../README.md#prepare-local-release-evidence) with both full revisions and separately recorded digests. Keep the ad hoc ZIPs and report local. Check the archive comparison and outstanding evidence at review time. Never attach these builds to a public release.

## Local tests

Use Node 24.2 or newer with Git, tar and actionlint. The fixtures use disposable Git history, simulated Actions responses and Dubai dates. They need no accounts or network access.

```sh
node --test tools/preview/channels/channels.test.mjs
actionlint .github/workflows/source-candidates.yml
```
