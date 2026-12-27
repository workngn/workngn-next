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

For a downloaded ZIP, follow the [operator walkthrough](OPERATOR.md) from run selection through local prerelease staging.

1. At 09:00 inspect the individual channel jobs and compare the full SHA to the intended main revision. A missing run is missing evidence. If Checks were pending, rerun the original job once that exact revision passes. A rerun preserves its date and SHA.
2. Jobs serialize by channel and SHA. The workflow skips an existing, unexpired candidate of the same name from this workflow. Lookup errors fail the job. Retention is 14 days, subject to repository limits. Expired or removed artifacts can be regenerated. Deduplication lasts only while the artifact is retained. Stable summaries can be refreshed without producing an artifact.
3. Download the Actions artifact into an empty directory. Expect exactly `source.tar`, `NOTES.md` and `SHA256SUMS`. The tar contains only files from the checked commit under a versioned folder. Local edits and untracked files, including website work, are excluded. Packaging rejects links, submodules, app bundles and files outside the reviewed source type list in [channels.mjs](channels.mjs). Review additions to that list alongside any new file types.
4. Verify the unpacked handoff offline before opening the notes or extracting the source. Keep the tar intact for verification.

## Verify an unpacked source candidate offline

Use a trusted local checkout at the exact main commit that passed Checks. Supply the full SHA, channel and exact artifact name from the independent run record. The version is the entire artifact name from the table above. Run the trusted verifier from the repository root. Never run a tool from the incoming archive.

For example, for a beta slot on December 28 use the following after substituting the recorded SHA and directory.

```sh
sha='replace with the checked full commit SHA'
folder='/absolute/path/to/unpacked-artifact'
node tools/preview/channels/verify.mjs "$sha" beta "beta-2026-12-28-$sha" "$folder"
```

For canary use `canary` and `canary-YYYY-MM-DD-FULL_SHA`. For test use `test` and `test-FULL_SHA`. Stable has no source handoff. The directory must contain exactly three ordinary files with no links. Use a private, unchanged directory and keep the verification record outside it.

The verifier checks the channel and Dubai calendar slot and requires local HEAD to match the supplied SHA. It recreates the expected archive, tip notes and canonical checksums from committed files in temporary storage. It compares all three byte for byte without extracting the incoming tar, executing its contents, fetching missing Git objects or consulting GitHub. Replacing a file and rewriting its checksums still fails.

Require exit status zero and `Source-only handoff verified`. Record the version, revision and three displayed SHA-256 digests. Review `NOTES.md` and the full diff separately. Hand over the three unchanged files together for source review only. The notes summarize the checked tip and repeat the build's Checks claim. Offline comparison cannot establish the actual CI result, publisher identity or release approval.

On any mismatch, stop. Check the original run record and local revision, then obtain a fresh copy. Differences in the packaging tool, Git archive format or local Git attributes can also cause a mismatch. Preserve the received files for review instead of regenerating their checksums.

## Draft release notes from a reviewed baseline

Use a complete trusted checkout at the exact candidate revision. Take the baseline from the previous review record and the candidate ID, channel and version from the independent run record. Both IDs must be full lowercase commit hashes. Keep the draft outside the unpacked handoff.

```sh
base='previous reviewed commit ID'
sha='checked candidate commit ID'
channel='beta'
version="beta-2026-12-28-$sha"
folder='/absolute/path/to/unpacked-artifact'
review=$(mktemp -d)
node tools/preview/channels/notes.mjs "$base" "$sha" "$channel" "$version" "$folder" > "$review/draft.md"
```

Use the draft only after exit status zero. The command runs the offline verifier above and leaves the three handoff files intact. It refuses shallow history, missing commits, tags, equal endpoints, reversed or diverging histories and mismatched artifacts. On failure discard the redirected file and check the inputs locally.

The draft lists each commit reachable from the candidate and absent from the baseline once, including merged branches. Merge commits are marked. The table compares the endpoint trees, so repeated edits count once, reverted changes disappear and a rename counts as a removal and an addition. Paths select fixed area names. The draft omits filenames, author details, messages and file contents. Identical inputs reproduce the same draft without timestamps.

Review the changes locally and write the user-facing summary separately. File counts alone cannot establish behavior, compatibility, CI status or release approval. Keep the revision list and draft local. This command leaves the existing tip-only `NOTES.md` untouched and has no publishing step.

## Prepare a source prerelease locally

Keep the original candidate and the exact `draft.md` generated above. Save any editorial changes separately. Use the full baseline and candidate IDs, channel and version from the review record. Take the 64-character lowercase SHA-256 of **source.tar** from the independent verification record. The proposed tag is exactly the candidate version. Only canary, beta and test are supported.

Choose one existing private staging directory outside the candidate and reuse it across reviews. With the variables from the draft step, run the following from the trusted checkout.

```sh
staging='/absolute/path/to/private-staging'
digest='recorded source.tar SHA-256'
node tools/preview/channels/prerelease.mjs "$base" "$sha" "$channel" "$version" \
    "$folder" "$review/draft.md" "$digest" "$staging"
```

Require exit status zero. The command verifies the candidate, history and notes again. It writes a new directory named for the proposed tag. Keep `prerelease.json` local. It records the proposed tag, channel, exact commit and baseline, draft digest and SHA-256 of each proposed asset. Compare these to the review record. All three channels use the same public asset allowlist.

| File under `assets/` | Contents |
| --- | --- |
| `source.tar` | Exact source bytes reproduced from the verified commit |
| `RELEASE_NOTES.md` | Version, revision, baseline and aggregate change summary |
| `SHA256SUMS` | Fresh checksums of those two files |

Check the staged copy with `(cd "$staging/$version/assets" && shasum -a 256 -c SHA256SUMS)`. Keep the original tip notes, operator draft, revision list, local manifest and all Mac artifacts outside the proposed assets. Review the committed source itself before any separate distribution decision.

A pre-existing local tag or staging entry stops preparation. Reuse one staging root because other roots and remote tags or releases are invisible offline. Treat an interrupted directory without a complete manifest as unusable. This command never creates a tag, signs, publishes or approves a release. Stable remains on hold.

## Stable and local Mac evidence

Manual dispatch requests only the stable gate. The original and retrying actors must both be the designated owner. The login defaults to the repository owner. For an organization the maintainer must designate an individual using the repository variable `RELEASE_OWNER`.

A successful stable job writes a **HOLD** summary for the exact SHA. It validates main Checks, HEAD and the source inventory. Missing production evidence leaves publication disabled and produces no asset. An API error, wrong revision, unsuccessful Checks or unsupported source entry fails verification instead.

There is no production evidence verifier or publication path yet. The summary lists evidence unavailable to this workflow. It cannot determine whether the owner has separate records. Production signing, notarization, live account checks, manual installation and recovery, and owner approval must be verified against the exact production artifact before a future release process can proceed.

For a **local Mac rehearsal only**, follow the [preview build and evidence procedure](../README.md#prepare-local-release-evidence) with both full revisions and separately recorded digests. Keep the ad hoc ZIPs and report local. Check the archive comparison and outstanding evidence at review time. Never attach these builds to a public release.

## Local tests

Use Node 24.24.0 to match CI, with Git, tar and actionlint. The Ubuntu job in Checks runs all channel tests for pull requests and pushes to main. Source candidates repeats the same suite before preparation. The fixtures use disposable Git history, simulated Actions responses and Dubai dates. They need no accounts or network access.

```sh
node --test tools/preview/channels/*.test.mjs
actionlint .github/workflows/source-candidates.yml
```
