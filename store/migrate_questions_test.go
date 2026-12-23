package store

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func TestSplitQuestions(t *testing.T) {
	for _, tt := range []struct {
		name, text string
		want       []string // nil: the text as one question
	}{
		{"numbered", "1. A?\n2. B **b**?", []string{"A?", "B **b**?"}},
		{"other numbers", "3) A?\n3) B?", []string{"A?", "B?"}},
		{"two digits", "9. A?\n   a\n10. B?\n    b", []string{"A?\na", "B?\nb"}},
		{"bullets", "- A?\n- B?", []string{"A?", "B?"}},
		{"one item", "1. A?", []string{"A?"}},
		{"blank lines between", "\n1. A?\n\n2. B?\n", []string{"A?", "B?"}},
		{"Windows line ends", "1. A?\r\n2. B?", []string{"A?", "B?"}},
		{"options and paragraphs in items", "1. A?\n   - x\n     y\n   - z\n\n   More.\n2. B?", []string{"A?\n- x\n  y\n- z\n\nMore.", "B?"}},
		{"code in an item", "1. A?\n   ```\n   1. x\n     y\n   ```\n2. B?", []string{"A?\n```\n1. x\n  y\n```", "B?"}},
		{"paragraph", "A?", nil},
		{"year", "2026. was it?\nYes", nil},
		{"introduction", "Before I go on:\n\n1. A?\n2. B?", nil},
		{"text after", "1. A?\n2. B?\n\nThanks.", nil},
		{"line that is not indented", "1. A\nb?\n2. C?", nil},
		{"two lists", "1. A?\n\n- B?", nil},
		{"options not indented enough", "1. A?\n  - x\n2. B?", nil},
		{"code instead of text", "1.      A?", nil},
		{"empty item", "1. A?\n2.\n3. C?", nil},
		{"rule", "* A?\n* * *\n* B?", nil},
		{"heading", "## Which\n\n1. A?", nil},
	} {
		want := tt.want
		if want == nil {
			want = []string{tt.text}
		}
		got := splitQuestions(tt.text)
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", tt.name, got, want)
		}
		if again := splitQuestions(joinQuestions(got)); !slices.Equal(again, got) {
			t.Errorf("%s: down and up again: %q, want %q", tt.name, again, got)
		}
	}
}

func TestQuestionsMigration(t *testing.T) {
	dir := t.TempDir()
	writeRaw(t, dir, v0Idea+"/idea.json", `{"id":"0123abcd","title":"x","created":"2026-01-02T03:04:05Z"}`)
	writeRaw(t, dir, memoRel(v0MemoA),
		`{"id":"aaaaaaaa","version":7,"content_version":5,"questions":"1. A?\n2. B?","archived_at":"2026-12-01T00:00:00Z","archived_by":"user","extra":1}`)
	writeRaw(t, dir, memoRel(v0MemoB), `{"id":"bbbbbbbb"}`)
	writeSchemaFile(t, dir, `{"version": 3}`)
	check := func(step string, want any) {
		t.Helper()
		a := readRaw(t, dir, memoRel(v0MemoA))
		if !reflect.DeepEqual(a["questions"], want) || a["extra"] != 1.0 || a["version"] != 7.0 || a["content_version"] != 5.0 {
			t.Errorf("%s: memo A = %v; want questions %v, the rest kept", step, a, want)
		}
		if b := readRaw(t, dir, memoRel(v0MemoB)); len(b) != 1 {
			t.Errorf("%s: memo B without questions = %v", step, b)
		}
	}

	if err := Migrate(dir, 4, false, noLog); err != nil {
		t.Fatal(err)
	}
	check("up", []any{"A?", "B?"})
	if err := questionsUp(dir); err != nil { // idempotent
		t.Fatal(err)
	}
	check("up twice", []any{"A?", "B?"})
	data, _ := json.Marshal(readRaw(t, dir, memoRel(v0MemoA)))
	var m Memo
	if err := json.Unmarshal(data, &m); err != nil || !slices.Equal(m.Questions, []string{"A?", "B?"}) {
		t.Errorf("as Memo: %q, %v", m.Questions, err)
	}

	if err := Migrate(dir, 3, false, noLog); err != nil {
		t.Fatal(err)
	}
	check("down", "1. A?\n2. B?")
	if err := questionsDown(dir, false); err != nil {
		t.Fatal(err)
	}
	check("down twice", "1. A?\n2. B?")

	writeRaw(t, dir, memoRel(v0MemoB), `{"id":"bbbbbbbb","questions":" "}`)
	if err := questionsUp(dir); err != nil {
		t.Fatal(err)
	}
	if b := readRaw(t, dir, memoRel(v0MemoB)); len(b) != 1 {
		t.Errorf("blank questions: memo B = %v", b)
	}
}
