package app

import (
	"bytes"
	"html"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

var (
	markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))
	noTags   = bluemonday.StrictPolicy()
)

// title makes an idea title from its first input, which is Markdown: the
// first line that has text, without the markup. An input without any text has
// an image.
func title(text string) string {
	// Rendering puts every block and every line of a paragraph on a line of
	// its own.
	var buf bytes.Buffer
	if err := markdown.Convert([]byte(text), &buf); err != nil {
		return "Untitled"
	}
	for line := range strings.Lines(html.UnescapeString(noTags.Sanitize(buf.String()))) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if r := []rune(line); len(r) > 80 {
			line = string(r[:79]) + "…"
		}
		return line
	}
	return "Image"
}
