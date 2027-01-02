package web

import (
	"cmp"
	"html"
	"html/template"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/microcosm-cc/bluemonday"

	"github.com/severinraez/thoughttree/store"
)

// excerptLen is how many characters of a memo's text the archive sidebar
// shows at most; the template clamps it to two lines anyway.
const excerptLen = 240

var (
	// plain strips all HTML, leaving the text. It is safe for concurrent use.
	plain = bluemonday.StrictPolicy()
	// blockEnd matches where a block of HTML ends, so that a space can be put
	// there before the tags are stripped: paragraphs must not run together,
	// but "**cars**," must not become "cars ,".
	blockEnd = regexp.MustCompile(`(?i)</(?:p|li|h[1-6]|td|th|blockquote|pre)>|<br\s*/?>`)
)

// archiveView is the sidebar of an idea's archived memos.
type archiveView struct {
	Rows []archivedView // the latest archived first
}

// archivedView is one archived memo in the sidebar.
type archivedView struct {
	IdeaID  string
	ID      string
	User    bool // a user memo
	Title   string
	Excerpt string // the start of its text, without Markdown
	By      string // who archived it: "you", or which agent
	When    string // when it was archived, relative to now
	Time    string // the same, in full, for the tooltip
}

// newArchiveView returns the sidebar of an idea's archived memos, the latest
// archived first.
func newArchiveView(ideaID string, memos []store.Memo, agents []store.AgentRecord, now time.Time) archiveView {
	known := make(map[string]bool, len(agents))
	for _, a := range agents {
		known[a.ID] = true
	}
	var archived []store.Memo
	for _, m := range memos {
		if m.Archived() {
			archived = append(archived, m)
		}
	}
	slices.SortStableFunc(archived, func(x, y store.Memo) int {
		return cmp.Or(y.ArchivedAt.Compare(x.ArchivedAt), strings.Compare(x.ID, y.ID))
	})
	var v archiveView
	for _, m := range archived {
		var by string
		switch {
		case m.ArchivedBy == store.ArchivedByUser:
			by = "you"
		case m.ArchivedBy == "": // not recorded
		case known[m.ArchivedBy]:
			by = "the control agent"
		default: // its record went with a reset of the agents
			by = "a former control agent"
		}
		v.Rows = append(v.Rows, archivedView{
			IdeaID:  ideaID,
			ID:      m.ID,
			User:    m.User,
			Title:   m.DisplayTitle(),
			Excerpt: excerpt(m.Content, excerptLen),
			By:      by,
			When:    ago(now, m.ArchivedAt),
			Time:    m.ArchivedAt.Local().Format("Mon Jan 2, 2006 15:04:05"),
		})
	}
	return v
}

// excerpt returns the start of Markdown src as plain text on one line, at
// most n characters, with an ellipsis if it was cut.
func excerpt(src string, n int) string {
	return cut(textOf(renderMarkdown(src)), n)
}

// textOf returns the text of rendered Markdown on one line.
func textOf(h template.HTML) string {
	spaced := blockEnd.ReplaceAllString(string(h), "$0 ")
	return strings.Join(strings.Fields(html.UnescapeString(plain.Sanitize(spaced))), " ")
}

// cut returns text, or if it is longer than n characters, its first n with an
// ellipsis.
func cut(text string, n int) string {
	if r := []rune(text); len(r) > n {
		return strings.TrimRight(string(r[:n]), " ") + "…"
	}
	return text
}
