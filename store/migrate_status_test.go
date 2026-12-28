package store

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestStatusOptionsMigration(t *testing.T) {
	dir := t.TempDir()
	const agent, helper = v0Idea + "/agents/a1.json", v0Idea + "/helpers/a1/h1.json"
	writeRaw(t, dir, v0Idea+"/idea.json", `{"id":"0123abcd","title":"options","created":"2026-01-02T03:04:05Z"}`)
	writeRaw(t, dir, memoRel(v0MemoA), `{"id":"aaaaaaaa","version":7,"status":"options","content":"options","extra":1}`)
	writeRaw(t, dir, memoRel(v0MemoB), `{"id":"bbbbbbbb","status":"built"}`)
	writeRaw(t, dir, agent, `{"id":"a1","status":"idle","changes":[{"memo_id":"aaaaaaaa","status":"options","summary":"s"},{"memo_id":"bbbbbbbb","status":"answer"}]}`)
	writeRaw(t, dir, helper, `{"id":"h1","status":"finished","changes":[{"memo_id":"aaaaaaaa","status":"options"}]}`)
	kept := `{"memo_id":"bbbbbbbb",  "status":"answer","notes":[{"note":"options"}]}` + "\n"
	cut := `{"memo_id":"aaaaaaaa","status":"opt`
	writeRaw(t, dir, v0Idea+"/activity.jsonl", kept+`{"memo_id":"aaaaaaaa","status":"options","version":3}`+"\n"+cut)
	writeSchemaFile(t, dir, `{"version": 4}`)

	check := func(step string) {
		t.Helper()
		const waiting = "waiting for user"
		for path, want := range map[string]map[string]any{
			memoRel(v0MemoA): {"id": "aaaaaaaa", "version": 7.0, "status": waiting, "content": "options", "extra": 1.0},
			memoRel(v0MemoB): {"id": "bbbbbbbb", "status": "built"},
			agent: {"id": "a1", "status": "idle", "changes": []any{
				map[string]any{"memo_id": "aaaaaaaa", "status": waiting, "summary": "s"},
				map[string]any{"memo_id": "bbbbbbbb", "status": "answer"}}},
			helper: {"id": "h1", "status": "finished", "changes": []any{
				map[string]any{"memo_id": "aaaaaaaa", "status": waiting}}},
		} {
			if got := readRaw(t, dir, path); !reflect.DeepEqual(map[string]any(got), want) {
				t.Errorf("%s: %s = %v, want %v", step, path, got, want)
			}
		}
		data, err := os.ReadFile(filepath.Join(dir, v0Idea, "activity.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		got := string(data)
		if !strings.HasPrefix(got, kept) || !strings.HasSuffix(got, "\n"+cut) ||
			!strings.Contains(got, `"status":"waiting for user"`) || strings.Contains(got, `"status":"options"`) {
			t.Errorf("%s: activities = %s", step, got)
		}
	}

	if err := Migrate(dir, 5, false, noLog); err != nil {
		t.Fatal(err)
	}
	check("up")
	if err := statusOptionsUp(dir); err != nil { // idempotent
		t.Fatal(err)
	}
	check("up twice")
	if err := Migrate(dir, 4, false, noLog); err != nil {
		t.Fatal(err)
	}
	check("down")
}
