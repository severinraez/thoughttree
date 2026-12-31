package app

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/severinraez/thoughttree/internal/chapter"
)

// Passage is a changed part of a memo as it is after the change, for the agent
// that made it.
type Passage struct {
	Heading string // of the chapter it is in; empty before the first one
	Text    string // with a little of what is around it; … where it is cut
}

// How much of a change its passages show, in bytes: they are there to see where
// a text went and what is around it, not to give back a long one.
const (
	passageAround = 120  // before and after a change
	passageLong   = 500  // a longer change is cut in the middle
	passagesTotal = 6000 // of all passages; further ones are only counted
)

// span is a part of a text, from start to end.
type span struct{ start, end int }

// moved returns the spans of earlier replacements after the text in old was
// replaced by one of n bytes, and the span of that one.
func moved(spans []span, old span, n int) []span {
	shift := n - (old.end - old.start)
	at := func(pos int, end bool) int {
		switch {
		case pos >= old.end:
			return pos + shift
		case pos <= old.start:
			return pos
		case end: // inside what was replaced
			return old.start + n
		}
		return old.start
	}
	out := make([]span, 0, len(spans)+1)
	for _, s := range spans {
		out = append(out, span{at(s.start, false), at(s.end, true)})
	}
	return append(out, span{old.start, old.start + n})
}

// passages returns the changed parts of content, which are at spans, in their
// order in the text, and how many more there are.
func passages(content string, spans []span) (out []Passage, more int) {
	if len(spans) == 0 {
		return nil, 0
	}
	spans = slices.Clone(spans)
	slices.SortFunc(spans, func(a, b span) int { return a.start - b.start })
	merged := spans[:1]
	for _, s := range spans[1:] {
		if last := &merged[len(merged)-1]; s.start <= last.end+2*passageAround {
			last.end = max(last.end, s.end)
		} else {
			merged = append(merged, s)
		}
	}
	sections := chapter.Sections(content)
	total := 0
	for i, s := range merged {
		text := around(content, s)
		if total += len(text); total > passagesTotal && i > 0 {
			return out, len(merged) - i
		}
		out = append(out, Passage{Heading: chapter.At(sections, s.start), Text: text})
	}
	return out, 0
}

// around returns s of content with what is around it on its first and last
// line, cut to passageAround on each side.
func around(content string, s span) string {
	start := strings.LastIndexByte(content[:s.start], '\n') + 1
	before := ""
	if s.start-start > passageAround {
		start, before = runeStart(content, s.start-passageAround), "…"
	}
	end, after := len(content), ""
	if i := strings.IndexByte(content[s.end:], '\n'); i >= 0 {
		end = s.end + i
	}
	if end-s.end > passageAround {
		end, after = runeStart(content, s.end+passageAround), "…"
	}
	text := content[start:end]
	if s.end-s.start > passageLong {
		text = content[start:runeStart(content, s.start+passageLong/2)] + " […] " + content[runeStart(content, s.end-passageLong/2):end]
	}
	return before + strings.Trim(text, "\n") + after
}

// runeStart returns the start of the character that position i is in.
func runeStart(s string, i int) int {
	for i > 0 && i < len(s) && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}
