package main

import (
	"context"
	"errors"

	"github.com/workngn/workngn-next/internal/providers"
	"github.com/workngn/workngn-next/internal/runner"
)

// Use one wire representation per operation. Ordered selections are immutable
// once attached to a ticket, including during revision.
func selectEdit(ctx context.Context, repo string, path *string, paths []string) ([]runner.Source, error) {
	if path != nil && paths == nil {
		paths = []string{*path}
	} else if path != nil || len(paths) < 2 || len(paths) > 4 {
		return nil, errors.New("invalid file selection")
	}
	sources, err := runner.SelectSources(ctx, repo, paths)
	if err != nil || !runner.BoundedSources(sources) {
		return nil, errors.New("cannot select committed sources")
	}
	return sources, nil
}

func (t *ticket) bindSources(sources []runner.Source) {
	t.Edit = true
	t.Base = sources[0].Base
	if len(sources) == 1 {
		t.Path, t.Blob = sources[0].Path, sources[0].Blob
		return
	}
	files := make([]runner.EditFile, len(sources))
	for i, s := range sources {
		files[i] = runner.EditFile{Path: s.Path, Blob: s.Blob}
	}
	t.Files = &files
}

func (t ticket) coordinated(input []runner.Source) providers.CoordinatedEdit {
	req := providers.CoordinatedEdit{Brief: brief(t), Base: input[0].Base, RevisionOf: t.RevisionOf, Feedback: t.Feedback}
	for _, s := range input {
		req.Files = append(req.Files, providers.File{Path: s.Path, Blob: s.Blob, Content: s.Content})
	}
	return req
}

func (t ticket) editPatch(ctx context.Context, repo string, requireBranch bool) (string, error) {
	if t.Files == nil {
		return runner.EditPatch(ctx, repo, t.ID, t.Path, t.Base, t.Commit, requireBranch)
	}
	patch, _, err := runner.CoordinatedPatch(ctx, repo, t.ID, t.Base, t.Commit, *t.Files, requireBranch)
	return patch, err
}

func (t ticket) proposed(ctx context.Context, repo string) ([]runner.Source, error) {
	if t.Files == nil {
		s, err := runner.ReviewedSource(ctx, repo, t.ID, t.Path, t.Base, t.Commit)
		return []runner.Source{s}, err
	}
	_, sources, err := runner.CoordinatedPatch(ctx, repo, t.ID, t.Base, t.Commit, *t.Files, true)
	return sources, err
}

func (t ticket) sameSelection(parent ticket) bool {
	if t.Files == nil || parent.Files == nil {
		return t.Files == parent.Files && t.PreviousBlob != ""
	}
	if len(*t.Files) != len(*parent.Files) {
		return false
	}
	for i, file := range *t.Files {
		original := (*parent.Files)[i]
		if file.Path != original.Path || file.Blob != original.Blob {
			return false
		}
	}
	return true
}
