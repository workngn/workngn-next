package main

import (
	"bytes"
	"context"
	"github.com/workngn/workngn-next/internal/publish"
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
