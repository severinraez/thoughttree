package web

import (
	"encoding/json"
	"html/template"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func TestGroupActivities(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }
	acts := []store.Activity{
		{Time: at(0), MemoID: "m1", Kind: store.ActivityCreated, AgentID: "a2", Role: store.RoleSubagent, Status: store.MemoOptions},
		{Time: at(1), MemoID: "m1", Kind: store.ActivityUpdated, AgentID: "a2", Role: store.RoleSubagent, Status: store.MemoWaitingForUser, Questions: true},
		{Time: at(2), MemoID: "m2", Kind: store.ActivityUpdated, AgentID: "a1", Role: store.RoleControl},
		{Time: at(3), MemoID: "m1", Kind: store.ActivityUpdated, AgentID: "a2", Role: store.RoleSubagent, Status: store.MemoAnswer},
		{Time: at(4), MemoID: "m1", Kind: store.ActivityUpdated, AgentID: "a2", Role: store.RoleSubagent, Status: store.MemoAnswer},
	}
	type row struct{ memo, label, status string }
	rows := func(runs []run) []row {
		var rs []row
		for _, r := range runs {
			rs = append(rs, row{r.memoID, r.label(), r.status})
		}
		return rs
	}

	// In the sidebar, only activities that follow each other go together.
	got := rows(group(acts, false))
	want := []row{{"m1", "updated 2×", "answer"}, {"m2", "updated", ""}, {"m1", "created, updated", "waiting for user"}}
	if !slices.Equal(got, want) {
		t.Errorf("group = %v, want %v", got, want)
	}
	if runs := group(acts, false); !runs[0].last.Equal(at(4)) || !runs[2].questions {
		t.Errorf("runs = %+v; want the latest time and the latest status's questions", runs)
	}
	// A helper's are apart from its agent's.
	byHelper := slices.Clone(acts)
	byHelper[4].Helper, byHelper[4].HelperTask = "h1", "Prices"
	if runs := group(byHelper, false); len(runs) != 4 || runs[0].helperTask != "Prices" || runs[1].helper != "" {
		t.Errorf("runs with a helper = %+v", runs)
	}
	// For one agent, all of a memo's.
	got = rows(group(acts, true))
	want = []row{{"m1", "created, updated 3×", "answer"}, {"m2", "updated", ""}}
	if !slices.Equal(got, want) {
		t.Errorf("group by memo = %v, want %v", got, want)
	}
}

func TestUpdatesView(t *testing.T) {
	b := houseBackend()
	now := time.Now()
	memos := append(slices.Clone(b.memos["i1"]), store.Memo{ID: "m4", Title: "Old", ArchivedAt: now})
	acts := []store.Activity{
		{Time: now.Add(-9 * time.Minute), MemoID: "m4", Kind: store.ActivityCreated, AgentID: "gone", Role: store.RoleSubagent},
		{Time: now.Add(-8 * time.Minute), MemoID: "m2", Kind: store.ActivityCreated, AgentID: "a3", Role: store.RoleSubagent},
		{Time: now.Add(-5 * time.Minute), MemoID: "m4", Kind: store.ActivityArchived, AgentID: "a1", Role: store.RoleControl},
		{Time: now.Add(-3 * time.Minute), MemoID: "xx", Kind: store.ActivityCreated, AgentID: "a1", Role: store.RoleControl},
		{Time: now.Add(-2 * time.Minute), MemoID: "m1", Kind: store.ActivityUpdated, AgentID: "a1", Role: store.RoleControl},
		{Time: now.Add(-1 * time.Minute), MemoID: "m2", Kind: store.ActivityUpdated, AgentID: "a3", Role: store.RoleSubagent, Status: store.MemoAnswer},
	}
	unread := store.Unread{"m2": {Version: 2}, "m4": {Version: 1}}
	v := newUpdatesView(store.Idea{}, acts, memos, newReplies(acts, nil, memos, b.agents["i1"], unread, nil, now))
	var got []string
	for _, row := range v.Rows {
		r := row.Change
		if r == nil {
			continue // an input of the memos
		}
		got = append(got, strings.Join([]string{r.Memo.ID, r.Label, r.Agent.Label, r.When, flag(r.Unread, "unread"), flag(r.Agent.Running, "running"), flag(r.Agent.Known, "known"), flag(r.Memo.Archived, "archived")}, "|"))
	}
	want := []string{
		"m2|updated|Research balcony alternatives|1 min ago|unread|running|known|",
		"m1|updated|Control agent|2 min ago|||known|",
		"m4|archived|Control agent|5 min ago|||known|archived",
		"m2|created|Research balcony alternatives|8 min ago||running|known|",
		"m4|created|Former agent|9 min ago||||archived",
	}
	if !slices.Equal(got, want) {
		t.Errorf("rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func flag(on bool, name string) string {
	if on {
		return name
	}
	return ""
}

func TestReadMemos(t *testing.T) {
	call := func(tool, memo string) store.TranscriptEntry {
		in, _ := json.Marshal(map[string]string{"memo_id": memo})
		return store.TranscriptEntry{Kind: store.EntryToolUse, Tool: tool, Input: in}
	}
	seen := map[string]bool{"m0": true}
	entries := []store.TranscriptEntry{
		call("mcp__thoughttree__get_memo", "m1"),
		call("mcp__thoughttree__update_memo", "m2"),
		{Kind: store.EntryText, Text: "get_memo m3"},
		call("mcp__thoughttree__get_memo", "m0"),
		call("mcp__thoughttree__get_memo", "m4"),
		call("mcp__thoughttree__get_memo", "m1"),
	}
	if got := readMemos(entries, seen); !slices.Equal(got, []string{"m1", "m4"}) {
		t.Errorf("readMemos = %v, want [m1 m4]", got)
	}
	if !seen["m1"] || !seen["m4"] {
		t.Errorf("seen = %v, want m1 and m4 added", seen)
	}
}

func TestAgentMemos(t *testing.T) {
	b := houseBackend()
	now := time.Now()
	agents := b.agents["i1"]
	a3 := agents[2] // concerns m2
	acts := []store.Activity{
		{Time: now, MemoID: "m3", Kind: store.ActivityUpdated, AgentID: "a3", Role: store.RoleSubagent, Status: store.MemoBuilt},
		{Time: now, MemoID: "m1", Kind: store.ActivityUpdated, AgentID: "a1", Role: store.RoleControl},
	}
	a3.AgentMemos = []string{"h1"}
	memos := append(slices.Clone(b.memos["i1"]),
		store.Memo{ID: "h1", Title: "balcony", Kind: store.KindHandover},
		store.Memo{ID: "n1", Title: "Measurements", Kind: store.KindNotes},
		store.Memo{ID: "m5", Title: "Roof"})
	rows := func(agent store.AgentRecord, acts []store.Activity, read ...string) string {
		var got []string
		for _, r := range newAgentMemos(agent, acts, read, memos, agents, store.Unread{"m3": {}}, now) {
			got = append(got, strings.Join([]string{r.Memo.Kind, r.Memo.ID, r.Label, r.Status, flag(r.Unread, "unread"), flag(r.Memo.Started, "started")}, "|"))
		}
		return strings.Join(got, "\n")
	}
	got := rows(a3, acts, "m1", "m2", "m3", "m5", "n1", "gone")
	want := strings.Join([]string{
		"handover|h1||||",
		"notes|n1|read|||",
		"|m2|read|||started",
		"|m3|updated|built|unread|",
		"|m5|read|||",
		"|m1|read|||",
	}, "\n")
	if got != want {
		t.Errorf("subagent's memos:\n%s\nwant:\n%s", got, want)
	}
	// The control agent has the same list. No memo was named for it.
	a1 := agents[0]
	a1.AgentMemos = []string{"n1"}
	if got, want := rows(a1, acts, "m2"), "notes|n1||||\n|m1|updated|||\n|m2|read|||"; got != want {
		t.Errorf("control agent's memos:\n%s\nwant:\n%s", got, want)
	}
}

func TestPageShowsUpdates(t *testing.T) {
	b := houseBackend()
	b.activities = []store.Activity{
		{Time: time.Now(), MemoID: "m2", Kind: store.ActivityCreated, AgentID: "a3", Role: store.RoleSubagent, Status: store.MemoWaitingForUser, Questions: true},
	}
	b.unread = store.Unread{"m2": {New: true, Version: 1}}
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	for _, want := range []string{
		`id="updates-list" data-live`,
		`data-jump="m2"`,
		`data-open-session="session-a3"`,
		"waiting for you",
		"questions",
		`id="updates-toggle"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
}

func TestSessionHeadListsMemos(t *testing.T) {
	b := houseBackend()
	b.activities = []store.Activity{{Time: time.Now(), MemoID: "m3", Kind: store.ActivityUpdated, AgentID: "a3", Role: store.RoleSubagent}}
	s := &server{b: b, now: time.Now, tmpl: template.Must(template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html"))}
	h, err := s.sessionHead("i1", "a3", []string{"m1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"data-tip-memos", ">started for<", ">updated<", ">read<", `data-jump="m3"`, `data-jump="m1"`, `data-jump="m2"`} {
		if !strings.Contains(h, want) {
			t.Errorf("head lacks %q:\n%s", want, h)
		}
	}
	if h, _ := s.sessionHead("i1", "a4", nil); strings.Contains(h, "data-tip-memos") {
		t.Error("head of an agent without memos lists memos")
	}
}
