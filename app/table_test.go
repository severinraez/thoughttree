package app

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/internal/chapter"
	"github.com/severinraez/thoughttree/store"
)

const doors = `# Doors

| **Name** | Wood |
|:---|---:|
| ` + "`front_door`" + ` | oak \| ash |
|back|
| [Cellar](#x) | pine | hidden |

Text.
`

func TestEditTables(t *testing.T) {
	for name, tt := range map[string]struct {
		content string
		edit    TableEdit
		want    string
		done    string
	}{
		"new column": {doors, TableEdit{Merge: "| Name | Lock |\n|---|:-:|\n| front_door | a \\| b |\n| **Cellar** | none |"}, `# Doors

| **Name** | Wood | Lock |
|:---|---:|:-:|
| ` + "`front_door`" + ` | oak \| ash | a \| b |
|back|  |  |
| [Cellar](#x) | pine | none | hidden |

Text.
`, `new column "Lock"; 2 cells set; 1 row empty in "Lock"; filled up 1 row that had too few cells`},
		"after a column":       {"| A | B |\n|---|---|\n| x | 1 |\n", TableEdit{After: "a", Merge: "| A | C | D |\n|---|---|---|\n| x | 2 | 3 |"}, "| A | C | D | B |\n|---|---|---|---|\n| x | 2 | 3 | 1 |\n", ""},
		"only a header":        {"| A |\n|---|\n| x |\n", TableEdit{Merge: "| A | C |\n|---|---|"}, "| A | C |\n|---|---|\n| x |  |\n", ""},
		"other lines stay":     {"A|B\n-|-\nx|1\ny |2\n", TableEdit{Merge: "|A|B|\n|-|-|\n|y|3|"}, "A|B\n-|-\nx|1\n|y | 3 |\n", "1 cell set"},
		"cell emptied":         {"| A | B | C |\n|---|---|---|\n| x | 1 | 2 |\n", TableEdit{Merge: "| A | B | C |\n|---|---|---|\n| x |  | 2 |"}, "| A | B | C |\n|---|---|---|\n| x |  | 2 |\n", `0 cells set; 1 cell emptied; 1 cell had the text already; 1 row empty in "B"`},
		"missing cell is kept": {"| A | B | C |\n|---|---|---|\n| x | 1 | 2 |\n", TableEdit{Merge: "| A | B | C |\n|---|---|---|\n| x | 7 |"}, "| A | B | C |\n|---|---|---|\n| x | 7 | 2 |\n", "1 cell set"},
		"new rows at the end":  {"| A | B |\n|---|---|\n| x | 1 |", TableEdit{AddRows: true, Merge: "| A | B |\n|---|---|\n| `y` | 2 |\n| x | 3 |\n| z |"}, "| A | B |\n|---|---|\n| x | 3 |\n| `y` | 2 |\n| z |  |", `2 new rows; 2 cells set; 1 row empty in "B"`},
		"last row replaced":    {"| A | B |\n|---|---|\n| x | 1 |", TableEdit{AddRows: true, DropRows: []string{"x"}, Merge: "| A | B |\n|---|---|\n| y | 2 |"}, "| A | B |\n|---|---|\n| y | 2 |", ""},
		"CRLF":                 {"| A | B |\r\n|---|---|\r\n| x | 1 |\r\n\r\nz", TableEdit{AddRows: true, Merge: "| A | B |\n|---|---|\n| y | 2 |"}, "| A | B |\r\n|---|---|\r\n| x | 1 |\r\n| y | 2 |\r\n\r\nz", ""},
		"in a quote":           {"> | A | B |\n> |---|---|\n> | x | 1 |\n", TableEdit{AddRows: true, Merge: "| A | B |\n|---|---|\n| x | 3 |\n| y | 2 |"}, "> | A | B |\n> |---|---|\n> | x | 3 |\n> | y | 2 |\n", ""},
		"in a list":            {"- | A | B |\n  |---|---|\n  | x | 1 |\n", TableEdit{AddRows: true, Merge: "| A | C |\n|---|---|\n| y | 2 |"}, "- | A | B | C |\n  |---|---|---|\n  | x | 1 |  |\n  | y |  | 2 |\n", ""},
		"dropped":              {"| A | B | C |\n|---|---|---|\n| x | 1 | 2 |\n| y | 3 | 4 |\n", TableEdit{DropRows: []string{"`x`"}, DropColumns: []string{"B"}}, "| A | C |\n|---|---|\n| y | 4 |\n", "removed 1 row; removed 1 column"},
		"no first header":      {"| | B |\n|---|---|\n| x | 1 |\n", TableEdit{Merge: "| | B |\n|---|---|\n| x | 2 |"}, "| | B |\n|---|---|\n| x | 2 |\n", ""},
		"in code is none":      {"```\n| A | B |\n|---|---|\n| x | 0 |\n```\n\n| A | B |\n|---|---|\n| x | 1 |\n", TableEdit{Merge: "| A | B |\n|---|---|\n| x | 2 |"}, "```\n| A | B |\n|---|---|\n| x | 0 |\n```\n\n| A | B |\n|---|---|\n| x | 2 |\n", ""},
	} {
		got, _, done, err := editTables(tt.content, []TableEdit{tt.edit}, nil)
		if err != nil || got != tt.want {
			t.Errorf("%s: %v\ngot  %q\nwant %q", name, err, got, tt.want)
			continue
		}
		if tt.done != "" && done[0].Done != tt.done {
			t.Errorf("%s: done %q, want %q", name, done[0].Done, tt.done)
		}
	}
}

func TestEditTablesRefuses(t *testing.T) {
	const content = "# One\n\n| A | B |\n|---|---|\n| x | 1 |\n| y | 2 |\n| y | 3 |\n\n## Deep\n\n| A | C | C |\n|---|---|---|\n| x | 1 | 2 |\n\n# Two\n\n| N | B |\n|---|---|\n| x | 1 |\n\n# None\n"
	merge := func(s string) string { return strings.ReplaceAll(s, "/", "\n") }
	for want, e := range map[string]TableEdit{
		`more than one table in "One" fits: 1 (A, B; 3 rows), 2 (A, C, C; 1 row). Say which one`: {Heading: "One", Merge: merge("|A|B|/|-|-|/|x|1|")},
		`no table in "Two" has "A" as its first column`:                                          {Heading: "Two", Merge: merge("|A|B|/|-|-|/|x|1|")},
		`first column of table 1 in "Two" is not "A"`:                                            {Heading: "Two", Table: 1, Merge: merge("|A|B|/|-|-|/|x|1|")},
		`there is no table 3 in "One"`:                                                           {Heading: "One", Table: 3, DropRows: []string{"x"}},
		`there is no table in "None"`:                                                            {Heading: "None", DropRows: []string{"x"}},
		`the memo has no heading "Three"`:                                                        {Heading: "Three", DropRows: []string{"x"}},
		`more than one row "y"`:                                                                  {Table: 1, Merge: merge("|A|B|/|-|-|/|y|1|")},
		`more than one column "C"`:                                                               {Table: 2, Merge: merge("|A|C|/|-|-|/|x|1|")},
		`has no row "z". Set add_rows`:                                                           {Table: 1, Merge: merge("|A|B|/|-|-|/|x|7|/|z|1|")},
		`drop_rows: the table has no row "z"`:                                                    {Table: 1, DropRows: []string{"z"}},
		"first column names the rows and cannot be removed":                                      {Table: 1, DropColumns: []string{"A"}},
		`"x" is in merge and in drop_rows`:                                                       {Table: 1, DropRows: []string{"x"}, Merge: merge("|A|B|/|-|-|/|x|1|")},
		`"B" is in merge and in drop_columns`:                                                    {Table: 1, DropColumns: []string{"B"}, Merge: merge("|A|B|/|-|-|/|x|1|")},
		"has 3 cells, but the header has 2":                                                      {Table: 1, Merge: merge("|A|B|/|-|-|/|x|1|2|")},
		`"x" occurs twice`:                                                                       {Table: 1, Merge: merge("|A|B|/|-|-|/|x|1|/|x|2|")},
		`two rows are "x"`:                                                                       {Table: 1, Merge: merge("|A|B|/|-|-|/|x|1|/|X|2|")},
		"one Markdown table and nothing else":                                                    {Table: 1, Merge: merge("|A|B|/|-|-|/|x|1|//and")},
		"after is only for new columns":                                                          {Table: 1, After: "A", Merge: merge("|A|B|/|-|-|/|x|1|")},
		"add the columns to change":                                                              {Table: 1, Merge: merge("|A|/|-|/|x|")},
		"give merge, drop_rows or drop_columns":                                                  {Table: 1},
	} {
		_, _, _, err := editTables(content, []TableEdit{{Heading: "Two", DropRows: []string{"x"}}, e}, nil)
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "entry 2") || !strings.Contains(err.Error(), "Nothing was changed") {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
}

// Whatever a table looks like, a change touches the named cells only.
func TestEditTablesKeepsTheRest(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	texts := []string{"", "a", "`c|", `x \| y`, "**b**", "- 1<br>- 2", "é ü", `end\\`, "`q \\| r`"}
	cells := func(content string) [][]string {
		ts := chapter.Tables(content)
		if len(ts) != 1 {
			return nil
		}
		out := [][]string{ts[0].Header.Cells}
		for _, row := range ts[0].Rows {
			out = append(out, row.Cells)
		}
		for i := range out {
			for j := range out[i] {
				out[i][j] = strings.TrimSpace(out[i][j])
			}
			for len(out[i]) < len(ts[0].Columns) {
				out[i] = append(out[i], "")
			}
			out[i] = out[i][:len(ts[0].Columns)]
		}
		return out
	}
	for range 5000 {
		cols, rows := 2+r.IntN(3), 1+r.IntN(4)
		prefix, closing := []string{"", "> ", "  "}[r.IntN(3)], []string{" |", "", "|  "}[r.IntN(3)]
		b := prefix + "| N"
		for i := range cols - 1 {
			b += fmt.Sprintf(" | c%d", i+1)
		}
		b += " |\n" + prefix + strings.Repeat("|---", cols) + "|\n"
		for i := range rows {
			b += prefix + fmt.Sprintf("| r%d", i)
			for range r.IntN(cols + 1) {
				b += " | " + strings.ReplaceAll(texts[r.IntN(len(texts))], "`c|", "`c")
			}
			b += closing + "\n"
		}
		before := cells(b)
		want := make([][]string, len(before))
		for i := range before {
			want[i] = slices.Clone(before[i])
		}
		row, col := r.IntN(rows), 1+r.IntN(cols-1)
		want[row+1][col] = "new"
		e := []TableEdit{{Merge: fmt.Sprintf("| N | c%d |\n|---|---|\n| r%d | new |", col, row)}, {After: "N", Merge: fmt.Sprintf("| N | z |\n|---|---|\n| r%d | Z |", row)}}
		for i := range want {
			v := ""
			if i == 0 {
				v = "z"
			} else if i == row+1 {
				v = "Z"
			}
			want[i] = slices.Insert(want[i], 1, v)
		}
		got, spans, _, err := editTables(b, e, nil)
		if err != nil {
			t.Fatalf("%q: %v", b, err)
		}
		if after := cells(got); !slices.EqualFunc(after, want, slices.Equal) {
			t.Fatalf("from %q\nto   %q\ngot  %q\nwant %q", b, got, after, want)
		}
		// A later change to a row marks all of what an earlier one marked in it.
		if got, spans, _, err = editTables(b, e[:1], nil); err != nil {
			t.Fatal(err)
		}
		var marked []string
		for _, s := range spans {
			marked = append(marked, strings.TrimSpace(got[s.start:s.end]))
		}
		if !slices.Equal(marked, []string{"new"}) {
			t.Fatalf("%q: spans mark %q", got, marked)
		}
	}
}

// Text and tables change together, and the agent learns what happened.
func TestEditMemoTables(t *testing.T) {
	a, f := newApp(t, Options{})
	_, sub, sc := startSubagent(t, a, f)
	defer func() { sub.answer("done"); f.next(t).answer("ok") }()
	report := MemoReport{Minor: true, Status: store.MemoAnswer, Summary: "s"}
	m, err := a.CreateMemo(sc, "Doors", doors, nil, report)
	if err != nil {
		t.Fatal(err)
	}
	e := MemoEdit{Edits: []Replacement{{Old: "Text.", New: "## Bells\n\n| Bell |\n|---|\n| big |"}},
		Tables: []TableEdit{{Merge: "| Name | Wood |\n|---|---|\n| back | fir |"}, {Heading: "Bells", Merge: "| Bell | Tone |\n|---|---|\n| big | low |"}}}
	done, err := a.EditMemoParts(sc, m.ID, e, report)
	if err != nil {
		t.Fatal(err)
	}
	if done.Memo.Version != m.Version+1 || !strings.Contains(done.Memo.Content, "|back| fir |") || !strings.HasSuffix(done.Memo.Content, "| Bell | Tone |\n|---|---|\n| big | low |\n") {
		t.Errorf("content %q", done.Memo.Content)
	}
	if ts := done.Tables; len(ts) != 2 || ts[1].Heading != "Bells" || ts[1].Table != 1 || ts[1].Rows != 1 || !slices.Equal(ts[1].Columns, []string{"Bell", "Tone"}) {
		t.Errorf("tables %+v", ts)
	}
	if len(done.Changed) == 0 {
		t.Error("no passages")
	}
	e.Tables[1].Heading = "Gongs"
	if _, err := a.EditMemoParts(sc, m.ID, MemoEdit{Edits: []Replacement{{New: "x"}}, Tables: e.Tables}, report); err == nil || mustMemo(t, a, m.ID).Content != done.Memo.Content {
		t.Errorf("a refused table changed the memo: %v", err)
	}
}
