package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/internal/chapter"
)

// TableEdit changes a table in a memo by the names of its rows and columns: a
// row's name is its first cell, a column's its header, both without markup.
// Everything it does not name stays as it is.
type TableEdit struct {
	Heading     string   // the chapter the table is in; empty for the whole memo
	Table       int      // which table there, from 1; 0 if only one fits
	Merge       string   // a Markdown table whose cells are put into the table
	AddRows     bool     // whether rows of Merge that the table lacks are added at the end
	After       string   // the column after which new ones go; empty for the end
	DropRows    []string // names of rows to remove
	DropColumns []string // names of columns to remove
}

// TableChange is what a TableEdit did.
type TableChange struct {
	Heading string // the chapter the table is in
	Table   int    // its number, as in TableEdit
	Columns []string
	Rows    int
	Done    string // for the agent, in words
}

// maxNames is how many names of rows an error lists.
const maxNames = 50

// editTables makes the changes to content in order. It returns the places of
// the new cells, together with those of earlier changes in spans, and what each
// edit did.
func editTables(content string, edits []TableEdit, spans []span) (string, []span, []TableChange, error) {
	var done []TableChange
	for i, e := range edits {
		var ch TableChange
		var err error
		content, spans, ch, err = editTable(content, e, spans)
		if err != nil {
			return "", nil, nil, fmt.Errorf("tables, entry %d: %w. Nothing was changed", i+1, err)
		}
		done = append(done, ch)
	}
	return content, spans, done, nil
}

// The lines above the rows of a table, where rows are counted from 0.
const (
	delimRow  = -1
	headerRow = -2
)

// tableDraft is a table while it is edited.
type tableDraft struct {
	chapter.Table
	changed map[[2]int]bool // new cells by row and column
	added   int             // how many of the rows, at the end, are new
}

func editTable(content string, e TableEdit, spans []span) (string, []span, TableChange, error) {
	fail := func(err error) (string, []span, TableChange, error) { return "", nil, TableChange{}, err }
	if e.Merge == "" && len(e.DropRows)+len(e.DropColumns) == 0 {
		return fail(errors.New("give merge, drop_rows or drop_columns"))
	}
	if e.Merge == "" && (e.AddRows || e.After != "") {
		return fail(errors.New("add_rows and after need merge"))
	}
	if !strings.HasSuffix(content, "\n") {
		// So that a table at the end has a line break after each row, like others.
		content, spans, ch, err := editTable(content+"\n", e, spans)
		return strings.TrimSuffix(content, "\n"), spans, ch, err
	}
	var merge *chapter.Table
	if e.Merge != "" {
		var err error
		if merge, err = parseMerge(e.Merge); err != nil {
			return fail(err)
		}
	}
	t, number, err := pickTable(content, e, merge)
	if err != nil {
		return fail(err)
	}

	d := &tableDraft{Table: t, changed: map[[2]int]bool{}}
	old := map[int]string{} // the lines as they were, by row
	for i, r := range t.Rows {
		old[i] = r.String()
	}
	old[headerRow], old[delimRow] = t.Header.String(), t.Delim.String()
	last := lastRow(t)
	dropRows, err := d.find("drop_rows", e.DropRows, d.Names, "row")
	if err != nil {
		return fail(err)
	}
	dropCols, err := d.find("drop_columns", e.DropColumns, d.Columns, "column")
	if err != nil {
		return fail(err)
	}
	if slices.Contains(dropCols, 0) {
		return fail(errors.New("drop_columns: the first column names the rows and cannot be removed"))
	}
	var said []string
	short := d.fill()
	if merge != nil {
		said, err = d.merge(*merge, e, dropRows, dropCols)
		if err != nil {
			return fail(err)
		}
	}
	if len(dropRows) > 0 {
		said = append(said, fmt.Sprintf("removed %s", count(len(dropRows), "row")))
	}
	if len(dropCols) > 0 {
		said = append(said, fmt.Sprintf("removed %s", count(len(dropCols), "column")))
	}
	if short > 0 {
		said = append(said, fmt.Sprintf("filled up %s that had too few cells", count(short, "row")))
	}

	// From the last line to the first, so that the places of the lines before
	// it still hold.
	put := func(r chapter.Row, index int) {
		for i := range slices.Backward(r.Cells) {
			if slices.Contains(dropCols, i) {
				r.Cells = slices.Delete(slices.Clone(r.Cells), i, i+1)
			}
		}
		text := r.String()
		if text == old[index] {
			return
		}
		spans = moved(spans, span{r.Start, r.End}, len(text))
		spans = spans[:len(spans)-1] // the cells instead of the line
		at := r.Start + len(r.Prefix) + 1
		col := 0
		for _, c := range r.Cells {
			for slices.Contains(dropCols, col) {
				col++
			}
			if d.changed[[2]int{index, col}] {
				spans = append(spans, span{at, at + len(c)})
			}
			at += len(c) + 1
			col++
		}
		content = content[:r.Start] + text + content[r.End:]
	}
	for i := range slices.Backward(d.Rows) {
		r := d.Rows[i]
		isNew := i >= len(d.Rows)-d.added
		switch {
		case isNew:
			// All new rows go to the end of the last line, the last one first.
			r.Start, r.End = last.End, last.End
			r.Prefix, r.Tail = d.Delim.Prefix, "\n"
			if strings.HasSuffix(last.Tail, "\r\n") {
				r.Tail = "\r\n"
			}
			put(r, i)
		case slices.Contains(dropRows, i):
			spans = moved(spans, span{r.Start, r.End}, 0)
			spans = spans[:len(spans)-1]
			content = content[:r.Start] + content[r.End:]
		default:
			put(r, i)
		}
	}
	put(d.Delim, delimRow)
	put(d.Header, headerRow)

	ch := TableChange{Table: number, Rows: len(d.Rows) - len(dropRows)}
	for i, c := range d.Columns {
		if !slices.Contains(dropCols, i) {
			ch.Columns = append(ch.Columns, c)
		}
	}
	ch.Heading = chapter.At(chapter.Sections(content), d.Header.Start)
	ch.Done = strings.Join(said, "; ")
	return content, spans, ch, nil
}

// parseMerge reads the table to merge.
func parseMerge(text string) (*chapter.Table, error) {
	text = strings.TrimSpace(text)
	ts := chapter.Tables(text)
	if len(ts) != 1 || ts[0].Header.Start != 0 || lastRow(ts[0]).End != len(text) {
		return nil, errors.New("merge must be one Markdown table and nothing else: a header, a line like |---|---|, and a line for each row to change")
	}
	t := ts[0]
	for i, r := range t.Rows {
		if len(r.Cells) > len(t.Columns) {
			return nil, fmt.Errorf("merge: the row %q has %d cells, but the header has %d. Write a | within a cell as \\|", t.Names[i], len(r.Cells), len(t.Columns))
		}
	}
	for _, names := range [][]string{t.Columns, t.Names} {
		for i, n := range names {
			if slices.ContainsFunc(names[:i], func(o string) bool { return o == n }) {
				return nil, fmt.Errorf("merge: %q occurs twice", n)
			}
		}
	}
	return &t, nil
}

func lastRow(t chapter.Table) chapter.Row {
	if len(t.Rows) == 0 {
		return t.Delim
	}
	return t.Rows[len(t.Rows)-1]
}

// pickTable returns the table of content that e means, and its number in the
// chapter. The first column's header must be that of merge, unless merge is nil.
func pickTable(content string, e TableEdit, merge *chapter.Table) (chapter.Table, int, error) {
	fail := func(format string, args ...any) (chapter.Table, int, error) {
		return chapter.Table{}, 0, fmt.Errorf(format, args...)
	}
	ts, where := chapter.Tables(content), "the memo"
	if strings.TrimSpace(e.Heading) != "" {
		headings := chapter.Of(content)
		slug, ok := chapter.Find(headings, e.Heading)
		if !ok {
			var texts []string
			for _, h := range headings {
				texts = append(texts, fmt.Sprintf("%q", h.Text))
			}
			return fail("the memo has no heading %q. Its headings are: %s", e.Heading, strings.Join(texts, ", "))
		}
		for _, s := range chapter.Sections(content) {
			if s.Slug == slug {
				where = fmt.Sprintf("%q", s.Heading)
				ts = slices.DeleteFunc(ts, func(t chapter.Table) bool { return t.Header.Start < s.Start || t.Header.Start >= s.End })
			}
		}
	}
	if len(ts) == 0 {
		return fail("there is no table in %s", where)
	}
	fits := func(t chapter.Table) bool { return merge == nil || strings.EqualFold(t.Columns[0], merge.Columns[0]) }
	list := func(only func(chapter.Table) bool) string {
		var out []string
		for i, t := range ts {
			if only(t) {
				out = append(out, fmt.Sprintf("%d (%s; %s)", i+1, strings.Join(t.Columns, ", "), count(len(t.Rows), "row")))
			}
		}
		return strings.Join(out, ", ")
	}
	all := func(chapter.Table) bool { return true }
	if e.Table != 0 {
		if e.Table < 0 || e.Table > len(ts) {
			return fail("there is no table %d in %s. Its tables are: %s", e.Table, where, list(all))
		}
		if t := ts[e.Table-1]; fits(t) {
			return t, e.Table, nil
		}
		return fail("the first column of table %d in %s is not %q, as in merge. The tables there are: %s", e.Table, where, merge.Columns[0], list(all))
	}
	found := -1
	for i, t := range ts {
		if !fits(t) {
			continue
		}
		if found >= 0 {
			return fail("more than one table in %s fits: %s. Say which one with table", where, list(fits))
		}
		found = i
	}
	if found < 0 {
		return fail("no table in %s has %q as its first column, as in merge. The tables there are: %s", where, merge.Columns[0], list(all))
	}
	return ts[found], found + 1, nil
}

// fill gives each row as many cells as there are columns, and returns how many
// rows had too few.
func (d *tableDraft) fill() (short int) {
	for i := range d.Rows {
		r := &d.Rows[i]
		if len(r.Cells) < len(d.Columns) {
			short++
		}
		for len(r.Cells) < len(d.Columns) {
			r.Cells = append(r.Cells, "  ")
		}
	}
	return short
}

// find returns the positions of the named rows or columns.
func (d *tableDraft) find(field string, wanted, names []string, what string) ([]int, error) {
	var out []int
	for _, w := range wanted {
		// The name may be given with its markup.
		if ts := chapter.Tables("| " + w + " |\n|---|"); len(ts) == 1 {
			w = ts[0].Columns[0]
		}
		i, err := lookup(names, w, what)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", field, err)
		}
		if i < 0 {
			return nil, fmt.Errorf("%s: the table has no %s %q. It has: %s", field, what, w, listNames(names))
		}
		if !slices.Contains(out, i) {
			out = append(out, i)
		}
	}
	return out, nil
}

// lookup returns the position of name in names, -1 if it is not there. A name
// that differs only in case fits if there is no better one.
func lookup(names []string, name, what string) (int, error) {
	for _, same := range []func(string) bool{
		func(n string) bool { return n == name },
		func(n string) bool { return strings.EqualFold(n, name) },
	} {
		i := slices.IndexFunc(names, same)
		if i < 0 {
			continue
		}
		if slices.ContainsFunc(names[i+1:], same) {
			return 0, fmt.Errorf("the table has more than one %s %q, so it is not clear which one is meant. Use edits for it", what, name)
		}
		return i, nil
	}
	return -1, nil
}

// merge puts the cells of m into the table, and says what it did.
func (d *tableDraft) merge(m chapter.Table, e TableEdit, dropRows, dropCols []int) ([]string, error) {
	// The columns first.
	var said, newCols []string
	at := len(d.Columns)
	if e.After != "" {
		pos, err := d.find("after", []string{e.After}, d.Columns, "column")
		if err != nil {
			return nil, err
		}
		at = pos[0] + 1
	}
	if len(d.Columns) > at && len(dropCols) > 0 {
		return nil, errors.New("give after and drop_columns in two entries of tables")
	}
	var used []int // columns, then rows, that merge has named
	isNew := make([]bool, len(m.Columns))
	for i, c := range m.Columns[1:] {
		pos, err := lookup(d.Columns, c, "column")
		if err != nil {
			return nil, err
		}
		if pos == 0 {
			return nil, fmt.Errorf("merge: %q is the first column, which names the rows", c)
		}
		if slices.Contains(dropCols, pos) {
			return nil, fmt.Errorf("the column %q is in merge and in drop_columns", c)
		}
		isNew[i+1] = pos < 0
		if pos >= 0 && slices.Contains(used, pos) {
			return nil, fmt.Errorf("merge: two columns are %q in the table", d.Columns[pos])
		}
		used = append(used, pos)
	}
	for i, c := range m.Columns {
		if !isNew[i] {
			continue
		}
		d.Columns = slices.Insert(slices.Clone(d.Columns), at, c)
		d.Header.Cells = slices.Insert(slices.Clone(d.Header.Cells), at, pad(m.Header.Cells[i]))
		d.Delim.Cells = slices.Insert(slices.Clone(d.Delim.Cells), at, m.Delim.Cells[i])
		for j := range d.Rows {
			// Before cells that the row has too many of, so that these stay hidden.
			d.Rows[j].Cells = slices.Insert(slices.Clone(d.Rows[j].Cells), at, "  ")
		}
		d.changed[[2]int{headerRow, at}] = true
		newCols = append(newCols, c)
		at++
	}
	if e.After != "" && len(newCols) == 0 {
		return nil, errors.New("after is only for new columns, but the table has all columns of merge")
	}
	if len(newCols) == 0 && len(m.Rows) == 0 {
		return nil, errors.New("merge has no rows and no new column")
	}
	if len(m.Columns) == 1 && !e.AddRows {
		return nil, errors.New("merge has only the first column, which names the rows: add the columns to change")
	}
	cols := make([]int, len(m.Columns)) // where they are in the table
	for i, c := range m.Columns[1:] {
		cols[i+1], _ = lookup(d.Columns, c, "column")
	}

	var unknown []string
	names := d.Names // without the new rows
	used = nil
	set, same, emptied := 0, 0, 0
	for i, name := range m.Names {
		r, err := lookup(names, name, "row")
		if err != nil {
			return nil, err
		}
		if slices.Contains(dropRows, r) {
			return nil, fmt.Errorf("the row %q is in merge and in drop_rows", name)
		}
		if r < 0 {
			unknown = append(unknown, name)
			if !e.AddRows {
				continue
			}
			cells := make([]string, len(d.Columns))
			for j := range cells {
				cells[j] = "  "
			}
			cells[0] = pad(m.Rows[i].Cells[0])
			r = len(d.Rows)
			d.Rows = append(d.Rows, chapter.Row{Cells: cells})
			d.changed[[2]int{r, 0}] = true
			d.added++
		} else if slices.Contains(used, r) {
			return nil, fmt.Errorf("merge: two rows are %q in the table", names[r])
		}
		used = append(used, r)
		for j, cell := range m.Rows[i].Cells {
			if j == 0 {
				continue
			}
			was, now := strings.TrimSpace(d.Rows[r].Cells[cols[j]]), strings.TrimSpace(cell)
			switch {
			case was == now:
				if now != "" {
					same++
				}
				continue
			case now == "":
				emptied++
			default:
				set++
			}
			d.Rows[r].Cells[cols[j]] = pad(cell)
			d.changed[[2]int{r, cols[j]}] = true
		}
	}
	if len(unknown) > 0 && !e.AddRows {
		return nil, fmt.Errorf("the table has no row %s. Set add_rows to add new rows. Its rows are: %s", listNames(unknown), listNames(names))
	}

	if len(newCols) > 0 {
		said = append(said, "new column "+listNames(newCols))
	}
	if d.added > 0 {
		said = append(said, count(d.added, "new row"))
	}
	said = append(said, count(set, "cell")+" set")
	if emptied > 0 {
		said = append(said, count(emptied, "cell")+" emptied")
	}
	if same > 0 {
		said = append(said, count(same, "cell")+" had the text already")
	}
	for i, c := range m.Columns[1:] {
		empty := 0
		for j, r := range d.Rows {
			if !slices.Contains(dropRows, j) && strings.TrimSpace(r.Cells[cols[i+1]]) == "" {
				empty++
			}
		}
		if empty > 0 {
			said = append(said, fmt.Sprintf("%s empty in %q", count(empty, "row"), c))
		}
	}
	return said, nil
}

// pad returns a cell with one space on both sides.
func pad(cell string) string { return " " + strings.TrimSpace(cell) + " " }

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func listNames(names []string) string {
	var out []string
	for i, n := range names {
		if i == maxNames {
			return strings.Join(out, ", ") + fmt.Sprintf(" and %d more", len(names)-i)
		}
		out = append(out, fmt.Sprintf("%q", n))
	}
	return strings.Join(out, ", ")
}
