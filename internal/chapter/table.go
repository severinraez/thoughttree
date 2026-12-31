package chapter

import (
	"strings"

	"github.com/yuin/goldmark/ast"
	extast "github.com/yuin/goldmark/extension/ast"
)

// Table is a Markdown table in a memo's content.
type Table struct {
	Columns []string // the headers of its columns, without markup
	Names   []string // the first cell of each row, without markup
	Header  Row
	Delim   Row // the line below the header
	Rows    []Row
}

// Row is a line of a table, as it is in the content.
type Row struct {
	Start, End int      // of the line in the content, with its line break
	Prefix     string   // before the row, for example "> " in a quote
	Cells      []string // with the space around them; can be fewer or more than the columns
	Tail       string   // after the row: white space and the line break
}

// String returns the line, with a | at both ends.
func (r Row) String() string {
	return r.Prefix + "|" + strings.Join(r.Cells, "|") + "|" + r.Tail
}

// Tables returns the tables in a memo's content, in order, also those in
// quotes and lists.
func Tables(content string) []Table {
	source := []byte(content)
	var out []Table
	_ = ast.Walk(parse(content), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || n.Kind() != extast.KindTable {
			return ast.WalkContinue, nil
		}
		var t Table
		header := n.FirstChild()
		for c := header.FirstChild(); c != nil; c = c.NextSibling() {
			t.Columns = append(t.Columns, plain(c, source))
		}
		first := header.FirstChild().Lines().At(0).Start
		t.Header = row(content, strings.LastIndexByte(content[:first], '\n')+1, first)
		t.Delim = row(content, t.Header.End, -1)
		at := t.Delim.End
		for r := header.NextSibling(); r != nil; r = r.NextSibling() {
			name, first := "", -1
			if c := r.FirstChild(); c != nil && c.Lines().Len() > 0 {
				name, first = plain(c, source), c.Lines().At(0).Start
			}
			t.Names = append(t.Names, name)
			t.Rows = append(t.Rows, row(content, at, first))
			at = t.Rows[len(t.Rows)-1].End
		}
		out = append(out, t)
		return ast.WalkSkipChildren, nil
	})
	return out
}

// row reads the line of a table that starts at start. first is where the text
// of its first cell starts, or -1 if that is not known: the row then starts
// with its first | or -.
func row(content string, start, first int) Row {
	r := Row{Start: start, End: len(content)}
	if i := strings.IndexByte(content[start:], '\n'); i >= 0 {
		r.End = start + i + 1
	}
	line := content[start:r.End]
	begin := 0
	if first < 0 {
		begin = max(strings.IndexAny(line, "|:-"), 0)
	} else {
		begin = first - start
		if before := strings.TrimRight(line[:begin], " \t"); strings.HasSuffix(before, "|") {
			begin = len(before) - 1
		}
	}
	body := strings.TrimRight(line[begin:], " \t\r\n")
	r.Prefix, r.Tail = line[:begin], line[begin+len(body):]
	body = strings.TrimPrefix(body, "|")
	if !strings.HasSuffix(body, `\|`) {
		body = strings.TrimSuffix(body, "|")
	}
	from := 0
	for i := range len(body) {
		if body[i] == '|' && (i == 0 || body[i-1] != '\\') { // also in code, as in the parser
			r.Cells = append(r.Cells, body[from:i])
			from = i + 1
		}
	}
	if strings.HasSuffix(body, `\`) {
		body += " " // or it would escape the | that String puts after it
	}
	r.Cells = append(r.Cells, body[from:])
	return r
}
