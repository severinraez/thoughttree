package chapter

import (
	"slices"
	"strings"
	"testing"

	"github.com/yuin/goldmark/text"
)

func TestHeadings(t *testing.T) {
	src := []byte(strings.Join([]string{
		"# Which base to use", "## A & B: `code_x`, *now*?", "## A &amp; C", "Setext\n---",
		"## Größe ändern", "## Setext", "### Setext", "## …", "```\n# not one\n```", "> ## In a quote",
	}, "\n\n"))
	var got []string
	for _, h := range Headings(markdown.Parser().Parse(text.NewReader(src)), src) {
		got = append(got, h.Slug)
	}
	want := []string{"which-base-to-use", "a--b-code_x-now", "a--c", "setext", "größe-ändern", "setext-1", "setext-2", "in-a-quote"}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestCheck(t *testing.T) {
	content := "see [x](#größe), [y](#Two-Words), [web](https://example.com/#no), [memo](#be42a04b), `[code](#no)`\n\n## Größe\n\n## Two words\n"
	if got := Check(content, "1. [y](#two-words)?"); got != "" {
		t.Errorf("all links are right, got %q", got)
	}
	got := Check(content+"\n[gone](#gone)", "[q](#also-gone)")
	for _, want := range []string{"text: #gone, #also-gone.", "are: #größe, #two-words"} {
		if !strings.Contains(got, want) {
			t.Errorf("got %q, want %q in it", got, want)
		}
	}
	if got := Check("[a](#a)", ""); !strings.Contains(got, "has no headings") {
		t.Errorf("without headings: got %q", got)
	}
}
