package app

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

// handoverMemoOf returns the agent's handover memo, the first of its agent
// memos.
func handoverMemoOf(t *testing.T, a *App, ideaID, agentID string) store.Memo {
	t.Helper()
	rec := agentStatus(t, a, ideaID, agentID)
	if len(rec.AgentMemos) == 0 {
		t.Fatalf("agent %s has no agent memos", agentID)
	}
	m, err := a.st.Memo(ideaID, rec.AgentMemos[0])
	if err != nil {
		t.Fatal(err)
	}
	if m.Kind != store.KindHandover {
		t.Fatalf("first agent memo of %s is a %q memo", agentID, m.Kind)
	}
	return m
}

func TestSubagentHandoverOnRequest(t *testing.T) {
	w := startWork(t, Options{})
	c := w.ctl.caller(t, w.a)
	task, err := w.a.CreateMemo(c, "Doors", "", nil, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	// A second agent, on the memo.
	sub2, err := w.a.SpawnAgent(c, Spawn{Task: "windows", Note: "List windows.", Tools: []string{"Read"}, MemoID: task.ID})
	if err != nil {
		t.Fatal(err)
	}
	w.ctl.answer("ok")
	w.job.answer("doors listed")
	f := w.f
	job := nextOf(t, w.a, f, sub2)
	sc := job.caller(t, w.a)
	job.answer("windows listed")
	waitStatus(t, w.a, w.idea, sub2, store.StatusFinished)
	drain(t, w.a, f)

	if err := w.a.HandOver(w.idea, sub2); err != nil {
		t.Fatal(err)
	}
	ho := f.next(t)
	if ho.isNew || !strings.HasPrefix(ho.prompt, "[handover]") {
		t.Fatalf("handover turn = %+v", ho)
	}
	m := handoverMemoOf(t, w.a, w.idea, sub2)
	wantContains(t, "handover prompt", ho.prompt, m.ID, "edit_memo", "## State: "+sub2)
	if m.Title != "Doors" || m.DisplayTitle() != "Handover: Doors" || len(m.LinkIDs(false)) != 1 || m.LinkIDs(false)[0] != task.ID {
		t.Errorf("handover memo = %+v", m)
	}
	if _, err := w.a.EditMemo(sc, m.ID, nil, []Replacement{{Old: "## Goal\n", New: "## Goal\n\nList the windows.\n"}}, MemoReport{Minor: true}); err != nil {
		t.Fatal(err)
	}
	ho.answer("handed over")
	rec := waitStatus(t, w.a, w.idea, sub2, store.StatusFinished)
	if rec.SessionID != "" || rec.Handovers != 1 || rec.Result != "windows listed" {
		t.Errorf("record after the handover = %+v", rec)
	}
	noTurn(t, w.a, f) // the new session waits for the next message, and the control agent is not told

	if err := w.a.SendToAgent(c, sub2, nil, "Add the doors too.", false); err != nil {
		t.Fatal(err)
	}
	next := f.next(t)
	if !next.isNew || next.caller(t, w.a).AgentID != sub2 {
		t.Errorf("not a new session of %s: %+v", sub2, next)
	}
	wantContains(t, "first prompt of the new session", next.prompt,
		"[new session after a handover]", "List windows.", "List the windows.", "## State: "+sub2, "Add the doors too.")
	if u, _ := w.a.st.Unread(w.idea); u[m.ID].Version != 0 {
		t.Errorf("handover memo is unread: %+v", u[m.ID])
	}
	next.answer("done")
}

func TestHandoverFallbackWritesAnswer(t *testing.T) {
	w := startWork(t, Options{})
	w.job.answer("doors listed")
	waitStatus(t, w.a, w.idea, w.sub, store.StatusFinished)
	w.ctl.answer("ok")
	w.f.next(t).answer("ok") // the control agent gets the result

	if err := w.a.HandOver(w.idea, w.sub); err != nil {
		t.Fatal(err)
	}
	w.f.next(t).answer("Doors: front and back are done.")
	waitFor(t, "the handover", func() bool { return agentStatus(t, w.a, w.idea, w.sub).Handovers == 1 })
	m := handoverMemoOf(t, w.a, w.idea, w.sub)
	wantContains(t, "handover memo", m.Content, "## State: "+w.sub+"\n\nDoors: front and back are done.")
	if !strings.HasPrefix(m.Content, "## Goal") {
		t.Errorf("template is gone:\n%s", m.Content)
	}
}

func TestSendWithHandover(t *testing.T) {
	w := startWork(t, Options{})
	c := w.ctl.caller(t, w.a)
	w.job.answer("doors listed")
	waitStatus(t, w.a, w.idea, w.sub, store.StatusFinished)
	w.ctl.answer("ok")
	w.f.next(t).answer("ok")

	if err := w.a.SendToAgent(c, w.sub, nil, "Now the windows.", true); err != nil {
		t.Fatal(err)
	}
	ho := w.f.next(t)
	wantContains(t, "handover prompt", ho.prompt, "[handover]", "> Now the windows.")
	ho.answer("state")
	next := w.f.next(t)
	if !next.isNew {
		t.Error("the request did not start a new session")
	}
	wantContains(t, "new session", next.prompt, "List doors.", "state", "Now the windows.")
	next.answer("windows")
	waitStatus(t, w.a, w.idea, w.sub, store.StatusFinished)
	ctl := w.f.next(t)
	wantContains(t, "result", ctl.prompt, "windows")
	if strings.Contains(ctl.prompt, "state") {
		t.Errorf("the control agent was told about the handover: %q", ctl.prompt)
	}
	ctl.answer("ok")
}

func TestSpawnFromHandover(t *testing.T) {
	w := startWork(t, Options{})
	c := w.ctl.caller(t, w.a)
	w.job.answer("doors listed")
	waitStatus(t, w.a, w.idea, w.sub, store.StatusFinished)
	w.ctl.answer("ok")
	w.f.next(t).answer("ok")
	if err := w.a.HandOver(w.idea, w.sub); err != nil {
		t.Fatal(err)
	}
	w.f.next(t).answer("Doors are done.")
	waitFor(t, "the handover", func() bool { return agentStatus(t, w.a, w.idea, w.sub).Handovers == 1 })
	m := handoverMemoOf(t, w.a, w.idea, w.sub)

	notes, err := w.a.st.CreateMemo(w.idea, store.Memo{Title: "Measurements", Kind: store.KindNotes})
	if err != nil {
		t.Fatal(err)
	}
	id, err := w.a.SpawnAgent(c, Spawn{Task: "windows", Note: "Do the windows.", Tools: []string{}, FromHandover: m.ID, AgentMemos: []string{notes.ID}})
	if err != nil {
		t.Fatal(err)
	}
	job := w.f.next(t)
	wantContains(t, "first prompt", job.prompt, "You are agent "+id, m.ID, "Doors are done.", "## State: "+id, notes.ID+` "Measurements"`, "Do the windows.")
	m, _ = w.a.st.Memo(w.idea, m.ID)
	wantContains(t, "shared handover memo", m.Content, "## State: "+w.sub, "## State: "+id)
	users, err := w.a.AgentMemoUsers(w.idea)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(users[m.ID], ","); got != w.sub+","+id {
		t.Errorf("users of the handover memo = %s", got)
	}
	job.answer("ok")

	if _, err := w.a.SpawnAgent(c, Spawn{Task: "x", Note: "x", FromHandover: notes.ID}); err == nil {
		t.Error("branched off a notes memo")
	}
}

func TestNotesMemo(t *testing.T) {
	w := startWork(t, Options{})
	sc := w.job.caller(t, w.a)
	task, err := w.a.CreateMemo(w.ctl.caller(t, w.a), "Doors", "", nil, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.a.CreateMemoOfKind(sc, "Raw", "x", store.KindNotes, nil, MemoReport{Minor: true, Status: store.MemoAnswer}); err == nil {
		t.Error("a notes memo took a status")
	}
	if _, err := w.a.CreateMemoOfKind(sc, "Raw", "x", store.KindHandover, nil, MemoReport{Minor: true}); err == nil {
		t.Error("a subagent created a handover memo")
	}
	n, err := w.a.CreateMemoOfKind(sc, "Raw", "x", store.KindNotes, []string{task.ID}, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.a.EditMemo(sc, n.ID, nil, []Replacement{{New: "y"}}, MemoReport{Minor: true}); err != nil {
		t.Errorf("edit notes memo without a report: %v", err)
	}
	other, _ := w.a.CreateMemo(w.ctl.caller(t, w.a), "Windows", "", nil, MemoReport{Minor: true})
	if err := w.a.LinkMemos(sc, n.ID, other.ID); err != nil {
		t.Errorf("link own notes memo: %v", err)
	}
	if err := w.a.LinkMemos(sc, task.ID, other.ID); err == nil {
		t.Error("a subagent linked two normal memos")
	}
	if rec := agentStatus(t, w.a, w.idea, w.sub); len(rec.AgentMemos) != 1 || rec.AgentMemos[0] != n.ID || len(rec.Changes) != 0 {
		t.Errorf("record = %+v", rec)
	}
	if u, _ := w.a.st.Unread(w.idea); u[n.ID].Version != 0 {
		t.Error("notes memo is unread")
	}
	l, _ := w.a.st.Layout(w.idea)
	if f := l[n.ID]; f.H == 0 || f.Y <= l[task.ID].Y {
		t.Errorf("notes memo frame = %+v, task memo %+v", f, l[task.ID])
	}
	if err := w.a.Input(w.idea, n.ID, "", "hi", nil); err == nil {
		t.Error("input on an agent memo")
	}
	w.job.answer("ok")
	w.ctl.answer("ok")
}

func TestControlHandoverMemo(t *testing.T) {
	a, f := newApp(t, Options{RotateAt: 100})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	old := ctl.caller(t, a)
	ctl.reply <- reply{answer: "ok", usage: usage(150)}
	ctl = f.next(t)
	got, _ := a.st.Idea(idea.ID)
	if got.ControlHandover == "" {
		t.Fatal("no control handover memo")
	}
	wantContains(t, "handover prompt", ctl.prompt, "[hand over]", got.ControlHandover, "finish_work", "too large")
	if _, err := a.EditMemo(old, got.ControlHandover, nil, []Replacement{{Old: "## Goal\n", New: "## Goal\n\nBuild a house.\n"}}, MemoReport{Minor: true}); err != nil {
		t.Fatal(err)
	}
	if err := a.FinishWork(old, "SUMMARY-LINE"); err != nil {
		t.Fatal(err)
	}
	ctl.answer("Done.")
	if err := a.Input(idea.ID, "", "", "go on", nil); err != nil {
		t.Fatal(err)
	}
	next := f.next(t)
	wantContains(t, "successor's prompt", next.prompt, got.ControlHandover, "Build a house.", "go on")
	if strings.Contains(next.prompt, "SUMMARY-LINE") {
		t.Errorf("the summary went into the memo although it was edited: %q", next.prompt)
	}
	next.answer("ok")
}

func TestInputAfterHandover(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	old := ctl.caller(t, a)
	ctl.answer("ok")
	waitStatus(t, a, idea.ID, old.AgentID, store.StatusIdle)
	if err := a.InputAfterHandover(idea.ID, "", "", "Now the roof.", nil); err != nil {
		t.Fatal(err)
	}
	ho := f.next(t)
	wantContains(t, "handover prompt", ho.prompt, "[hand over]", "> ", "Now the roof.")
	ho.answer("Roof is next.") // no finish_work: the answer is the summary
	next := f.next(t)
	if next.caller(t, a).AgentID == old.AgentID || !next.isNew {
		t.Errorf("no successor: %+v", next)
	}
	wantContains(t, "successor's prompt", next.prompt, "Roof is next.", "Now the roof.")
	next.answer("ok")
}

// On a memo, "Hand over first" doesn't rotate the control agent: it asks it
// to pass the input on with handover: true.
func TestInputAfterHandoverOnMemo(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	old := ctl.caller(t, a)
	ctl.answer("ok")
	waitStatus(t, a, idea.ID, old.AgentID, store.StatusIdle)
	m, err := a.st.CreateMemo(idea.ID, store.Memo{Title: "Doors"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.InputAfterHandover(idea.ID, m.ID, "", "Steel instead.", nil); err != nil {
		t.Fatal(err)
	}
	next := f.next(t)
	if next.caller(t, a).AgentID != old.AgentID || next.isNew {
		t.Errorf("the control agent rotated: %+v", next)
	}
	wantContains(t, "control agent's message", next.prompt, m.ID, "Hand over first", "handover: true", "Steel instead.")
	next.answer("ok")
}

// fakeClock collects the functions passed to AfterFunc, to run them when
// the test says.
type fakeClock struct {
	mu     sync.Mutex
	timers []*fakeTimer
}

type fakeTimer struct {
	d       time.Duration
	f       func()
	stopped bool
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) func() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{d: d, f: f}
	c.timers = append(c.timers, t)
	return func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		was := !t.stopped
		t.stopped = true
		return was
	}
}

// fire runs the latest timer that is not stopped, as if its time had come,
// and reports whether there was one.
func (c *fakeClock) fire() bool {
	c.mu.Lock()
	var t *fakeTimer
	for i := len(c.timers) - 1; i >= 0; i-- {
		if !c.timers[i].stopped {
			t = c.timers[i]
			break
		}
	}
	if t != nil {
		t.stopped = true
	}
	c.mu.Unlock()
	if t == nil {
		return false
	}
	t.f()
	return true
}

func TestWarmHandover(t *testing.T) {
	clock := &fakeClock{}
	a, f := newApp(t, Options{WarmHandoverAfter: time.Hour, WarmHandoverMin: 100, AfterFunc: clock.AfterFunc})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	old := ctl.caller(t, a)
	ctl.reply <- reply{answer: "ok", usage: usage(50)} // too small to be worth it
	waitStatus(t, a, idea.ID, old.AgentID, store.StatusIdle)
	waitFor(t, "the timer", func() bool { clock.mu.Lock(); defer clock.mu.Unlock(); return len(clock.timers) == 1 })
	if clock.timers[0].d != time.Hour {
		t.Errorf("timer = %v", clock.timers[0].d)
	}
	clock.fire()
	noTurn(t, a, f)

	if err := a.Input(idea.ID, "", "", "more", nil); err != nil {
		t.Fatal(err)
	}
	ctl = f.next(t)
	ctl.reply <- reply{answer: "ok", usage: usage(200)}
	waitStatus(t, a, idea.ID, old.AgentID, store.StatusIdle)
	waitFor(t, "the timer", func() bool { clock.mu.Lock(); defer clock.mu.Unlock(); return len(clock.timers) == 2 })
	clock.fire()
	ho := f.next(t)
	wantContains(t, "warm handover prompt", ho.prompt, "[hand over]", "cache")
	ho.answer("all quiet")
	waitStatus(t, a, idea.ID, old.AgentID, store.StatusFinished)
	if err := a.Input(idea.ID, "", "", "hello", nil); err != nil {
		t.Fatal(err)
	}
	next := f.next(t)
	wantContains(t, "successor's prompt", next.prompt, "all quiet", "hello")
	next.answer("ok")
}

func TestWarmHandoverOff(t *testing.T) {
	clock := &fakeClock{}
	a, f := newApp(t, Options{WarmHandoverAfter: -1, AfterFunc: clock.AfterFunc})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	old := ctl.caller(t, a)
	ctl.answer("ok")
	waitStatus(t, a, idea.ID, old.AgentID, store.StatusIdle)
	if clock.fire() {
		t.Error("a timer was set")
	}
}

func TestSetSection(t *testing.T) {
	content := "## Goal\n\nx\n\n## State: a1\n\nold\nlines\n\n## State: a2\n\nkeep\n"
	got := setSection(content, "## State: a1", "new")
	want := "## Goal\n\nx\n\n## State: a1\n\nnew\n\n## State: a2\n\nkeep\n"
	if got != want {
		t.Errorf("setSection =\n%q\nwant\n%q", got, want)
	}
	if got := setSection("## Goal\n", "## State: a3", "s"); got != "## Goal\n\n## State: a3\n\ns\n" {
		t.Errorf("append = %q", got)
	}
	if got := addSection(content, "## State: a2"); got != content {
		t.Errorf("addSection added a section there is: %q", got)
	}
}

// nextOf answers the turns of other agents with "ok" until one of agentID
// comes, and returns that one.
func nextOf(t *testing.T, a *App, f *fakeStarter, agentID string) turn {
	t.Helper()
	for {
		tr := f.next(t)
		if tr.caller(t, a).AgentID == agentID {
			return tr
		}
		tr.answer("ok")
	}
}

// drain answers turns with "ok" until no agent of the app works any more.
func drain(t *testing.T, a *App, f *fakeStarter) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case tr := <-f.turns:
			tr.answer("ok")
			continue
		case <-time.After(20 * time.Millisecond):
		}
		a.mu.Lock()
		busy := false
		for _, ag := range a.agents {
			busy = busy || ag.active
		}
		a.mu.Unlock()
		if !busy {
			return
		}
	}
	t.Fatal("agents kept working")
}
