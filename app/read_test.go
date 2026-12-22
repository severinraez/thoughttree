package app

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/store"
)

// Memos count as read by whoever opened them: the control agent, a subagent
// or its helper, each once.
func TestReads(t *testing.T) {
	w := startWork(t, Options{})
	ctl, sub := w.ctl.caller(t, w.a), w.job.caller(t, w.a)
	m, err := w.a.CreateMemo(ctl, "Doors", "oak", nil, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	w.job.helper("h1", "Licences")
	use := func(id, helper string) {
		w.job.cfg.OnEvent(agents.Event{Kind: agents.EventToolUse, Helper: helper, Tool: "mcp__thoughttree__get_memo", ToolID: id})
	}
	use("t1", "")
	use("t2", "h1")
	open := func(c Caller, use string) {
		t.Helper()
		c.ToolUse = use
		if got, err := w.a.OpenMemo(c, m.ID); err != nil || got.Content != "oak" {
			t.Fatalf("OpenMemo = %+v, %v", got, err)
		}
	}
	changed, cancel := w.a.SubscribeTranscript(w.idea, w.sub)
	defer cancel()
	open(ctl, "")
	select {
	case <-changed:
		t.Error("the subagent's watchers were told of the control agent's read")
	default:
	}
	open(sub, "t1")
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Error("the subagent's watchers were not told of its read")
	}
	open(sub, "t2")
	open(sub, "t1") // again
	if _, err := w.a.OpenMemo(sub, "00000000"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("open a missing memo: %v", err)
	}
	if _, err := w.a.GetMemo(sub, m.ID); err != nil { // the app's own lookup
		t.Fatal(err)
	}

	want := []string{w.control + "//" + m.ID, w.sub + "//" + m.ID, w.sub + "/h1/" + m.ID}
	check := func(a *App) {
		t.Helper()
		rs, err := a.Reads(w.idea)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range rs {
			got = append(got, r.AgentID+"/"+r.Helper+"/"+r.MemoID)
		}
		if !slices.Equal(got, want) {
			t.Errorf("reads = %v, want %v", got, want)
		}
	}
	check(w.a)
	a, _ := reopen(t, w.crash(t), Options{})
	check(a)
	w.job.answer("done")
}
