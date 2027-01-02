package mcpserver

import (
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// Agents see which memos are placeholders, and fill them in.
func TestPlaceholder(t *testing.T) {
	a, f, h, idea := setup(t)
	f.hold = "keep working" // only a working agent may write memos
	control := connect(t, h, f.token(t, 0))
	if err := a.InputWith(idea.ID, "", "", "Compare roofs", nil, store.InputOptions{At: &store.Position{}}); err != nil {
		t.Fatal(err)
	}
	type ref struct {
		ID          string `json:"id"`
		Title       string `json:"title"`
		Placeholder bool   `json:"placeholder"`
		Version     int    `json:"version"`
		Inputs      []struct {
			ID string `json:"id"`
		} `json:"inputs"`
	}
	var all, found struct {
		Memos []ref `json:"memos"`
	}
	if res := call(t, control, "get_idea", map[string]any{}, &all); res.IsError || len(all.Memos) != 1 || !all.Memos[0].Placeholder {
		t.Fatalf("get_idea: %s", text(res))
	}
	id := all.Memos[0].ID
	if res := call(t, control, "search_memos", map[string]any{"query": "roofs"}, &found); res.IsError || len(found.Memos) != 1 || !found.Memos[0].Placeholder {
		t.Errorf("search_memos: %s", text(res))
	}
	var m ref
	if res := call(t, control, "get_memo", map[string]any{"memo_id": id}, &m); res.IsError || !m.Placeholder || len(m.Inputs) != 1 {
		t.Fatalf("get_memo: %s", text(res))
	}
	in := []string{m.Inputs[0].ID}
	if res := call(t, control, "spawn_agent", map[string]any{"result_in": id, "task": "Roofs", "inputs": in, "note": f.hold}, nil); res.IsError {
		t.Fatal(text(res))
	}
	sub := connect(t, h, f.token(t, 1))
	write := map[string]any{"title": "Roofs", "content": "Tiles", "input_ids": in, "minor": true, "status": "answer", "summary": "s"}
	write["link_to"] = []string{}
	if res := call(t, sub, "create_memo", write, nil); !res.IsError || !strings.Contains(text(res), id) {
		t.Errorf("create_memo: %s", text(res))
	}
	delete(write, "link_to")
	write["memo_id"], write["version"] = id, m.Version
	if res := call(t, sub, "update_memo", write, nil); res.IsError {
		t.Fatalf("update_memo: %s", text(res))
	}
	m = ref{}
	if res := call(t, control, "get_memo", map[string]any{"memo_id": id}, &m); res.IsError || m.Placeholder || strings.Contains(text(res), "placeholder") {
		t.Errorf("get_memo afterwards: %s", text(res))
	}
}
