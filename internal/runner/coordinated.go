package runner

import (
	"context"
)

// EditFile pins the ordered selection without storing source or generated text.
type EditFile struct {
	Path         string `json:"path"`
	Blob         string `json:"blob"`
	PreviousBlob string `json:"previousBlob,omitempty"`
}

func ValidFiles(files []EditFile, base string, revision bool) bool {
	if len(files) < 2 || len(files) > 4 || !oid.MatchString(base) {
		return false
	}
	paths := make([]string, len(files))
	for i, f := range files {
		if !oid.MatchString(f.Blob) || len(f.Blob) != len(base) || revision != (f.PreviousBlob != "") || revision && (!oid.MatchString(f.PreviousBlob) || len(f.PreviousBlob) != len(base)) {
			return false
		}
		paths[i] = f.Path
	}
	return validPaths(paths)
}

func BoundedSources(sources []Source) bool {
	total := 0
	for _, s := range sources {
		total += len(s.Content)
	}
	return len(sources) > 0 && len(sources) <= 4 && total <= MaxSourceBytes
}

// Each position is mandatory, including unchanged context files.
func RecordEdits(ctx context.Context, repo, id string, sources []Source, texts []string) (Result, error) {
	size := 0
	for _, text := range texts {
		size += len(text)
	}
	if !BoundedSources(sources) || size > MaxSourceBytes {
		return Result{}, errEdit
	}
	return recordEdit(ctx, repo, id, sources, texts, "Codex")
}

type coordinatedReview struct {
	files []EditFile
	after []Source
}

// Reconstruct every original and proposed blob, including unchanged inputs.
// The commit message and exact tree diff independently bind the ordered paths.
func CoordinatedPatch(ctx context.Context, repo, id, base, commit string, files []EditFile, requireBranch bool) (string, []Source, error) {
	if len(files) == 0 || !ValidFiles(files, base, files[0].PreviousBlob != "") || !oid.MatchString(commit) {
		return "", nil, errEdit
	}
	paths := make([]string, len(files))
	for i, file := range files {
		paths[i] = file.Path
	}
	selected := coordinatedReview{files: files}
	patch, err := inspectEdit(ctx, repo, id, paths, base, commit, requireBranch, "Codex", nil, &selected)
	if err != nil {
		return "", nil, err
	}
	return patch, selected.after, nil
}
