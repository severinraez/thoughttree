package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// A placeholder is a memo's card with its inputs, which says whether an agent is
// at work on it.
func TestPlaceholderOnPage(t *testing.T) {
	b := houseBackend()
	id := b.ideas[0].ID
	now := time.Now()
	b.ideas[0].Inputs = append(b.ideas[0].Inputs, store.Input{ID: "in8", Text: "Compare roofs", Time: now})
	b.memos[id] = append(b.memos[id], store.Memo{ID: "m9", Title: "Compare roofs", Placeholder: true, For: []string{"in8"}, Inputs: []store.Input{{ID: "in9", Text: "and weight", Time: now}}})
	b.progress = append(b.progress, store.InputProgress{InputID: "in8", Kind: store.InputSent}, store.InputProgress{InputID: "in9", Kind: store.InputSent})
	h := Handler(b)
	card := func() string {
		page := get(t, h, "/ideas/"+id).Body.String()
		_, s, _ := strings.Cut(page, `<article id="m9" data-memo data-empty-memo `)
		s, _, _ = strings.Cut(s, "</article>")
		return s
	}
	check := func(state string, want, not []string) {
		t.Helper()
		s := card()
		for _, w := range append(want, "border-dashed", "Started by your input", "Compare roofs", "and weight", `name="memo" value="m9"`) {
			if !strings.Contains(s, w) {
				t.Errorf("%s: the card lacks %q:\n%s", state, w, s)
			}
		}
		for _, n := range not {
			if strings.Contains(s, n) {
				t.Errorf("%s: the card has %q", state, n)
			}
		}
	}
	check("idle", []string{">no agent working<"}, []string{"data-working", "not read yet", ">read<"})
	msg := store.Message{Inputs: []string{"in8", "in9"}, ResultMemo: "m9"}
	b.agents[id] = []store.AgentRecord{{ID: "s9", Role: store.RoleSubagent, Task: "roofs", Status: store.StatusRunning, Current: &msg, Inputs: []string{"in8"}}}
	check("working", []string{"data-working", "not read yet", ">read<"}, []string{">no agent working<"})
	b.agents[id][0].Status = store.StatusSuspended
	check("suspended", []string{">paused<"}, []string{"data-working", ">no agent working<"})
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

// The memo that a result goes into shows that an agent is at work.
func TestResultInOnPage(t *testing.T) {
	now := time.Now()
	memos := []store.Memo{{ID: "m1"}, {ID: "m2"}, {ID: "m3"}}
	progress := []store.InputProgress{{InputID: "a", Kind: store.InputSent}, {InputID: "b", Kind: store.InputSent}}
	agents := []store.AgentRecord{{ID: "s", Role: store.RoleSubagent, Status: store.StatusRunning, MemoID: "m3",
		Current: &store.Message{Inputs: []string{"a"}, ResultMemo: "m1"},
		Queue:   []store.Message{{Inputs: []string{"b"}, ResultMemo: "m2"}},
	}}
	r := newReplies(nil, progress, memos, agents, runners.Default(), nil, nil, now)
	p := ideaPage{Memos: []memoView{{ID: "m1"}, {ID: "m2"}, {ID: "m3"}}}
	p.setWorking(r)
	if !p.Memos[0].Working || !p.Memos[1].Working || p.Memos[2].Working {
		t.Errorf("working: %v %v %v", p.Memos[0].Working, p.Memos[1].Working, p.Memos[2].Working)
	}
}

// A memo that was filled in does not say twice that an input on it started it.
func TestNoStarterForOwnInput(t *testing.T) {
	memos := []store.Memo{{ID: "m1", Inputs: []store.Input{{ID: "a"}}}}
	acts := []store.Activity{{MemoID: "m1", Kind: store.ActivityCreated, Inputs: []string{"a"}, Shared: []string{"b"}}}
	idea := store.Idea{ID: "i1", Inputs: []store.Input{{ID: "b"}}}
	p := ideaPage{Memos: []memoView{{ID: "m1"}}}
	p.setStarters(idea, memos, acts, newReplies(acts, nil, memos, nil, runners.Default(), nil, nil, time.Now()))
	if s := p.Memos[0].Starters; len(s) != 1 || s[0].ID != "b" {
		t.Errorf("starters %+v", s)
	}
}

// A new memo's place and what it is linked to get to the app.
func TestInputForPlace(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	send := func(form url.Values) int { return post(t, h, "/ideas/i1/inputs", form).Code }
	if code := send(url.Values{"text": {"x"}, "x": {"140"}, "y": {"-60"}}); code != http.StatusNoContent {
		t.Fatalf("status %d", code)
	}
	if at := b.options.At; at == nil || *at != (store.Position{X: 140 - canvasPaddingLeft, Y: -60 - canvasPadding}) {
		t.Errorf("at %v", at)
	}
	if send(url.Values{"text": {"x"}}); b.options.At != nil {
		t.Errorf("options %+v", b.options)
	}
	if send(url.Values{"text": {"x"}, "x": {"1"}, "y": {"1"}, "link_to": {"m1"}}); b.options.LinkTo != "m1" {
		t.Errorf("options %+v", b.options)
	}
	if code := send(url.Values{"text": {"x"}, "x": {"no"}, "y": {"1"}}); code != http.StatusBadRequest {
		t.Errorf("a bad place: status %d", code)
	}
	if got := get(t, h, "/ideas/i1/free-place?x=50&y=60").Body.String(); got != "{\"X\":50,\"Y\":60}\n" {
		t.Errorf("free place %q", got)
	}
}
