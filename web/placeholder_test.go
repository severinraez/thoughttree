package web

import (
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// The placeholders are those in the layout, and take up room on the canvas.
func TestPlaceholders(t *testing.T) {
	now := time.Now()
	idea := store.Idea{ID: "i1", Inputs: []store.Input{{ID: "a", Text: "a *roof*"}, {ID: "b"}, {ID: "done"}}}
	frames := store.Layout{store.PlaceholderID("a"): {X: 1200, Y: 960}, store.PlaceholderID("b"): {X: -400}}
	progress := []store.InputProgress{{InputID: "a", Kind: store.InputSent}, {InputID: "b", Kind: store.InputSent}}
	agents := []store.AgentRecord{
		{ID: "c", Role: store.RoleControl, Status: store.StatusRunning, Current: &store.Message{Inputs: []string{"a"}}},
		{ID: "s", Role: store.RoleSubagent, Status: store.StatusSuspended, Queue: []store.Message{{Inputs: []string{"b"}}}},
	}
	p := ideaPage{Width: 800, Height: 600}
	p.setPlaceholders(idea, frames, newReplies(nil, progress, nil, agents, runners.Default(), nil, nil, now))
	if len(p.Placeholders) != 2 {
		t.Fatalf("%d placeholders, want 2", len(p.Placeholders))
	}
	a, b := p.Placeholders[0], p.Placeholders[1]
	if a.ID != "new-a" || a.X != 1240 || !a.Working || !strings.Contains(string(a.Inputs[0].Text), "<em>roof</em>") {
		t.Errorf("first placeholder: %+v", a)
	}
	if b.ID != "new-b" || b.Working {
		t.Errorf("second placeholder, whose agent is suspended: %+v", b)
	}
	if p.Width != 1240+320+80 || p.Height != 1000+440+80 || p.Left != 400 {
		t.Errorf("canvas %d×%d, %d to the left", p.Width, p.Height, p.Left)
	}
}

func TestPlaceholderOnPage(t *testing.T) {
	b := houseBackend()
	b.ideas[0].Inputs = append(b.ideas[0].Inputs, store.Input{ID: "in9", Text: "Compare roofs", Time: time.Now()})
	id := b.ideas[0].ID
	b.layouts[id][store.PlaceholderID("in9")] = store.Frame{X: 800}
	page := get(t, Handler(b), "/ideas/"+id).Body.String()
	for _, want := range []string{`id="new-in9" data-new-memo`, "Compare roofs", "New memo"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
}

// While an agent is at work on a memo, it says "working", with a dot, in place of
// its status. The unread mark has no dot.
func TestWorkingPill(t *testing.T) {
	b := houseBackend() // an agent is at work on m2
	b.unread = store.Unread{"m2": {Version: 1}}
	h := Handler(b)
	head := func() string {
		page := get(t, h, "/ideas/i1").Body.String()
		_, s, _ := strings.Cut(page, `<header id="head-m2"`)
		s, _, _ = strings.Cut(s, "</header>")
		return s
	}
	s := head()
	if !strings.Contains(s, `title="An agent is working on this memo. Its status before: waiting for you."`) || strings.Count(s, "data-working-dot") != 1 || strings.Contains(s, ">waiting for you<") {
		t.Errorf("not \"working\" in place of the status:\n%s", s)
	}
	if !strings.Contains(s, "data-unread-mark") || strings.Contains(s, "bg-violet-500") {
		t.Errorf("the unread mark is missing or has a dot:\n%s", s)
	}
	for i := range b.memos["i1"] {
		b.memos["i1"][i].Status = ""
	}
	if s := head(); !strings.Contains(s, `title="An agent is working on this memo."`) || strings.Count(s, "data-working-dot") != 1 {
		t.Errorf("no pill without a status:\n%s", s)
	}
	for i := range b.agents["i1"] {
		b.agents["i1"][i].Status = store.StatusIdle
	}
	b.memos["i1"][1].Status = store.MemoBuilt
	if s := head(); strings.Contains(s, "data-working-dot") || !strings.Contains(s, `title="Status: built"`) {
		t.Errorf("a dot without an agent at work:\n%s", s)
	}
}

// Inputs that will share a memo share a placeholder, and the memo that a result
// goes into shows that an agent is at work.
func TestResultInOnPage(t *testing.T) {
	now := time.Now()
	idea := store.Idea{ID: "i1", Inputs: []store.Input{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}, {ID: "e"}}}
	memos := []store.Memo{{ID: "m1"}, {ID: "m2"}, {ID: "m3"}}
	var progress []store.InputProgress
	for _, in := range idea.Inputs {
		progress = append(progress, store.InputProgress{InputID: in.ID, Kind: store.InputSent})
	}
	acts := []store.Activity{{MemoID: "m2", Kind: store.ActivityCreated, Inputs: []string{"d"}}}
	agents := []store.AgentRecord{{ID: "s", Role: store.RoleSubagent, Status: store.StatusRunning, MemoID: "m3",
		Current: &store.Message{Inputs: []string{"a"}},
		Read:    []store.Message{{Inputs: []string{"b"}, ResultOf: "a"}, {Inputs: []string{"c"}, ResultMemo: "m1"}},
		Queue:   []store.Message{{Inputs: []string{"e"}, ResultOf: "d"}}, // whose memo was created meanwhile
	}}
	r := newReplies(acts, progress, memos, agents, runners.Default(), nil, nil, now)
	p := ideaPage{Memos: []memoView{{ID: "m1"}, {ID: "m2"}, {ID: "m3"}}}
	p.setPlaceholders(idea, store.Layout{store.PlaceholderID("a"): {}}, r)
	p.setWorking(r)
	if len(p.Placeholders) != 1 || len(p.Placeholders[0].Inputs) != 2 || p.Placeholders[0].Inputs[1].ID != "b" {
		t.Errorf("placeholders: %+v", p.Placeholders)
	}
	if !p.Memos[0].Working || !p.Memos[1].Working || p.Memos[2].Working {
		t.Errorf("working: %v %v %v", p.Memos[0].Working, p.Memos[1].Working, p.Memos[2].Working)
	}
}
