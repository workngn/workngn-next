# Local preview builds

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

For a private preview on an Apple silicon Mac, use native Apple command line tools and Go 1.27. Start from a trusted clean checkout. Compare the full revision with the reviewed commit before building. Use a new output folder outside the checkout.

```sh
git rev-parse HEAD
work=$(mktemp -d)
tools/preview/mac.sh "$(git rev-parse HEAD)" "$work/preview"
(cd "$work/preview" && shasum -a 256 -c SHA256SUMS && cat manifest.json)
```

The ZIP contains **Workngn Next.app**, all three command-line programs, the license, quickstart, build manifest and per-file checksums. The builder exports that revision, uses `desktop/macos/build.sh` and `tools/preview -target darwin/arm64`, then extracts a fresh copy with `ditto`. It checks file hashes, executable permissions, native architectures and strict signatures of both the app and its helper. It never launches them. Run `tools/preview/mac-test.sh` to check input refusals and compare two complete builds with the same toolchain.

Confirm the recorded commit before using Finder to extract the ZIP into an empty folder. From inside the extracted folder, run `shasum -a 256 -c SHA256SUMS` and `codesign --verify --deep --strict "Workngn Next.app"`. Read **QUICKSTART.md** before opening it. Keep this local. Ad hoc signing checks bundle integrity only. No publisher identity, notarization, fresh installation, upgrade or rollback is verified by this build. Other native architectures remain untested.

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
