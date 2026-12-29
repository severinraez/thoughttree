package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// No tool gives an agent anything of a user memo, or changes one, not even with
// its ID.
func TestAgentsDontSeeUserMemos(t *testing.T) {
	a, f, h, idea := setup(t)
	control := connect(t, h, f.token(t, 0))
	var roof createMemoOutput
	if res := call(t, control, "create_memo", map[string]any{"title": "Roof", "content": "Tiles", "link_to": []string{}, "input_ids": []string{}, "minor": true}, &roof); res.IsError {
		t.Fatal(text(res))
	}
	u, err := a.CreateUserMemo(idea.ID, store.Position{})
	if err != nil {
		t.Fatal(err)
	}
	if u, err = a.SaveUserMemo(idea.ID, u.ID, u.Version, "Zebra title", "Zebra text about the Roof"); err != nil {
		t.Fatal(err)
	}
	if err := a.Link(idea.ID, u.ID, roof.MemoID); err != nil {
		t.Fatal(err)
	}
	var sub struct {
		AgentID string `json:"agent_id"`
	}
	if res := call(t, control, "spawn_agent", map[string]any{"result_in": "new", "task": "Look", "note": "p"}, &sub); res.IsError {
		t.Fatal(text(res))
	}
	subagent := connect(t, h, f.token(t, 1))

	check := func(who, tool string, args map[string]any, wantErr bool) {
		t.Helper()
		cs := control
		if who == "subagent" {
			cs = subagent
		}
		res := call(t, cs, tool, args, nil)
		if res.IsError != wantErr {
			t.Errorf("%s: %s %v: error %v, want %v: %s", who, tool, args, res.IsError, wantErr, text(res))
		}
		if wantErr && strings.Contains(text(res), "validating") {
			t.Errorf("%s: %s %v: the test has wrong arguments: %s", who, tool, args, text(res))
		}
		all, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(all), "Zebra") || !wantErr && strings.Contains(string(all), u.ID) {
			t.Errorf("%s: %s %v tells of the user memo: %s", who, tool, args, all)
		}
	}
	for _, archived := range []bool{false, true} {
		if archived {
			if err := a.ArchiveMemo(idea.ID, u.ID); err != nil {
				t.Fatal(err)
			}
		}
		for _, who := range []string{"control", "subagent"} {
			check(who, "get_idea", map[string]any{"archived": true}, false)
			check(who, "search_memos", map[string]any{"query": "roof", "archived": true}, false)
			check(who, "search_memos", map[string]any{"query": "zebra", "archived": true}, false)
			check(who, "get_memo", map[string]any{"memo_id": roof.MemoID, "archived": true}, false)
			check(who, "get_memo", map[string]any{"memo_id": u.ID}, true)
			with := func(args map[string]any) map[string]any {
				args["input_ids"], args["minor"] = []string{}, true
				if who == "subagent" {
					args["status"], args["summary"] = "answer", "x"
				}
				return args
			}
			check(who, "edit_memo", with(map[string]any{"memo_id": u.ID, "edits": []map[string]any{{"old": "text", "new": "gone"}}}), true)
			check(who, "update_memo", with(map[string]any{"memo_id": u.ID, "version": u.Version, "content": "gone"}), true)
			check(who, "link_memos", map[string]any{"a": u.ID, "b": roof.MemoID}, true)
			check(who, "create_memo", with(map[string]any{"title": "New", "content": "x", "link_to": []string{u.ID}}), true)
		}
		check("control", "archive_memos", map[string]any{"memo_ids": []string{u.ID}}, true)
		check("control", "list_agents", map[string]any{}, false)
	}
	if got, err := a.UserMemo(idea.ID, u.ID); err != nil || got.Content != u.Content || got.Version != u.Version {
		t.Errorf("an agent changed the user memo to %+v, %v", got, err)
	}
}
