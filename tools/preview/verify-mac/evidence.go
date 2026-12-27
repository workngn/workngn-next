package main

import (
	"fmt"
	"io"
)

// Keep local paths, native tool diagnostics and unverified input out of the report.
func evidence(w io.Writer, previous, candidate preview) error {
	pair, err := preflight(previous, candidate)
	if err != nil {
		return fmt.Errorf("archive preflight failed. Run verify-mac upgrade locally with the same inputs for details")
	}
	return pair.writeEvidence(w)
}

func (pair comparison) writeEvidence(w io.Writer) error {
	_, err := fmt.Fprintf(w, `# Workngn Next Mac release evidence

**Public release BLOCKED.** Both local previews passed offline archive checks.
This report records evidence available from these artifacts only.

## Verified locally

| Artifact | Git revision | ZIP SHA-256 | Bundle |
| --- | --- | --- | --- |
| Previous | %s | %s | %s |
| Candidate | %s | %s | %s |

| Check | Result |
| --- | --- |
| Platform | Apple silicon, macOS %s meets both declared minimums |
| Archive integrity | Both pinned digests, manifests, file inventories and checksums match |
| Executables | arm64, strict ad hoc signatures and matching Go build metadata |
| Upgrade order | Candidate descends from previous in local Git history |
| Changed files | %d (excluding manifests and checksum lists) |

## Missing release evidence

- **Developer ID signing missing.** Both previews use local ad hoc signatures. Verify the publisher identity on a production build.
- **Notarization missing.** Both manifests declare no notarization. Obtain the notarization result and verify the stapled ticket.
- **Live account checks missing.** Record owner-confirmed sign-in, authorized use and disconnect results separately. Exclude credentials and private logs.
- **Manual checks missing.** Record fresh installation, launch, upgrade with disposable data, backup restore and rollback with the prior build and its matching pre-upgrade backup.

No app was installed or launched. Workspace compatibility and recovery remain unproven.
Keep the previous archive, its backup and any newer data separate.
A production build needs its own evidence and owner review.
`, pair.previous, pair.old.digest, pair.old.bundle, pair.candidate, pair.next.digest, pair.next.bundle,
		pair.host, len(changedFiles(pair.old, pair.next)))
	return err
}
