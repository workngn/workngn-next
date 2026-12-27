# Mac draft session boundary

This is an internal protocol under test. There is no workspace route, web approval or user-facing command to start this session. The Mac window still offers a [read-only preview](../../desktop/macos/README.md#preview-a-github-draft). Creating or refreshing a real draft requires the [separate terminal workflow](../../cmd/workngn-publish/README.md).

## Authority and locks

Only a trusted native owner callback may supply a GitHub repository, branch, signed CLI selection and private profile directory. The server checks the desktop owner capability and workspace ID and looks up the exact accepted ticket and SHA. It supplies the checkout, data directory and system Git. Nothing forwards the owner capability or credentials to the publisher. The native caller must validate the CLI signature and obtain permission before a remote read. No sign-in or account discovery belongs in this protocol.

The server keeps its exclusive directory lock, reserves the Git worker and refuses ticket saves for the session. Reads can continue. The child receives only a private socket as its extra descriptor. It independently locks the private empty `.publisher-lock` file and the pinned `state.json`. New workspace and standalone publisher processes check these guards after obtaining their ordinary directory lock. A surviving child blocks another launch even if one of the two files was replaced. Never delete the guard to clear a busy workspace. It can remain on disk after a normal exit.

The parent and child compare the ticket snapshot digest and identities of the checkout, Git metadata directory, data directory, state, guard, executables and profile directory. The child rechecks the accepted branch, exact patch and remote destination before acting. Existing saved receipts block another draft attempt. A changed decision or replaced folder requires a new review.

## One decision

A single child exchanges four size-limited, length-prefixed JSON messages over an inherited Unix socket. Each message starts with a four-byte unsigned big-endian length.

1. The parent sends the owner selection and capture fingerprint.
2. The child sends a fresh nonce, complete preview and expiry. The native callback must show all destination, visibility, file, metadata and diff fields. It receives no reusable authorization.
3. The parent sends an affirmative decision bound to the digest of that offer only after explicit approval. The two-minute deadline includes rechecking and delivery. Closing the socket cancels outstanding work.
4. The child returns only the matching, verified draft URL. The server requires a successful child exit and an unchanged capture before saving its own private receipt by atomic replacement and directory sync. The server leaves `state.json` untouched.

GitHub operations are not transactional. A branch or draft may already exist after cancellation, disconnect, or local receipt failure. Start a new review of the same destination and SHA. The publisher checks the exact head, base and matching draft before continuing. Never reuse an earlier confirmation.

## Verification

`go test -race -run '^TestDesktop' . ./internal/publish` exercises workspace reservation and a test-only child process. Its Git wrapper forces the file protocol and its GitHub fixture uses disposable files. Tests cover refusal, replay, stale snapshots and visibility, lock replacement, orphan recovery, child exit, cancellation, retry after uncertain delivery and a durable result. They never require an account.
