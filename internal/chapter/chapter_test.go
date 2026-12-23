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
	contentOf := func(id string) (string, bool) {
		c, ok := map[string]string{"be42a04b": "## Options\n\n## Look", "c49122e3": "text"}[id]
		return c, ok
	}
	content := "see [x](#größe), [y](#Two-Words), [web](https://example.com/#no), [memo](#be42a04b), [there](#be42a04b/options), `[code](#no)`\n\n## Größe\n\n## Two words\n"
	if got := Check(content, []string{"[y](#two-words)?", "[z](#be42a04b/look)?"}, contentOf); got != "" {
		t.Errorf("all links are right, got %q", got)
	}
	got := Check(content+"\n[gone](#gone) [a](#be42a04b/gone) [b](#c49122e3/x) [c](#00000000/x) [d](#00000001)", []string{"ok?", "[q](#also-gone)"}, contentOf)
	for _, want := range []string{
		"heading: #gone, #be42a04b/gone, #c49122e3/x, #00000000/x (there is no memo 00000000), #00000001 (there is no memo 00000001), #also-gone.",
		"this memo are #größe, #two-words;", "memo be42a04b are #be42a04b/options, #be42a04b/look;", "memo c49122e3 has no headings.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("got %q, want %q in it", got, want)
		}
	}
}
