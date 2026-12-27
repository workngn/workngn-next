# Source release candidates

The [Source candidates workflow](../../../.github/workflows/source-candidates.yml) prepares source for review. It has read-only repository and Actions permissions. It never creates tags or GitHub releases, installs apps, deploys or uploads Mac builds. Treat Actions artifacts as visible to anyone allowed to read the workflow.

| Channel | When it runs | Candidate name |
| --- | --- | --- |
| Canary | Daily | `canary-YYYY-MM-DD-FULL_SHA` |
| Beta | Every two Dubai calendar days starting 2026-12-28, including Dec 30 and Jan 1 | `beta-YYYY-MM-DD-FULL_SHA` |
| Test | Successful main push Checks for a code change or marked feature | `test-FULL_SHA` |
| Stable | Mondays or owner dispatch on main | Readiness summary only |

The scheduled run targets **08:30 Asia/Dubai** (04:30 UTC), ahead of the manager's **09:00** review. GitHub can delay or skip a run. The original workflow run creation date in Dubai determines the slot, including on retries. Channels run independently. A stable hold leaves successful checks green. Verification errors fail the affected job.

## Select test candidates

After successful main Checks, the workflow compares the checked tip to the preceding main push in Checks history. Full Git history covers merge commits and pushes ending with a documentation change. All changes qualify except Markdown, `LICENSE`, `docs/`, `site/` and `.github/` when those are the only changes. This deliberately includes fixes and tooling. Multiple features pushed together share one tested tip. Push merges separately for a candidate per feature.

If the previous run has fallen outside the latest 100 main pushes, the workflow conservatively includes the checked tip. A lookup failure or unreadable comparison fails the job. To include an otherwise excluded change, place this trailer after a blank line in the final main commit message. Preserve it in the squash or merge message.

```text
Key-Feature: true
```

Only completed successful Checks for a main push in this repository can trigger a test. Test uses the triggering SHA even if main advances. Scheduled and dispatched runs use the main SHA captured by Actions. All channels recheck the latest push run of `checks.yml` for that exact SHA. Missing, pending or unsuccessful checks stop preparation. Checkout credentials are discarded. No PR code or upstream artifact is used as an input.

## Manager review

1. At 09:00 inspect the individual channel jobs and compare the full SHA to the intended main revision. A missing run is missing evidence. If Checks were pending, rerun the original job once that exact revision passes. A rerun preserves its date and SHA.
2. Jobs serialize by channel and SHA. The workflow skips an existing, unexpired candidate of the same name from this workflow. Lookup errors fail the job. Retention is 14 days, subject to repository limits. Expired or removed artifacts can be regenerated. Deduplication lasts only while the artifact is retained. Stable summaries can be refreshed without producing an artifact.
3. Download the Actions artifact into an empty directory. Expect exactly `source.tar`, `NOTES.md` and `SHA256SUMS`. The tar contains only files from the checked commit under a versioned folder. Local edits and untracked files, including website work, are excluded. Packaging rejects links, submodules, app bundles and files outside the reviewed source type list in [channels.mjs](channels.mjs). Review additions to that list alongside any new file types.
4. Check the files before extraction. On Linux substitute `sha256sum -c SHA256SUMS` for the first command.

```sh
shasum -a 256 -c SHA256SUMS
git get-tar-commit-id < source.tar
cat NOTES.md
```

Match the embedded commit to the full SHA in the run and notes. Checksums detect damage. They cannot establish publisher identity. Review the commit and diff separately. Notes summarize the checked tip only.

## Stable and local Mac evidence

Manual dispatch requests only the stable gate. The original and retrying actors must both be the designated owner. The login defaults to the repository owner. For an organization the maintainer must designate an individual using the repository variable `RELEASE_OWNER`.

A successful stable job writes a **HOLD** summary for the exact SHA. It validates main Checks, HEAD and the source inventory. Missing production evidence leaves publication disabled and produces no asset. An API error, wrong revision, unsuccessful Checks or unsupported source entry fails verification instead.

There is no production evidence verifier or publication path yet. The summary lists evidence unavailable to this workflow. It cannot determine whether the owner has separate records. Production signing, notarization, live account checks, manual installation and recovery, and owner approval must be verified against the exact production artifact before a future release process can proceed.

For a **local Mac rehearsal only**, follow the [preview build and evidence procedure](../README.md#prepare-local-release-evidence) with both full revisions and separately recorded digests. Keep the ad hoc ZIPs and report local. Check the archive comparison and outstanding evidence at review time. Never attach these builds to a public release.

## Local tests

Use Node 24.2 or newer with Git, tar and actionlint. The fixtures use disposable Git history, simulated Actions responses and Dubai dates. They need no accounts or network access.

```sh
node --test tools/preview/channels/channels.test.mjs
actionlint .github/workflows/source-candidates.yml
```
