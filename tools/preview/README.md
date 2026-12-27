# Local preview builds

See [Source release candidates](channels/README.md) for the Dubai schedule, feature markers and owner review. Mac previews stay local.

Use a trusted checkout on macOS or Linux with Git and Go 1.27. From the repository root, record the full Git revision and use a clean tree so the packaging tool and embedded quickstart match the source being tested.

```sh
git rev-parse HEAD
git status --short
work=$(mktemp -d)
go run ./tools/preview -out "$work/first"
go run ./tools/preview -out "$work/second"
diff -r "$work/first" "$work/second"
```

The builder exports committed HEAD into a temporary directory. Local application changes are excluded. It builds the server with its embedded UI and both companion commands with cgo disabled. Repeat with the same Go version, tool source and application revision. Expect identical bytes, including the build manifest and checksums. Use a new output directory for each build. Discard partial output after any failure.

The default builds all four targets. Add e.g. `-target darwin/arm64` for just one. Unsupported targets return an error. Run `uname -s -m` to identify the native archive. Stop if the platform is absent.

| System and machine | Target |
| --- | --- |
| Darwin arm64 | darwin/arm64 |
| Darwin x86_64 | darwin/amd64 |
| Linux aarch64 | linux/arm64 |
| Linux x86_64 | linux/amd64 |

## Package the Mac app with the tools

Use a trusted, clean checkout on an Apple silicon Mac with native Go 1.27 and Apple command line tools. From the repository root, substitute the full 40-character commit ID from review. The builder refuses a different HEAD, local changes or an existing destination.

```sh
reviewed='paste the full reviewed commit ID here'
work=$(mktemp -d)
tools/preview/mac.sh "$reviewed" "$work/preview"
```

The builder exports the commit, builds the app and three commands, checks a fresh extraction with `ditto` and runs the offline verifier on the final folder. On success, record the printed commit and **ZIP SHA-256** together in a trusted location separate from the preview. Keep the ZIP, `manifest.json` and `SHA256SUMS` together in their own folder. Keep the previous verified build until its replacement passes. Discard partial output after a failure.

### Verify a saved Mac preview offline

Build the verifier once from trusted source matching the preview format. Keep it outside the preview folder. The verifier uses only the Go standard library and local Apple tools. After compilation the single-archive check needs neither Go nor a Git checkout.

```sh
check=$(mktemp -d)
GOENV=off GOWORK=off GOPROXY=off GOTOOLCHAIN=local \
    go build -trimpath -buildvcs=false -o "$check/verify-mac" ./tools/preview/verify-mac
```

Use the two values saved separately at build time. The directory argument is the folder **containing** the ZIP. Leave it unchanged during verification.

```sh
reviewed='paste the full reviewed commit ID here'
digest='paste the recorded 64-character lowercase ZIP SHA-256 here'
preview='/absolute/path/to/preview'
"$check/verify-mac" "$reviewed" "$preview" "$digest"
```

Require exit status zero, `Verified local Mac preview` with the expected commit and the matching ZIP digest. On failure, stop and obtain a fresh copy or rebuild from the reviewed commit. Regenerating the checksum files would discard evidence of changes. Omitting the last argument checks internal consistency only. A digest taken from the folder itself gives no independent evidence.

The verifier checks the exact three output files, both complete checksum lists, identical manifests and the ZIP's ordered file names and permissions. It rejects extra entries, links, duplicate fields and unexpected signing, notarization or target values. It limits the ZIP and its total expanded contents to 128 MiB each. It writes only expected names to a private temporary folder, checks all seven arm64 executables, compares the six Go programs' package paths and Go versions with expectations, and checks strict ad hoc signatures including the app bundle. It removes the temporary copy without launching or installing anything.

To rehearse from a clean checkout, run `go test ./tools/preview/...` and `tools/preview/mac-test.sh`. The script compares two builds byte for byte, checks the second outside the checkout against the first digest, then confirms that changing a signed resource still fails after both checksum lists are regenerated.

**Limits.** Keep these previews local. The recorded digest ties a copy to the trusted build. The manifest and ad hoc signatures alone cannot establish source provenance or publisher identity. Swift and SDK versions are checked for format only. No notarization service is queried. Verification does not exercise installation, startup, updates, data recovery, rollback or other architectures. Read [QUICKSTART.md](QUICKSTART.md) before any separate manual trial.

### Compare a previous Mac preview with an upgrade candidate

Use the verifier built above. Keep each complete preview in a separate folder. Get both full reviewed commit IDs and ZIP digests from the trusted records saved at build time. Run this from a trusted local Git checkout with both commits and their connecting history. The upgrade check uses local Git objects only and leaves HEAD and both folders untouched.

```sh
old_commit='previous full commit ID'
old_digest='previous lowercase ZIP SHA-256'
new_commit='candidate full commit ID'
new_digest='candidate lowercase ZIP SHA-256'
"$check/verify-mac" upgrade \
    "$old_commit" "/absolute/path/to/previous" "$old_digest" \
    "$new_commit" "/absolute/path/to/candidate" "$new_digest"
```

Require exit status zero and `Mac archive preflight passed`. Save the report alongside your separate build records. Stop on any error. A missing revision or incomplete history can prevent Git from establishing the order offline.

- Both archives must pass the full checks above, each with its own required digest. Both must use the same supported archive layout and the Workngn preview bundle identifier and executable.
- The candidate must be a distinct descendant of the previous commit. Preview versions and build numbers can stay equal. A lower app version, or a lower build within the same version, fails.
- This Mac must meet both minimum macOS versions declared in the signed `Info.plist` files. Check any increase before considering other Macs. This check covers declared requirements only.
- The report lists both revisions, digests, app and Go versions and changed files by content. Zero changes means the packaged files match apart from the manifest and checksums. A tools-only change can produce that result.

**Workspace compatibility and rollback.** The preflight never installs or runs either build and never reads workspace data. It cannot establish whether a migration, restore or downgrade will work. Before any separate upgrade trial, stop all copies, keep the previous archive and make a private pre-upgrade backup. Test recovery with a disposable copy. Preserve matching Git history for checkout work and keep provider profiles separate. Older builds may reject newer workspace fields. For rollback, pair the previous build with a fresh copy of its matching pre-upgrade backup. Preserve newer data separately so later work remains available for recovery.

### Prepare local release evidence

Use the same trusted checkout, verifier and separately recorded values as the upgrade comparison. Choose a fresh private directory outside both archive folders.

```sh
report=$(mktemp -d)
"$check/verify-mac" evidence \
    "$old_commit" "/absolute/path/to/previous" "$old_digest" \
    "$new_commit" "/absolute/path/to/candidate" "$new_digest" \
    > "$report/evidence.md"
```

Keep the Markdown only on exit status zero. This means both previews passed the offline preflight and the report was written. **Public release remains blocked.** On a failure, discard any redirected file and run `verify-mac upgrade` with the same arguments for local diagnostics. The evidence command omits paths and tool output.

The report uses freshly verified artifacts and local history. It lists missing Developer ID signing, notarization, live account and manual installation and recovery evidence. It cannot determine whether anyone performed those checks elsewhere. Keep any separate records tied to the exact candidate revision and digest. Replacing or signing an archive changes its digest and requires fresh evidence. This local command runs independently of CI and never publishes anything.

## Verify and install command-line archives locally

In the output folder check the entire set before extracting. On macOS run `shasum -a 256 -c SHA256SUMS`. On Linux run `sha256sum -c SHA256SUMS`. Compare the application commit in `manifest.json` to the expected revision. Checksums help detect corruption. They cannot authenticate the publisher.

Extract the matching archive in an empty folder using `tar -xzf /path/to/archive.tar.gz`. Follow [QUICKSTART.md](QUICKSTART.md) inside its versioned directory. Do not add anything to a system folder. Use a trusted computer and invented data. Other local users and processes can reach the loopback app.

### Personal workspace check

1. Run `./workngn-next` in a clean test account without Git, Go or provider software. Open the printed address. If the port is busy, add `-listen 127.0.0.1:0`.
2. Create a project, post to **#general**, reply and create a linked ticket. Assign it to a saved agent. Confirm no provider starts.
3. Restart offline and verify the thread and assignment. Stop the app and copy the private data folder. Open the copy with `-data` in a fresh installation. Check the same links and confirm the original data is untouched.

### Optional checkout check

Use a disposable Git checkout and a separate data folder for these steps. With `-repo`, check that `/workspace/` has no personal messages and the root opens review.

1. Use a shell where `command -v go` returns no path and Git is available. Confirm the project name, current branch and revision on launch.
2. Create, run, review and accept a demo ticket. Verify existing staged and unstaged changes are intact and the new branch contains the brief.
3. Stop and restart. Verify the accepted ticket and its commit.
4. Stop and back up both Git history and data. Verify and extract a later build into a new directory. Open the same project and data. Verify the previous review and create another ticket.
5. Check the help commands for both companion tools without contacting external services.

Cross-compilation alone does not verify native behavior. Keep these artifacts local. Production signing, notarization, provenance, publication and evidence of rollback remain separate [release gates](https://github.com/workngn/workngn-next/issues/11).
