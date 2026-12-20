package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The tests here use the real migrations.

const (
	v0Idea  = "0123abcd"
	v0MemoA = "aaaaaaaa"
	v0MemoB = "bbbbbbbb"
)

// v0Folder makes dir an ideas folder of schema version 0 with one idea and
// two linked memos whose links are strings. A memo carries a field this
// build doesn't know, which the migrations must keep.
func v0Folder(t *testing.T, dir string) {
	t.Helper()
	writeRaw(t, dir, v0Idea+"/idea.json", `{"id":"0123abcd","title":"x","created":"2026-01-02T03:04:05Z"}`)
	writeRaw(t, dir, v0Idea+"/memos/"+v0MemoA+".json",
		`{"id":"aaaaaaaa","title":"A","body":"a","links":["bbbbbbbb"],"version":3,"extra":{"n":1.50}}`)
	writeRaw(t, dir, v0Idea+"/memos/"+v0MemoB+".json",
		`{"id":"bbbbbbbb","title":"B","body":"b","links":["aaaaaaaa"]}`)
	writeSchemaFile(t, dir, `{"version": 0}`)
}

func writeRaw(t *testing.T, dir, rel, content string) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// readRaw returns the JSON object in dir/rel, decoded generically.
func readRaw(t *testing.T, dir, rel string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return m
}

func memoRel(id string) string { return v0Idea + "/memos/" + id + ".json" }

func TestLinksUpConvertsStrings(t *testing.T) {
	dir := t.TempDir()
	v0Folder(t, dir)
	if err := linksUp(dir); err != nil {
		t.Fatal(err)
	}
	got := readRaw(t, dir, memoRel(v0MemoA))
	want := map[string]any{
		"id": "aaaaaaaa", "title": "A", "body": "a", "version": 3.0,
		"links": []any{map[string]any{"id": "bbbbbbbb"}},
		"extra": map[string]any{"n": 1.5},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("memo A = %v; want %v", got, want)
	}
}

func TestLinksUpKeepsRecords(t *testing.T) {
	dir := t.TempDir()
	v0Folder(t, dir)
	writeRaw(t, dir, memoRel(v0MemoA),
		`{"id":"aaaaaaaa","links":[{"id":"bbbbbbbb","archived":true},"cccccccc"]}`)
	if err := linksUp(dir); err != nil {
		t.Fatal(err)
	}
	got := readRaw(t, dir, memoRel(v0MemoA))["links"]
	want := []any{
		map[string]any{"id": "bbbbbbbb", "archived": true},
		map[string]any{"id": "cccccccc"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("links = %v; want %v", got, want)
	}
}

func TestLinksUpTwiceIsNoOp(t *testing.T) {
	dir := t.TempDir()
	v0Folder(t, dir)
	if err := linksUp(dir); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, dir)
	if err := linksUp(dir); err != nil {
		t.Fatal(err)
	}
	if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
		t.Errorf("second up changed files:\nbefore %v\nafter  %v", before, after)
	}
}

func TestLinksSkipsFoldersThatAreNoIdeas(t *testing.T) {
	dir := t.TempDir()
	v0Folder(t, dir)
	// No idea.json, and a name that is no ID.
	writeRaw(t, dir, "cccccccc/memos/dddddddd.json", `{"links":["x"]}`)
	writeRaw(t, dir, "notes/memos/dddddddd.json", `{"links":["x"]}`)
	before := snapshot(t, dir)
	if err := linksUp(dir); err != nil {
		t.Fatal(err)
	}
	after := snapshot(t, dir)
	for _, rel := range []string{"/cccccccc/memos/dddddddd.json", "/notes/memos/dddddddd.json"} {
		if before[rel] != after[rel] {
			t.Errorf("%s changed to %s", rel, after[rel])
		}
	}
}

func TestOpenV0FolderLoadsLinks(t *testing.T) {
	dir := t.TempDir()
	v0Folder(t, dir)
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	memos, err := s.Memos(v0Idea)
	if err != nil {
		t.Fatal(err)
	}
	if len(memos) != 2 {
		t.Fatalf("got %d memos; want 2", len(memos))
	}
	for _, m := range memos {
		other := v0MemoB
		if m.ID == v0MemoB {
			other = v0MemoA
		}
		if want := []Link{{ID: other}}; !reflect.DeepEqual(m.Links, want) {
			t.Errorf("memo %s links = %v; want %v", m.ID, m.Links, want)
		}
	}
	wantSchema(t, dir, map[string]int{"version": latest()})
}

// archivedFolder is a v1 folder in which memo A is archived.
func archivedFolder(t *testing.T, dir string) {
	t.Helper()
	writeRaw(t, dir, v0Idea+"/idea.json",
		`{"id":"0123abcd","title":"x","archive_told_at":"2026-12-01T00:00:00Z"}`)
	writeRaw(t, dir, memoRel(v0MemoA),
		`{"id":"aaaaaaaa","links":[{"id":"bbbbbbbb","archived":true}],"archived_at":"2026-12-01T00:00:00Z"}`)
	writeRaw(t, dir, memoRel(v0MemoB),
		`{"id":"bbbbbbbb","links":[{"id":"aaaaaaaa","archived":true}],"extra":true}`)
}

func TestLinksDownRefusesArchived(t *testing.T) {
	dir := t.TempDir()
	archivedFolder(t, dir)
	before := snapshot(t, dir)
	err := linksDown(dir, false)
	if err == nil || !strings.Contains(err.Error(), "1 archived memo") || !strings.Contains(err.Error(), "-force") {
		t.Fatalf("linksDown = %v; want a refusal naming 1 archived memo and -force", err)
	}
	if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
		t.Errorf("refused down changed files:\nbefore %v\nafter  %v", before, after)
	}
}

func TestLinksDownForced(t *testing.T) {
	dir := t.TempDir()
	archivedFolder(t, dir)
	for range 2 { // idempotent
		if err := linksDown(dir, true); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := readRaw(t, dir, v0Idea+"/idea.json"), map[string]any{"id": "0123abcd", "title": "x"}; !reflect.DeepEqual(got, want) {
		t.Errorf("idea = %v; want %v", got, want)
	}
	if got, want := readRaw(t, dir, memoRel(v0MemoA)), map[string]any{"id": "aaaaaaaa", "links": []any{"bbbbbbbb"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("memo A = %v; want %v", got, want)
	}
	if got, want := readRaw(t, dir, memoRel(v0MemoB)), map[string]any{"id": "bbbbbbbb", "links": []any{"aaaaaaaa"}, "extra": true}; !reflect.DeepEqual(got, want) {
		t.Errorf("memo B = %v; want %v", got, want)
	}
}

func TestLinksRoundTrip(t *testing.T) {
	dir := t.TempDir()
	v0Folder(t, dir)
	rels := []string{v0Idea + "/idea.json", memoRel(v0MemoA), memoRel(v0MemoB)}
	before := map[string]map[string]any{}
	for _, rel := range rels {
		before[rel] = readRaw(t, dir, rel)
	}
	if err := linksUp(dir); err != nil {
		t.Fatal(err)
	}
	if err := linksDown(dir, false); err != nil {
		t.Fatal(err)
	}
	for _, rel := range rels {
		if got := readRaw(t, dir, rel); !reflect.DeepEqual(got, before[rel]) {
			t.Errorf("%s = %v; want %v", rel, got, before[rel])
		}
	}
}

func TestMigrateLinksDownFromLatest(t *testing.T) {
	dir := t.TempDir()
	v0Folder(t, dir)
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(dir, 0, false, noLog); err != nil {
		t.Fatal(err)
	}
	wantSchema(t, dir, map[string]int{"version": 0})
	if got := readRaw(t, dir, memoRel(v0MemoA))["links"]; !reflect.DeepEqual(got, []any{"bbbbbbbb"}) {
		t.Errorf("links after Migrate to 0 = %v; want [bbbbbbbb]", got)
	}
}
