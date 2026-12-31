package mcpserver

import (
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/severinraez/thoughttree/store"
)

const parts = "Ten parts.\n\n# Doors\n\nOak.\n\n## Locks\n\nSteel.\n\n# Windows\n\nGlass."

// create makes a memo as the control agent and returns its ID.
func create(t *testing.T, call func(name string, args map[string]any, out any), content string) string {
	t.Helper()
	var out createMemoOutput
	call("create_memo", map[string]any{"input_ids": []string{}, "minor": true, "title": "Parts", "content": content, "questions": []string{"Which *wood*?"}}, &out)
	return out.MemoID
}

func TestGetMemoChapter(t *testing.T) {
	a, f, h, idea := setup(t)
	cs := connect(t, h, f.token(t, 0))
	do := func(name string, args map[string]any, out any) {
		t.Helper()
		if res := call(t, cs, name, args, out); res.IsError {
			t.Fatal(text(res))
		}
	}
	id := create(t, do, parts)
	if err := a.Input(idea.ID, id, "", "more", nil); err != nil {
		t.Fatal(err)
	}

	var m memoOutput
	do("get_memo", map[string]any{"memo_id": id, "heading": "doors"}, &m)
	if m.Content != "# Doors\n\nOak.\n\n## Locks\n\nSteel.\n\n" || m.Questions != nil || m.Inputs != nil || m.Chapters != nil || m.Title != "Parts" {
		t.Errorf("chapter = %+v", m)
	}
	version := m.Version
	m = memoOutput{}
	do("get_memo", map[string]any{"memo_id": id, "heading": "Doors", "since_version": version}, &m)
	if !m.Unchanged || m.Content != "" {
		t.Errorf("unchanged chapter = %+v", m)
	}
	m = memoOutput{}
	do("get_memo", map[string]any{"memo_id": id, "outline": true}, &m)
	want := []chapterInfo{{"Doors", "doors", 1, 33}, {"Locks", "locks", 2, 18}, {"Windows", "windows", 1, 17}}
	if m.Content != "Ten parts.\n\n" || !slices.Equal(m.Chapters, want) || len(m.Questions) != 1 || len(m.Inputs) != 1 {
		t.Errorf("outline = %+v", m)
	}
	if res := call(t, cs, "get_memo", map[string]any{"memo_id": id, "heading": "Roof"}, nil); !res.IsError || !strings.Contains(text(res), `"Doors", "Locks", "Windows"`) {
		t.Errorf("unknown heading: %s", text(res))
	}
	if res := call(t, cs, "get_memo", map[string]any{"memo_id": id, "heading": "Doors", "outline": true}, nil); !res.IsError {
		t.Error("heading and outline together succeeded")
	}

	// A long memo comes with its outline, before the content.
	long := create(t, do, parts+strings.Repeat("\nPane.", longMemo))
	m = memoOutput{}
	res := call(t, cs, "get_memo", map[string]any{"memo_id": long}, &m)
	if len(m.Chapters) != 3 || !strings.HasSuffix(m.Content, "Pane.") {
		t.Errorf("long memo: %d chapters", len(m.Chapters))
	}
	if s := text(res); strings.Index(s, `"chapters"`) > strings.Index(s, `"content"`) {
		t.Error("the outline comes after the content")
	}
}

func TestSearchShowsLines(t *testing.T) {
	m := store.Memo{Content: "An İOak door.\n\n# Doors\n" + strings.Repeat("x ", 100) + "oak" + strings.Repeat(" y", 100) + "\noak 3\noak 4", Questions: []string{"Which\nOAK?"}}
	got, more := matches(m, "Oak")
	want := []match{
		{Line: "An İOak door."},
		{Heading: "Doors", Line: "…" + strings.TrimSpace(strings.Repeat("x ", 40)) + " oak" + strings.Repeat(" y", 40) + "…"},
		{Heading: "Doors", Line: "oak 3"},
	}
	if !slices.Equal(got, want) || more != 2 {
		t.Errorf("matches = %+v, %d more", got, more)
	}
	if got, _ := matches(store.Memo{Questions: []string{"Which\nOAK?"}}, "oak"); len(got) != 1 || got[0] != (match{Question: true, Line: "OAK?"}) {
		t.Errorf("in a question: %+v", got)
	}

	_, f, h, _ := setup(t)
	cs := connect(t, h, f.token(t, 0))
	create(t, func(name string, args map[string]any, out any) { call(t, cs, name, args, out) }, parts)
	var out searchOutput
	call(t, cs, "search_memos", map[string]any{"query": "STEEL"}, &out)
	if len(out.Memos) != 1 || out.Memos[0].Title != "Parts" || len(out.Memos[0].Matches) != 1 || out.Memos[0].Matches[0] != (match{Heading: "Locks", Line: "Steel."}) {
		t.Errorf("search = %+v", out)
	}
}

// The control agent asks the user and takes answered questions out itself.
func TestControlQuestions(t *testing.T) {
	a, f, h, idea := setup(t)
	cs := connect(t, h, f.token(t, 0))
	do := func(name string, args map[string]any, out any) {
		t.Helper()
		args["input_ids"], args["minor"] = []string{}, true
		if res := call(t, cs, name, args, out); res.IsError {
			t.Fatal(text(res))
		}
	}
	check := func(what string, want ...string) int {
		t.Helper()
		ms, err := a.Memos(idea.ID)
		if err != nil || len(ms) != 1 || !slices.Equal(ms[0].Questions, want) {
			t.Fatalf("%s: %+v, %v; want questions %q", what, ms, err, want)
		}
		return ms[0].Version
	}
	id := create(t, do, parts)
	check("created", "Which *wood*?")
	var out updateMemoOutput
	do("edit_memo", map[string]any{"memo_id": id, "edits": []replacement{{Old: "Glass", New: "Clear glass"}}}, &out)
	check("edited without questions", "Which *wood*?")
	if len(out.Changed) != 1 || out.Changed[0] != (passage{Heading: "Windows", Text: "Clear glass."}) {
		t.Errorf("changed = %+v", out)
	}
	do("edit_memo", map[string]any{"memo_id": id, "questions": []string{}}, nil)
	v := check("edited")
	do("update_memo", map[string]any{"memo_id": id, "version": v, "content": "x", "questions": []string{"Which roof?"}}, nil)
	check("updated", "Which roof?")
}

func TestListAgentsTools(t *testing.T) {
	_, f, h, _ := setup(t)
	cs := connect(t, h, f.token(t, 0))
	call(t, cs, "spawn_agent", map[string]any{"result_in": "new", "task": "with", "note": "p", "tools": []string{"Read", "Edit"}}, nil)
	call(t, cs, "spawn_agent", map[string]any{"result_in": "new", "task": "none", "note": "p"}, nil)
	var out struct{ Agents []map[string]any }
	call(t, cs, "list_agents", nil, &out)
	for _, ag := range out.Agents {
		tools, ok := ag["tools"].([]any)
		switch ag["task"] {
		case "with":
			if !slices.Equal(tools, []any{"Read", "Edit"}) {
				t.Errorf("tools = %v", ag["tools"])
			}
		case "none": // not the same as unknown
			if !ok || len(tools) != 0 {
				t.Errorf("without tools: %v", ag["tools"])
			}
		default:
			if _, ok := ag["tools"]; ok {
				t.Errorf("%v has tools %v", ag["role"], ag["tools"])
			}
		}
	}
	if len(out.Agents) != 3 {
		t.Errorf("%d agents", len(out.Agents))
	}
}

func TestEditMemoTables(t *testing.T) {
	_, f, h, _ := setup(t)
	cs := connect(t, h, f.token(t, 0))
	do := func(args map[string]any, out any) *mcp.CallToolResult {
		t.Helper()
		args["input_ids"], args["minor"] = []string{}, true
		return call(t, cs, "edit_memo", args, out)
	}
	var made createMemoOutput
	call(t, cs, "create_memo", map[string]any{"title": "t", "content": "# Doors\n\n| Door | Wood |\n|---|---|\n| front | oak |\n| back | |", "input_ids": []string{}, "minor": true}, &made)
	var out updateMemoOutput
	edit := map[string]any{"heading": "Doors", "merge": "| Door | Lock |\n|---|---|\n| front | steel |"}
	if res := do(map[string]any{"memo_id": made.MemoID, "tables": []any{edit}}, &out); res.IsError {
		t.Fatal(text(res))
	}
	if len(out.Tables) != 1 || !slices.Equal(out.Tables[0].Columns, []string{"Door", "Wood", "Lock"}) || !strings.Contains(out.Tables[0].Done, `1 row empty in "Lock"`) || len(out.Changed) == 0 {
		t.Errorf("got %+v", out)
	}
	edit["merge"] = "| Door | Lock |\n|---|---|\n| side | steel |"
	if res := do(map[string]any{"memo_id": made.MemoID, "tables": []any{edit}}, nil); !res.IsError || !strings.Contains(text(res), `no row "side"`) {
		t.Errorf("unknown row: %q", text(res))
	}
}
