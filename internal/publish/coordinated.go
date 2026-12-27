package publish

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/workngn/workngn-next/internal/runner"
)

var errCoordinated = errors.New("coordinated Codex edits support preview only")

func (t ownerTicket) selection() ([]runner.EditFile, error) {
	if t.Provider != "codex" || !t.Edit || t.Handoff != nil || t.RunID != "" || t.LocalRunID != "" || t.AgentID != "" ||
		t.Path != "" || t.Blob != "" || t.Patch != "" || t.PreviousBlob != "" {
		return nil, errStore
	}
	var files []runner.EditFile
	dec := json.NewDecoder(bytes.NewReader(t.Files))
	dec.DisallowUnknownFields()
	if dec.Decode(&files) != nil || !runner.ValidFiles(files, t.Base, t.RevisionOf != "") {
		return nil, errStore
	}
	return files, nil
}

// Follow only earlier tickets. Rebuild each proposal from Git to verify
// the exact input blobs of its successor, including unchanged context.
func coordinatedFiles(ctx context.Context, repo string, earlier []ownerTicket, t ownerTicket) ([]runner.EditFile, error) {
	accepted, err := t.selection()
	if err != nil || t.RevisedBy != "" {
		return nil, errStore
	}
	child := accepted
	for t.RevisionOf != "" {
		if !runner.ValidFeedback(t.Feedback) {
			return nil, errStore
		}
		i := len(earlier) - 1
		for i >= 0 && earlier[i].ID != t.RevisionOf {
			i--
		}
		if i < 0 {
			return nil, errStore
		}
		parent := earlier[i]
		if parent.RevisedBy != t.ID || parent.Status != "review" || parent.Commit != t.PreviousCommit ||
			parent.Base != t.Base || parent.Title != t.Title || parent.Description != t.Description {
			return nil, errStore
		}
		files, err := parent.selection()
		if err != nil || len(files) != len(child) {
			return nil, errStore
		}
		_, proposal, err := runner.CoordinatedPatch(ctx, repo, parent.ID, parent.Base, parent.Commit, files, false)
		if err != nil || len(proposal) != len(files) {
			return nil, errHistory
		}
		for j, f := range files {
			if f.Path != child[j].Path || f.Blob != child[j].Blob || proposal[j].Blob != child[j].PreviousBlob {
				return nil, errHistory
			}
		}
		earlier, t, child = earlier[:i], parent, files
	}
	if t.Feedback != "" || t.PreviousCommit != "" {
		return nil, errStore
	}
	return accepted, nil
}
