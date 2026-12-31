package app

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestPassages(t *testing.T) {
	far := strings.Repeat("\nline", 100)
	long := strings.Repeat("é", 400)
	for name, tt := range map[string]struct {
		content string
		edits   []Replacement
		want    []Passage
	}{
		"none":              {"a", nil, nil},
		"whole line":        {"# A\nred door\nb", []Replacement{{Old: "red", New: "blue"}}, []Passage{{"A", "blue door"}}},
		"in text order":     {"# A\na1" + far + "\n# B\nb1", []Replacement{{Old: "b1", New: "b2"}, {Old: "a1", New: "a22"}}, []Passage{{"A", "a22"}, {"B", "b2"}}},
		"close ones joined": {"a\nb\nc", []Replacement{{Old: "c", New: "z"}, {Old: "a", New: "x"}}, []Passage{{"", "x\nb\nz"}}},
		"edit of an edit":   {"a\nb", []Replacement{{Old: "b", New: "b c d"}, {Old: "c", New: "long"}}, []Passage{{"", "b long d"}}},
		"deleted":           {"one two three", []Replacement{{Old: " two", New: ""}}, []Passage{{"", "one three"}}},
		"appended":          {"a" + far + "\n\n\n", []Replacement{{Old: "", New: "# End\nz"}}, []Passage{{"End", "# End\nz"}}},
		"long change":       {"a", []Replacement{{Old: "a", New: long}}, []Passage{{"", strings.Repeat("é", 125) + " […] " + strings.Repeat("é", 125)}}},
		"long line":         {long + "x" + long, []Replacement{{Old: "x", New: "y"}}, []Passage{{"", "…" + strings.Repeat("é", 60) + "y" + strings.Repeat("é", 60) + "…"}}},
	} {
		content, spans, err := replace(tt.content, tt.edits)
		if err != nil {
			t.Fatal(err)
		}
		got, more := passages(content, spans)
		if !slices.Equal(got, tt.want) || more != 0 {
			t.Errorf("%s: %q, %d more; want %q", name, got, more, tt.want)
		}
	}

	// Many changes are not all given back.
	var content strings.Builder
	var edits []Replacement
	for i := range 60 {
		mark := string(rune('A'+i%26)) + string(rune('a'+i/26))
		content.WriteString(mark + strings.Repeat("ö", 300) + "\n")
		edits = append(edits, Replacement{Old: mark, New: "<" + mark + ">"})
	}
	text, spans, err := replace(content.String(), edits)
	if err != nil {
		t.Fatal(err)
	}
	got, more := passages(text, spans)
	total := 0
	for _, p := range got {
		total += len(p.Text)
		if !utf8.ValidString(p.Text) {
			t.Errorf("cut inside a character: %q", p.Text)
		}
	}
	if more == 0 || len(got)+more != 60 || total > passagesTotal {
		t.Errorf("%d passages with %d bytes, %d more", len(got), total, more)
	}
}
