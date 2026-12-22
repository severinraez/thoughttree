package store

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

// The tests here use the real migrations.

// readsV2Folder makes dir an ideas folder of schema version 2, with
// transcripts of two agents and of a helper.
func readsV2Folder(t *testing.T, dir string) {
	t.Helper()
	writeRaw(t, dir, v0Idea+"/idea.json", `{"id":"0123abcd","title":"x","created":"2026-01-02T03:04:05Z"}`)
	call := func(time, id, memo string) string {
		return `{"time":"2026-12-01T` + time + `Z","kind":"tool_use","tool":"mcp__thoughttree__get_memo","tool_id":"` + id + `","input":{"memo_id":"` + memo + `"}}` + "\n"
	}
	writeRaw(t, dir, v0Idea+"/transcripts/a0000001.jsonl",
		`{"time":"2026-12-01T10:00:00Z","kind":"prompt","text":"get_memo aaaaaaaa"}`+"\n"+
			call("10:00:01", "t1", v0MemoA)+
			`{"time":"2026-12-01T10:00:02Z","kind":"tool_result","tool_id":"t1","text":"ok"}`+"\n"+
			call("10:00:03", "t2", "deadbeef")+
			`{"time":"2026-12-01T10:00:04Z","kind":"tool_result","tool_id":"t2","text":"not found","is_error":true}`+"\n"+
			`{"time":"2026-12-01T10:00:05Z","kind":"tool_use","tool":"mcp__thoughttree__edit_memo","tool_id":"t3","input":{"memo_id":"bbbbbbbb"}}`+"\n"+
			call("10:00:06", "t4", v0MemoA)+ // again
			call("10:00:09", "t5", v0MemoB)+
			`{"time":"2026-12`) // cut short by a crash
	writeRaw(t, dir, v0Idea+"/transcripts/a0000002.jsonl", call("10:00:07", "t1", v0MemoA))
	writeRaw(t, dir, v0Idea+"/helpers/a0000001/h1.json", `{"id":"h1","agent_id":"a0000001"}`)
	writeRaw(t, dir, v0Idea+"/helpers/a0000001/h1.jsonl", call("10:00:08", "t1", v0MemoA))
	writeRaw(t, dir, v0Idea+"/dropped/20261201T000000Z/transcripts/a0000003.jsonl", call("09:00:00", "t1", v0MemoA))
	writeSchemaFile(t, dir, `{"version": 2}`)
}

func readsOf(t *testing.T, s *Store) []string {
	t.Helper()
	rs, err := s.Reads(v0Idea)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rs {
		got = append(got, r.Time.Format("05")+" "+r.AgentID+"/"+r.Helper+" "+r.MemoID)
	}
	return got
}

var readsV3 = []string{
	"01 a0000001/ aaaaaaaa",
	"07 a0000002/ aaaaaaaa",
	"08 a0000001/h1 aaaaaaaa",
	"09 a0000001/ bbbbbbbb",
}

// Open brings a version 2 folder up, and the store lists the reads.
func TestOpenV2FolderCollectsReads(t *testing.T) {
	dir := t.TempDir()
	readsV2Folder(t, dir)
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	wantSchema(t, dir, map[string]int{"version": latest()})
	if got := readsOf(t, s); !slices.Equal(got, readsV3) {
		t.Errorf("reads = %q, want %q", got, readsV3)
	}
	// What was migrated is not recorded again.
	if added, err := s.AddRead(v0Idea, MemoRead{MemoID: v0MemoA, AgentID: "a0000001", Helper: "h1"}); err != nil || added {
		t.Errorf("AddRead of a migrated read = %v, %v; want false", added, err)
	}
}

// Going up twice changes nothing, down keeps everything, and going up again
// adds what an older build left in the transcripts only.
func TestReadsUpAgain(t *testing.T) {
	dir := t.TempDir()
	readsV2Folder(t, dir)
	if err := readsUp(dir); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, dir)
	if err := readsUp(dir); err != nil {
		t.Fatal(err)
	}
	if err := readsFromTranscripts.down(dir, false); err != nil {
		t.Fatal(err)
	}
	if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
		t.Errorf("up again and down changed files:\nbefore %v\nafter  %v", before, after)
	}

	f, err := os.OpenFile(filepath.Join(dir, v0Idea, "transcripts", "a0000002.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"time":"2026-12-01T10:00:10Z","kind":"tool_use","tool":"mcp__thoughttree__get_memo","tool_id":"t9","input":{"memo_id":"bbbbbbbb"}}` + "\n")
	f.Close()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := readsOf(t, s), append(slices.Clone(readsV3), "10 a0000002/ bbbbbbbb"); !slices.Equal(got, want) {
		t.Errorf("reads = %q, want %q", got, want)
	}
}

// An idea without agents gets no file.
func TestReadsUpWithoutTranscripts(t *testing.T) {
	dir := t.TempDir()
	writeRaw(t, dir, v0Idea+"/idea.json", `{"id":"0123abcd"}`)
	if err := readsUp(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, v0Idea, "reads.jsonl")); !os.IsNotExist(err) {
		t.Errorf("reads.jsonl: %v, want none", err)
	}
}
