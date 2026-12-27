package publish

import (
	"errors"
	"fmt"
	"strings"
)

// Disclosure gives the native and terminal reviewers exactly the same text.
func Disclosure(p Preview) (string, error) {
	files := p.Files
	if files == nil {
		files = []PublishedFile{{Path: p.Path, Content: p.Content}}
	}
	if !printable(p) {
		return "", errors.New("the review contains unsafe terminal characters. Cannot approve it here")
	}
	warning := `Publishing shares each changed file in full and the commit below,
including the ticket ID, timestamps and timezone. Manual edits list every
selected path, even unchanged files. Anyone can read a public repository.
The branch can stay visible if creating the draft fails. Nothing is merged.`
	var output strings.Builder
	if p.Coordinated {
		fmt.Fprintln(&output, "Read-only coordinated Codex preview. Draft creation is disabled.")
		warning = `These branch and draft details are hypothetical. Nothing was uploaded.
The commit names every selected file, including unchanged context.
Context already exists at the destination base. Anyone can read a public repository.`
	}
	fmt.Fprintf(&output, `GitHub destination  https://github.com/%s (%s)
Base                %s at %s
New branch          %s
Accepted commit     %s
Draft title         %s
Draft body          %s

%s

Commit metadata
%s`, p.Repository, p.Visibility, p.Base, p.BaseSHA, p.Head, p.Commit, p.Title, p.Body, warning, p.Metadata)
	for _, file := range files {
		ending := "ends in a newline"
		if !strings.HasSuffix(file.Content, "\n") {
			ending = "no final newline"
		}
		label := "Resulting file"
		if p.Coordinated {
			label = "Changed file"
			if file.Unchanged {
				label = "Unchanged context"
			}
		}
		fmt.Fprintf(&output, "\n%-20s%s (%d bytes, %s)\n%s\n", label, file.Path, len(file.Content), ending, file.Content)
	}
	fmt.Fprintf(&output, "\nExact diff\n%s", p.Patch)
	if p.ExistingURL != "" {
		fmt.Fprintln(&output, "Matching draft", p.ExistingURL)
	}
	return output.String(), nil
}
