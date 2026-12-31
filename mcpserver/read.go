package mcpserver

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/severinraez/thoughttree/internal/chapter"
	"github.com/severinraez/thoughttree/store"
)

// longMemo is the length, in characters, from which a memo that is read as a
// whole comes with its outline: claude may show the agent only the beginning.
const longMemo = 20_000

// readMemo returns what get_memo does for in: m, or a part of it.
func readMemo(m store.Memo, in memoInput) (memoOutput, error) {
	if in.Heading != "" && in.Outline {
		return memoOutput{}, errors.New("give either heading or outline, not both")
	}
	out := memoView(m, in.SinceVersion, in.Archived)
	if in.Heading == "" && !in.Outline && (out.Unchanged || utf8.RuneCountInString(m.Content) < longMemo) {
		return out, nil
	}
	sections := chapter.Sections(m.Content)
	if in.Heading != "" {
		slug, ok := chapter.Find(chapter.Of(m.Content), in.Heading)
		i := slices.IndexFunc(sections, func(s chapter.Section) bool { return s.Slug == slug })
		if !ok || i < 0 {
			return memoOutput{}, noChapter(m, in.Heading, sections)
		}
		out.Questions, out.Inputs = nil, nil
		if !out.Unchanged {
			out.Content = m.Content[sections[i].Start:sections[i].End]
		}
		return out, nil
	}
	if out.Unchanged {
		return out, nil
	}
	for _, s := range sections {
		out.Chapters = append(out.Chapters, chapterInfo{Heading: s.Heading, Slug: s.Slug, Level: s.Level, Characters: utf8.RuneCountInString(m.Content[s.Start:s.End])})
	}
	if in.Outline && len(sections) > 0 {
		out.Content = m.Content[:sections[0].Start]
	}
	return out, nil
}

func noChapter(m store.Memo, heading string, sections []chapter.Section) error {
	if len(sections) == 0 {
		return fmt.Errorf("memo %s has no heading %q, and no other: leave heading out", m.ID, heading)
	}
	var names []string
	for _, s := range sections {
		names = append(names, fmt.Sprintf("%q", s.Heading))
	}
	return fmt.Errorf("memo %s has no heading %q. Its headings are %s", m.ID, heading, strings.Join(names, ", "))
}

// How much search_memos shows of each memo.
const (
	maxMatches  = 3
	matchAround = 80 // characters before and after the query in a long line
)

// matches returns the first lines of m's content and questions that contain
// query, ignoring case, and how many more there are.
func matches(m store.Memo, query string) (out []match, more int) {
	q := strings.ToLower(query)
	if strings.TrimSpace(q) == "" {
		return nil, 0
	}
	find := func(text string, add func(pos int, line string) match) {
		pos := 0
		for line := range strings.Lines(text) {
			if i := strings.Index(strings.ToLower(line), q); i < 0 {
			} else if len(out) == maxMatches {
				more++
			} else {
				// Lower case may take another number of bytes, but not of characters.
				at := utf8.RuneCountInString(strings.ToLower(line)[:i])
				out = append(out, add(pos, excerpt(line, at, utf8.RuneCountInString(q))))
			}
			pos += len(line)
		}
	}
	var sections []chapter.Section
	find(m.Content, func(pos int, line string) match {
		if sections == nil {
			sections = chapter.Sections(m.Content)
		}
		return match{Heading: chapter.At(sections, pos), Line: line}
	})
	for _, question := range m.Questions {
		find(question, func(_ int, line string) match { return match{Question: true, Line: line} })
	}
	return out, more
}

// excerpt returns line, cut to what is around the n characters at at.
func excerpt(line string, at, n int) string {
	r := []rune(line)
	start, end := max(at-matchAround, 0), min(at+n+matchAround, len(r))
	s := strings.TrimSpace(string(r[start:end]))
	if start > 0 {
		s = "…" + s
	}
	if end < len(r) && strings.TrimSpace(string(r[end:])) != "" {
		s += "…"
	}
	return s
}
