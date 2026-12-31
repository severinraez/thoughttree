package web

import (
	"regexp"
	"strconv"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Lists in tables. A row of a Markdown table is a single line, so a cell can't
// have a Markdown list in it. What people and agents write instead are lines
// with a <br> between them, "- one<br>- two", or the HTML of a list. HTML in
// Markdown is left out otherwise; in a cell, the tags for these are kept, and
// lines that start like the items of a list become one.

var (
	// cellTag matches the tags that are kept in a cell. They can't break the
	// page if one of a pair is missing: a cell ends what is open in it.
	cellTag = regexp.MustCompile(`(?i)^<(?:br\s*/?|/?(?:ul|ol|li))>$`)
	cellBr  = regexp.MustCompile(`(?i)^<br\s*/?>$`)

	// cellMarker matches the start of a line that is an item of a list: a
	// bullet, or the number in the first group.
	cellMarker = regexp.MustCompile(`^[ \t]*(?:[-*•]|(\d{1,9})[.)])[ \t]+`)
	// cellPlus matches the start of a line with a plus. That is a marker in
	// Markdown too, but in a cell more likely an advantage, above "- " for a
	// disadvantage. Bullets would hide which is which.
	cellPlus = regexp.MustCompile(`^[ \t]*\+[ \t]`)
	// cellMinus matches a line that may be a negative number, "- 5 %".
	cellMinus = regexp.MustCompile(`^[ \t]*-[ \t]+[\d.,]`)
)

// cellTransformer makes lists of the lines in table cells that look like one.
type cellTransformer struct{}

func (cellTransformer) Transform(doc *ast.Document, r text.Reader, _ parser.Context) {
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if n.Kind() != extast.KindTableCell {
			return ast.WalkContinue, nil
		}
		if entering {
			listsInCell(n, r.Source())
		}
		return ast.WalkSkipChildren, nil
	})
}

// cellLine is a line in a cell.
type cellLine struct {
	nodes  []ast.Node
	br     ast.Node // the <br> that ends it, nil for the last one
	marker int      // length of the marker of a list item, 0 if it is none
	number int      // of the item in an ordered list, or else -1
	minus  bool     // whether it may be a negative number
}

func listsInCell(cell ast.Node, source []byte) {
	if cell.Lines().Len() == 0 {
		return
	}
	stop := cell.Lines().At(0).Stop
	lines := []cellLine{{number: -1}}
	for c := cell.FirstChild(); c != nil; c = c.NextSibling() {
		l := &lines[len(lines)-1]
		if h, ok := c.(*ast.RawHTML); ok && cellBr.Match(h.Segments.Value(source)) {
			l.br = c
			lines = append(lines, cellLine{number: -1})
			continue
		}
		if t, ok := c.(*ast.Text); ok && len(l.nodes) == 0 {
			// The marker may be in a node of its own, apart from the space after
			// it, so it is looked for in the source.
			start := source[t.Segment.Start:max(stop, t.Segment.Start)]
			if cellPlus.Match(start) {
				return
			}
			if m := cellMarker.FindSubmatch(start); m != nil {
				l.marker, l.minus = len(m[0]), cellMinus.Match(start)
				if len(m[1]) > 0 {
					l.number, _ = strconv.Atoi(string(m[1]))
				}
			}
		}
		l.nodes = append(l.nodes, c)
	}

	for i := 0; i < len(lines); {
		first := lines[i]
		end := i + 1
		if first.marker == 0 {
			i = end
			continue
		}
		for end < len(lines) && lines[end].marker > 0 && follows(lines[end-1], lines[end]) {
			end++
		}
		// A single line may be a date, "1. May", or a negative number. Numbers
		// that start later than 1 stay as they are, since the sanitizer drops the
		// start of a list.
		if first.number == 1 && end-i > 1 || first.number < 0 && (end-i > 1 || !first.minus) {
			if i > 0 && lines[i-1].br.Parent() != nil {
				cell.RemoveChild(cell, lines[i-1].br) // the list starts on a new line anyway
			}
			makeList(cell, lines[i:end])
		}
		i = end
	}
}

// follows reports whether b is the next item of the list that a is in. Numbers
// must count up, as a list would show others than those written.
func follows(a, b cellLine) bool {
	if a.number < 0 {
		return b.number < 0
	}
	return b.number == a.number+1
}

// makeList puts a list in the place of the lines, without their markers.
func makeList(cell ast.Node, lines []cellLine) {
	list := ast.NewList('-')
	if lines[0].number == 1 {
		list = ast.NewList('.')
		list.Start = 1
	}
	list.IsTight = true
	cell.InsertBefore(cell, lines[0].nodes[0], list)
	for _, l := range lines {
		if l.br != nil {
			cell.RemoveChild(cell, l.br)
		}
		block := ast.NewTextBlock()
		end := l.nodes[0].(*ast.Text).Segment.Start + l.marker
		for _, n := range l.nodes {
			if t, ok := n.(*ast.Text); ok && t.Segment.Start < end {
				t.Segment.Start = min(end, t.Segment.Stop)
			}
			block.AppendChild(block, n) // takes it out of the cell
		}
		item := ast.NewListItem(l.marker)
		item.AppendChild(item, block)
		list.AppendChild(list, item)
	}
}

// cellRenderer renders the HTML tags within Markdown: those of lists and line
// breaks in table cells, and no others.
type cellRenderer struct{}

func (cellRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindRawHTML, func(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if tag := n.(*ast.RawHTML).Segments.Value(source); entering && cellTag.Match(tag) && inCell(n) {
			_, _ = w.Write(tag)
			_ = w.WriteByte('\n') // keeps the words apart where only the text is used, as in sort.ts
		}
		return ast.WalkSkipChildren, nil
	})
}

func inCell(n ast.Node) bool {
	for ; n != nil; n = n.Parent() {
		if n.Kind() == extast.KindTableCell {
			return true
		}
	}
	return false
}
