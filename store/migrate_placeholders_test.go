package store

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const v5Note, v5Agent = v0Idea + "/user-memos/cccccccc.json", v0Idea + "/agents/a1.json"

// v5Folder makes dir an ideas folder of schema version 5 with three placeholders:
// one with an addition, linked from memo A; one linked from a note; and one for
// an input that is gone.
func v5Folder(t *testing.T, dir string) {
	t.Helper()
	writeRaw(t, dir, v0Idea+"/idea.json", `{"id":"0123abcd","title":"x","created":"2026-01-02T03:04:05Z","inputs":[
		{"id":"00000001","text":"## Rain barrels\nsize","time":"2026-01-02T03:04:05Z","at":{"X":1,"Y":2},"link_to":"aaaaaaaa"},
		{"id":"00000002","text":"and weight","time":"2026-01-02T03:04:06Z","adds_to":"00000001"},
		{"id":"00000003","text":"from a note","time":"2026-01-02T03:04:07Z","link_to":"cccccccc"},
		{"id":"00000004","text":"done","time":"2026-01-02T03:04:08Z"}]}`)
	writeRaw(t, dir, memoRel(v0MemoA), `{"id":"aaaaaaaa","version":3,"title":"A","content":"a","links":[{"id":"bbbbbbbb"}],"extra":1}`)
	writeRaw(t, dir, memoRel(v0MemoB), `{"id":"bbbbbbbb","version":1,"title":"B","content":"b","links":[{"id":"aaaaaaaa"}]}`)
	writeRaw(t, dir, v5Note, `{"id":"cccccccc","version":1,"title":"secret"}`)
	writeRaw(t, dir, v0Idea+"/layout.json", `{"aaaaaaaa":{"x":0,"y":0},"new-00000001":{"x":400,"y":10},"new-00000003":{"x":800,"y":10},"new-0000000f":{"x":9,"y":9}}`)
	writeRaw(t, dir, v5Agent, `{"id":"a1","role":"subagent","status":"suspended","current":{"text":"t","inputs":["00000001"]},"queue":[{"text":"u","inputs":["00000002"],"result_of":"00000001"},{"text":"v","inputs":["00000004"]},{"text":"w","inputs":["00000003"],"result_memo":"bbbbbbbb"}]}`)
	writeSchemaFile(t, dir, `{"version": 5}`)
}

func TestPlaceholdersUp(t *testing.T) {
	dir := t.TempDir()
	v5Folder(t, dir)
	if err := Migrate(dir, 6, false, noLog); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	memos, err := s.Memos(v0Idea)
	if err != nil {
		t.Fatal(err)
	}
	placeholders := slices.DeleteFunc(slices.Clone(memos), func(m Memo) bool { return !m.Placeholder })
	if len(memos) != 4 || len(placeholders) != 2 {
		t.Fatalf("memos %+v", memos)
	}
	barrels, note := placeholders[0], placeholders[1]
	if barrels.Title != "Rain barrels" || barrels.StartedFrom != v0MemoA || !slices.Equal(barrels.For, []string{"00000001", "00000002"}) || !barrels.hasLink(v0MemoA) {
		t.Errorf("the placeholder linked from a memo is %+v", barrels)
	}
	if note.Title != "from a note" || note.StartedFrom != "" || len(note.Links) > 0 || !slices.Equal(note.For, []string{"00000003"}) {
		t.Errorf("the placeholder linked from a note is %+v", note)
	}
	if a := readRaw(t, dir, memoRel(v0MemoA)); a["version"] != 4.0 || a["extra"] != 1.0 || len(a["links"].([]any)) != 2 {
		t.Errorf("memo A is %v", a)
	}
	if u := readRaw(t, dir, v5Note); !reflect.DeepEqual(u["links"], []any{note.ID}) {
		t.Errorf("the note is %v", u)
	}
	l, err := s.Layout(v0Idea)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Layout{v0MemoA: {}, barrels.ID: {X: 400, Y: 10}, note.ID: {X: 800, Y: 10}}); !maps.Equal(l, want) {
		t.Errorf("layout %v, want %v", l, want)
	}
	rec, err := s.Agent(v0Idea, "a1")
	if err == nil {
		t.Fatalf("agent a1 has no valid ID: %+v", rec)
	}
	raw := readRaw(t, dir, v5Agent)
	queue := raw["queue"].([]any)
	results := []any{raw["current"].(map[string]any)["result_memo"]}
	for _, m := range queue {
		results = append(results, m.(map[string]any)["result_memo"])
	}
	if want := []any{barrels.ID, barrels.ID, nil, v0MemoB}; !reflect.DeepEqual(results, want) {
		t.Errorf("results go into %v, want %v", results, want)
	}
}

// A step that is cut off runs again, perhaps before the layout was written.
func TestPlaceholdersUpAgain(t *testing.T) {
	dir := t.TempDir()
	v5Folder(t, dir)
	layout := `{"aaaaaaaa":{"x":0,"y":0},"new-00000001":{"x":400,"y":10},"new-00000003":{"x":800,"y":10},"new-0000000f":{"x":9,"y":9}}`
	if err := placeholdersUp(dir); err != nil {
		t.Fatal(err)
	}
	want := snapshot(t, dir)
	for _, cut := range []bool{false, true} {
		if cut {
			writeRaw(t, dir, v0Idea+"/layout.json", layout)
		}
		if err := placeholdersUp(dir); err != nil {
			t.Fatal(err)
		}
		if got := snapshot(t, dir); !maps.Equal(got, want) {
			t.Errorf("cut off before the layout (%v): got\n%v\nwant\n%v", cut, got, want)
		}
	}
}

func TestPlaceholdersDown(t *testing.T) {
	dir := t.TempDir()
	v5Folder(t, dir)
	if err := Migrate(dir, 6, false, noLog); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, dir)
	if err := placeholdersDown(dir, false); err == nil || !strings.Contains(err.Error(), "2 placeholders") || !strings.Contains(err.Error(), "-force") {
		t.Fatalf("down without force: %v", err)
	}
	if got := snapshot(t, dir); !maps.Equal(got, before) {
		t.Error("the refusal changed something")
	}
	for range 2 { // idempotent
		if err := placeholdersDown(dir, true); err != nil {
			t.Fatal(err)
		}
		for path, text := range snapshot(t, dir) {
			if strings.Contains(path, "/memos/") && (strings.Contains(text, "placeholder") || strings.Contains(text, "started_from") || strings.Contains(text, `"for"`)) {
				t.Errorf("%s is %s", path, text)
			}
		}
	}
	// Without placeholders nothing is lost, so it needs no force.
	if err := placeholdersDown(dir, false); err != nil {
		t.Error(err)
	}
}

func TestPlaceholderFlagOnlyGoesOff(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idea, err := s.CreateIdea("x")
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.CreateMemo(idea.ID, Memo{Title: "t", Placeholder: true, StartedFrom: "aaaaaaaa", For: []string{"00000001"}})
	if err != nil {
		t.Fatal(err)
	}
	m.Title, m.Status = "better", MemoAnswer
	if m, err = s.UpdateMemo(idea.ID, m); err != nil || !m.Placeholder {
		t.Fatalf("a title alone: %+v, %v", m, err)
	}
	created := m.Created
	m.Content = "an outline"
	if m, err = s.UpdateMemo(idea.ID, m); err != nil || m.Placeholder || m.StartedFrom != "" || m.For != nil || !m.Created.After(created) {
		t.Fatalf("with content: %+v, %v", m, err)
	}
	m.Content, m.Placeholder = "", true
	if _, err = s.UpdateMemo(idea.ID, m); err == nil {
		t.Error("a memo became a placeholder")
	}
}
