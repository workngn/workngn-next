package main

import (
	"bytes"
	"context"
	"github.com/workngn/workngn-next/internal/publish"
	"io"
	"strings"
	"testing"
)

func TestConfirm(t *testing.T) {
	p := publish.Preview{Visibility: "public", Repository: "org/project", Patch: "+line\n"}
	for _, line := range []string{"", "yes\n", "PUBLISH old\n", "PUBLISH abc", "PUBLISH abc\n"} {
		var out bytes.Buffer
		if confirm(t.Context(), strings.NewReader(line), &out, p, "abc") != (line == "PUBLISH abc\n") {
			t.Fatal("wrong confirmation")
		}
		if !strings.Contains(out.String(), p.Patch) || !strings.Contains(out.String(), "org/project (public)") {
			t.Fatal("missing disclosure")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if confirm(ctx, strings.NewReader("PUBLISH abc\n"), &bytes.Buffer{}, p, "abc") {
		t.Fatal("approval after timeout")
	}
	for _, p.Patch = range []string{"+hidden\x1b[2J\n", "+hidden\u202e", "\rrewritten"} {
		if confirm(t.Context(), strings.NewReader("PUBLISH abc\n"), &bytes.Buffer{}, p, "abc") {
			t.Fatal("unsafe terminal output")
		}
	}
}

func TestConfirmSource(t *testing.T) {
	p := publish.Preview{Visibility: "public", Repository: "org/project", Path: "source.go", Content: "package example\n// unchanged\n", Metadata: "author Workngn\n", Patch: "+package example\n", Title: "Review edit", Body: "Change the selected file."}
	var out bytes.Buffer
	if !confirm(t.Context(), strings.NewReader("PUBLISH abc\n"), &out, p, "abc") {
		t.Fatal("valid confirmation refused")
	}
	for _, value := range []string{p.Path, p.Content, p.Metadata, p.Patch, p.Title, p.Body, "org/project (public)"} {
		if !strings.Contains(out.String(), value) {
			t.Fatal("missing public content")
		}
	}
	p.Content += "\x1b[2J"
	if confirm(t.Context(), strings.NewReader("PUBLISH abc\n"), &out, p, "abc") {
		t.Fatal("unsafe source disclosure")
	}
}

type shortWriter struct{}

func (shortWriter) Write(b []byte) (int, error) { return len(b) / 2, nil }

func TestConfirmAllChangedFiles(t *testing.T) {
	p := publish.Preview{Files: []publish.PublishedFile{
		{Path: "main.go", Content: "// omitted by diff\npackage main\n"},
		{Path: "main_test.go", Content: "package main\n// regression"},
	}, Metadata: "Edit main.go, app.js, main_test.go for WNG-1\n", Patch: "diff --git a/main.go b/main.go\n"}
	accept := func(w io.Writer) bool { return confirm(t.Context(), strings.NewReader("PUBLISH abc\n"), w, p, "abc") }
	var out bytes.Buffer
	if !accept(&out) || accept(shortWriter{}) {
		t.Fatal("approval needs complete output")
	}
	for _, value := range []string{"main.go (32 bytes, ends in a newline)", "main_test.go (26 bytes, no final newline)", p.Files[0].Content, p.Files[1].Content, p.Metadata, p.Patch} {
		if !strings.Contains(out.String(), value) {
			t.Fatalf("missing disclosure %q", value)
		}
	}
	p.Files[1].Content += "\x1b[2J"
	if accept(&out) {
		t.Fatal("unsafe terminal content in second file")
	}
}

func TestWhileOpenMode(t *testing.T) {
	for _, args := range [][]string{{"refresh", "-while-open"}, {"draft", "-snapshot", "test"}, {"refresh", "-snapshot", "test"}, {"preview", "-while-open", "-snapshot", "test"}} {
		if err := run(t.Context(), args); err == nil || !strings.Contains(err.Error(), "-snapshot") {
			t.Fatal("invalid snapshot", args, err)
		}
	}
	for _, action := range []string{"draft", "invalid"} {
		if err := run(t.Context(), []string{action, "-while-open"}); err == nil || !strings.Contains(err.Error(), "only with preview") {
			t.Fatal("accepted unsupported action", action, err)
		}
	}
}

func TestCoordinatedReadOnly(t *testing.T) {
	p := publish.Preview{Coordinated: true, Visibility: "private", Files: []publish.PublishedFile{{Path: "a.js", Content: "ok"}, {Path: "b.js", Content: "b\n", Unchanged: true}}}
	var out bytes.Buffer
	if err := display(&out, p); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"Draft creation is disabled", "Changed file        a.js (2 bytes, no final newline)\nok", "Unchanged context   b.js (2 bytes, ends in a newline)\nb\n"} {
		if !strings.Contains(out.String(), part) {
			t.Fatal("missing disclosure", part)
		}
	}
	out.Reset()
	if confirm(t.Context(), strings.NewReader("PUBLISH abc\n"), &out, p, "abc") || out.Len() != 0 {
		t.Fatal("unexpected approval prompt")
	}
	p.Files[1].Content = "\x1b"
	if display(&out, p) == nil || out.Len() != 0 {
		t.Fatal("unsafe context")
	}
}
