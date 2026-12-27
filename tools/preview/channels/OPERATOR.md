# Review a downloaded source candidate

Use this procedure for a **canary**, **beta** or **test** Actions ZIP. Stable produces a readiness summary only. This procedure stops at local staging. It creates no tag or release.

## 1. Record the run and the previous baseline

In **Source candidates**, select the successful channel job. Record the run ID, full artifact name and exact main push SHA. For a test candidate use the triggering **Checks** revision, which can differ from the default branch tip displayed for the downstream workflow. Confirm the matching main push **Checks** run passed. Get the full baseline SHA from the last reviewed release record.

Download that named artifact once. Keep its ZIP intact. If the run provides an independent ZIP digest, compare it to the download before continuing. The ZIP digest and the inner source tar digest cover different files.

From the root of a trusted, complete local checkout at the recorded candidate commit, use Node 24.24.0, Git and unzip. Use a private existing staging directory outside the checkout, reused across reviews. Substitute your records below. The version must match the entire [artifact name](README.md#source-release-candidates), including the Dubai date for canary and beta.

```sh
base='full previous reviewed commit ID'
sha='full checked main commit ID'
channel='beta'
version='exact artifact name without .zip'
archive='/absolute/path/to/download.zip'
staging='/absolute/path/to/private-staging'
review=$(mktemp -d)
folder="$review/candidate"
tools=tools/preview/channels
```

## 2. Verify the source before reading the notes

Run each block in the same shell. **Stop on a nonzero exit.** The following expects exactly three top-level ZIP members. It writes only the named files to a new directory. Leave the tar unopened and never execute the downloaded tools.

```sh
(
  set -eu
  umask 077
  test "$(git --no-replace-objects rev-parse HEAD)" = "$sha"
  test "$(git rev-parse --is-shallow-repository)" = false
  mkdir "$folder"
  unzip -Z1 "$archive" > "$review/members"
  LC_ALL=C sort "$review/members" > "$review/sorted"
  printf '%s\n' NOTES.md SHA256SUMS source.tar > "$review/expected"
  cmp "$review/expected" "$review/sorted"
  for file in NOTES.md SHA256SUMS source.tar; do
    unzip -p "$archive" "$file" > "$folder/$file"
  done
  node "$tools/verify.mjs" "$sha" "$channel" "$version" "$folder" > "$review/verification.txt"
  cat "$review/verification.txt"
)
```

Require `Source-only handoff verified`. Confirm the displayed version and commit match your records. Save the verification output separately. Copy its **source.tar** SHA-256 for the next step. The verifier reproduces all three files from the trusted revision. It cannot confirm the live CI result, publisher identity or release approval.

## 3. Review the full change range

```sh
node "$tools/notes.mjs" "$base" "$sha" "$channel" "$version" "$folder" > "$review/draft.md"
```

Review the verified tip notes and the local draft alongside the actual changes. Check the baseline, merged commits, compatibility and test evidence. Keep editorial changes in a separate file. Preparation expects the original draft byte for byte.

## 4. Stage and check the proposal

```sh
digest='64 lowercase hex digits from the verified source.tar line'
(
  set -eu
  umask 077
  node "$tools/prerelease.mjs" "$base" "$sha" "$channel" "$version" \
    "$folder" "$review/draft.md" "$digest" "$staging" > "$review/proposal.json"
  dest="$staging/$version"
  cmp "$review/proposal.json" "$dest/prerelease.json"
  cmp "$folder/source.tar" "$dest/assets/source.tar"
  cd "$dest/assets"
  if command -v sha256sum >/dev/null; then
    sha256sum -c SHA256SUMS
  else
    shasum -a 256 -c SHA256SUMS
  fi
)
```

Require both checksum checks to pass. Compare the proposed tag, exact commit, baseline and digests in `prerelease.json` with your records. The only proposed assets are `source.tar`, `RELEASE_NOTES.md` and `SHA256SUMS`. Keep the draft, tip notes, proposal manifest and all Mac builds private.

On failure preserve the original download and records. Check for a wrong SHA, incomplete history, modified notes, an existing local tag or an existing staging entry. Never overwrite an earlier proposal or regenerate incoming checksums to clear a mismatch. Remote duplicates and release authorization require separate review.
