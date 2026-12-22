package store

import (
	"reflect"
	"strings"
	"testing"
)

// The tests here use the real migrations.

// archivedByV1Folder makes dir an ideas folder of schema version 1 with an
// archived memo A and a live memo B.
func archivedByV1Folder(t *testing.T, dir string) {
	t.Helper()
	writeRaw(t, dir, v0Idea+"/idea.json", `{"id":"0123abcd","title":"x","created":"2026-01-02T03:04:05Z"}`)
	writeRaw(t, dir, memoRel(v0MemoA),
		`{"id":"aaaaaaaa","links":[{"id":"bbbbbbbb","archived":true}],"archived_at":"2026-12-01T00:00:00Z","extra":1}`)
	writeRaw(t, dir, memoRel(v0MemoB),
		`{"id":"bbbbbbbb","links":[{"id":"aaaaaaaa","archived":true}]}`)
	writeSchemaFile(t, dir, `{"version": 1}`)
}

func TestArchivedByUp(t *testing.T) {
	dir := t.TempDir()
	archivedByV1Folder(t, dir)
	for range 2 { // idempotent
		if err := archivedByUp(dir); err != nil {
			t.Fatal(err)
		}
	}
	a := readRaw(t, dir, memoRel(v0MemoA))
	if a["archived_by"] != "user" || a["extra"] != 1.0 {
		t.Errorf("memo A = %v; want archived_by user, extra kept", a)
	}
	if b := readRaw(t, dir, memoRel(v0MemoB)); b["archived_by"] != nil {
		t.Errorf("live memo B got archived_by: %v", b)
	}
}

func TestArchivedByUpKeepsAgent(t *testing.T) {
	dir := t.TempDir()
	archivedByV1Folder(t, dir)
	writeRaw(t, dir, memoRel(v0MemoA), `{"id":"aaaaaaaa","archived_at":"2026-12-01T00:00:00Z","archived_by":"c0ffee00"}`)
	if err := archivedByUp(dir); err != nil {
		t.Fatal(err)
	}
	if got := readRaw(t, dir, memoRel(v0MemoA))["archived_by"]; got != "c0ffee00" {
		t.Errorf("archived_by = %v; want c0ffee00", got)
	}
}

func TestArchivedByDownRefusesAgent(t *testing.T) {
	dir := t.TempDir()
	archivedByV1Folder(t, dir)
	writeRaw(t, dir, memoRel(v0MemoA), `{"id":"aaaaaaaa","archived_at":"2026-12-01T00:00:00Z","archived_by":"c0ffee00"}`)
	before := snapshot(t, dir)
	err := archivedByDown(dir, false)
	if err == nil || !strings.Contains(err.Error(), "1 memo was archived by an agent") || !strings.Contains(err.Error(), "-force") {
		t.Fatalf("archivedByDown = %v; want a refusal naming 1 memo and -force", err)
	}
	if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
		t.Errorf("refused down changed files:\nbefore %v\nafter  %v", before, after)
	}
	for range 2 { // idempotent
		if err := archivedByDown(dir, true); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := readRaw(t, dir, memoRel(v0MemoA)), map[string]any{"id": "aaaaaaaa", "archived_at": "2026-12-01T00:00:00Z"}; !reflect.DeepEqual(got, want) {
		t.Errorf("memo A = %v; want %v", got, want)
	}
}

func TestArchivedByRoundTrip(t *testing.T) {
	dir := t.TempDir()
	archivedByV1Folder(t, dir)
	rels := []string{v0Idea + "/idea.json", memoRel(v0MemoA), memoRel(v0MemoB)}
	before := map[string]map[string]any{}
	for _, rel := range rels {
		before[rel] = readRaw(t, dir, rel)
	}
	if err := archivedByUp(dir); err != nil {
		t.Fatal(err)
	}
	// Archived by the user only: down needs no force.
	if err := archivedByDown(dir, false); err != nil {
		t.Fatal(err)
	}
	for _, rel := range rels {
		if got := readRaw(t, dir, rel); !reflect.DeepEqual(got, before[rel]) {
			t.Errorf("%s = %v; want %v", rel, got, before[rel])
		}
	}
}

// Open brings a version 1 folder up, and the store reads who archived.
func TestOpenV1FolderLoadsArchivedBy(t *testing.T) {
	dir := t.TempDir()
	archivedByV1Folder(t, dir)
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	wantSchema(t, dir, map[string]int{"version": latest()})
	m, err := s.Memo(v0Idea, v0MemoA)
	if err != nil || m.ArchivedBy != ArchivedByUser {
		t.Errorf("Memo = %+v, %v; want archived by the user", m, err)
	}
}
