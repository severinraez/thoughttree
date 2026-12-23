package app

import (
	"bytes"
	"fmt"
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
		return shortenTitle(line)
	}
	return "Image"
}

// shortenTitle cuts an idea title to 80 characters.
func shortenTitle(s string) string {
	if r := []rune(s); len(r) > 80 {
		return string(r[:79]) + "…"
	}
	return s
}

// RenameIdea gives an idea another title, for the user: plain text on one
// line, shortened if it is too long. An empty one returns store.ErrIdeaTitle.
func (a *App) RenameIdea(ideaID, title string) error {
	changed, err := a.st.RenameIdea(ideaID, shortenTitle(oneLine(title)))
	if err != nil {
		return fmt.Errorf("app: rename idea: %w", err)
	}
	if changed {
		a.events.publishAll() // the pages of all ideas show it in their header
	}
	return nil
}
