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

## Verify and install locally

In the output folder check the entire set before extracting. On macOS run `shasum -a 256 -c SHA256SUMS`. On Linux run `sha256sum -c SHA256SUMS`. Compare the application commit in `manifest.json` to the expected revision. Checksums help detect corruption. They cannot authenticate the publisher.

Extract the matching archive in an empty folder using `tar -xzf /path/to/archive.tar.gz`. Follow [QUICKSTART.md](QUICKSTART.md) inside its versioned directory. Do not add anything to a system folder. Check the following on each native platform using a disposable checkout and private sample data.

1. Use a shell where `command -v go` returns no path and Git is available. Confirm the project name, current branch and revision on launch.
2. Create, run, review and accept a demo ticket. Verify existing staged and unstaged changes are intact and the new branch contains the brief.
3. Stop and restart. Verify the accepted ticket and its commit.
4. Stop and back up both Git history and data. Verify and extract a later build into a new directory. Open the same project and data. Verify the previous review and create another ticket.
5. Check the help commands for both companion tools without contacting external services.

Cross-compilation alone does not verify native behavior. Keep these artifacts local. Production signing, notarization, provenance, publication and evidence of rollback remain separate [release gates](https://github.com/workngn/workngn-next/issues/11).
