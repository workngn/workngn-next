package providers

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

type File struct{ Path, Blob, Content string }
type CoordinatedEdit struct {
	Brief
	Base       string
	Files      []File
	RevisionOf string `json:",omitempty"`
	Feedback   string `json:",omitempty"`
}

func (e CoordinatedEdit) valid() bool {
	if len(e.Files) < 2 || len(e.Files) > 4 || !revision.MatchString(e.Base) {
		return false
	}
	if e.RevisionOf != "" || e.Feedback != "" {
		if !ticketID.MatchString(e.RevisionOf) || e.RevisionOf == e.TicketID || strings.TrimSpace(e.Feedback) == "" || len(e.Feedback) > 4096 || !utf8.ValidString(e.Feedback) {
			return false
		}
	}
	seen := map[string]bool{}
	total := 0
	for _, f := range e.Files {
		path := strings.ToLower(f.Path)
		if path == "" || seen[path] || len(f.Path) > 240 || !utf8.ValidString(f.Path) || !revision.MatchString(f.Blob) || len(f.Blob) != len(e.Base) || strings.TrimSpace(f.Content) == "" || !utf8.ValidString(f.Content) || strings.ContainsRune(f.Content, 0) {
			return false
		}
		seen[path] = true
		total += len(f.Content)
	}
	return total <= 32<<10
}

func (c Codex) PrepareFiles(ctx context.Context, e CoordinatedEdit) (Preview, error) {
	return c.prepare(ctx, request{Brief: e.Brief, files: &e})
}

func (c Codex) GenerateFiles(ctx context.Context, e CoordinatedEdit, consent Consent) ([]string, error) {
	raw, err := c.generate(ctx, request{Brief: e.Brief, files: &e}, consent)
	if err != nil {
		return nil, err
	}
	return e.replacements(raw)
}

// Use arrays instead of objects to avoid duplicate or unknown field names.
// Go's fixed arrays would silently ignore extra values, so check lengths.
func (e CoordinatedEdit) replacements(raw string) ([]string, error) {
	var rows [][]string
	if !utf8.ValidString(raw) || json.Unmarshal([]byte(raw), &rows) != nil || len(rows) != len(e.Files) {
		return nil, errProtocol
	}
	texts := make([]string, len(rows))
	total := 0
	changed := false
	for i, row := range rows {
		if len(row) != 2 || row[0] != e.Files[i].Path || strings.TrimSpace(row[1]) == "" || strings.ContainsAny(row[1], "\x00\ufffd") {
			return nil, errProtocol
		}
		texts[i] = row[1]
		changed = changed || texts[i] != e.Files[i].Content
		total += len(row[1])
	}
	if total > 32<<10 || !changed {
		return nil, errProtocol
	}
	return texts, nil
}
