package providers

import (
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
