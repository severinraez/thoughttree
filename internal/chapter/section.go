package chapter

import "strings"

// Section is a chapter of a memo as a part of its content: from its heading to
// the next one of the same or a higher level, so with its sub-chapters.
type Section struct {
	Heading    string // without markup
	Slug       string
	Level      int
	Start, End int // in the content, in bytes
}

// Sections returns the chapters of a memo's content, in order.
func Sections(content string) []Section {
	var out []Section
	for _, h := range Of(content) {
		lines := h.Node.Lines()
		if lines.Len() == 0 {
			continue
		}
		start := lines.At(0).Start
		start = strings.LastIndexByte(content[:start], '\n') + 1
		for i := range out {
			if out[i].End == len(content) && out[i].Level >= h.Node.Level {
				out[i].End = start
			}
		}
		out = append(out, Section{Heading: h.Text, Slug: h.Slug, Level: h.Node.Level, Start: start, End: len(content)})
	}
	return out
}

// At returns the heading of the innermost section that position pos of the
// content is in, or "" if it is before the first one.
func At(sections []Section, pos int) string {
	heading := ""
	for _, s := range sections {
		if s.Start <= pos {
			heading = s.Heading // the later one is the inner one
		}
	}
	return heading
}
