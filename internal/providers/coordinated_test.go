package providers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCoordinatedResponses(t *testing.T) {
	e := CoordinatedEdit{Files: []File{{"a.go", "blob", "old"}, {"b.go", "blob", "context"}}}
	valid := `[["a.go","new"],["b.go","context"]]`
	texts, err := e.replacements(valid)
	if err != nil || len(texts) != 2 || texts[0] != "new" || texts[1] != "context" {
		t.Fatal("unchanged context lost")
	}
	for _, bad := range []string{
		`[["a.go","new"]]`, `[["b.go","new"],["a.go","context"]]`,
		`[["a.go","new"],["a.go","old"]]`, `[["a.go","new"],["unknown.go","old"]]`,
		`[["a.go","new","extra"],["b.go","old"]]`, `[["a.go","new"],["b.go","old"],["c.go","extra"]]`,
		`[["a.go","old"],["b.go","context"]]`, `[["a.go",null],["b.go","old"]]`,
		valid + "extra", strings.Replace(valid, "new", strings.Repeat("x", 32<<10), 1),
	} {
		if _, err := e.replacements(bad); err == nil {
			t.Fatal("unexpected response accepted")
		}
	}
}

func TestCoordinatedScope(t *testing.T) {
	c := fixture(t)
	ctx := t.Context()
	base := strings.Repeat("a", 40)
	e := CoordinatedEdit{Brief: ticket, Base: base, Files: []File{{"web/layout.css", strings.Repeat("b", 40), "a {}"}, {"web/list.css", strings.Repeat("c", 40), "b {}"}}}
	p, err := c.PrepareFiles(ctx, e)
	if err != nil {
		t.Fatal(err)
	}
	approved := Consent{Scope: p.Scope, Approved: true}
	for _, change := range []func(*CoordinatedEdit){
		func(v *CoordinatedEdit) { v.Files[0], v.Files[1] = v.Files[1], v.Files[0] },
		func(v *CoordinatedEdit) { v.Files[1].Blob = base },
		func(v *CoordinatedEdit) { v.Files[1].Content += " " },
		func(v *CoordinatedEdit) { v.Files[1].Path = "other.css" },
		func(v *CoordinatedEdit) { v.Base = v.Files[0].Blob },
		func(v *CoordinatedEdit) { v.Files[0].Content = strings.Repeat("x", 32<<10) },
		func(v *CoordinatedEdit) { v.RevisionOf = "WNG-99"; v.Feedback = "Changed" },
	} {
		modified := e
		modified.Files = slices.Clone(e.Files)
		change(&modified)
		if _, err := c.GenerateFiles(ctx, modified, approved); err == nil {
			t.Fatal("accepted modified selection")
		}
	}
	if _, err := c.GenerateEdit(ctx, Edit{Brief: ticket, Path: e.Files[0].Path, Base: base, Blob: e.Files[0].Blob, Content: e.Files[0].Content}, approved); err == nil {
		t.Fatal("reused coordinated approval")
	}
	if _, err := os.Stat(filepath.Join(c.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("changed request reached CLI turn")
	}
	raw, _ := json.Marshal(p.Prompt)
	if err := os.WriteFile(filepath.Join(c.Home, "expected"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	testcase(t, c, "coordinated")
	if _, err := c.GenerateFiles(ctx, e, approved); err != nil {
		t.Fatal(err)
	}
}
