package app

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/store"
)

func docs(desc, schema string) func(string) []store.ToolDoc {
	return func(string) []store.ToolDoc {
		return []store.ToolDoc{{Name: "create_memo", Description: desc, Input: json.RawMessage(schema)}, {Name: "same", Description: "same"}}
	}
}

const (
	oldSchema = `{"properties":{"title":{"type":"string"},"prompt":{"type":"string"}},"required":["title"]}`
	newSchema = `{"properties":{"title":{"type":"string"},"input_ids":{"type":"array"}},"required":["input_ids","title"]}`
)

// updated finishes w's first turns, and returns an app on the same ideas after
// an update that changed the tools (or not).
func (w work) updated(t *testing.T, change bool) (*App, *fakeStarter) {
	t.Helper()
	w.ctl.answer("ok")
	w.job.answer("doors listed")
	waitStatus(t, w.a, w.idea, w.sub, store.StatusFinished)
	drain(t, w.a, w.f)
	w.a.Close()
	a, f := reopen(t, w.dir, Options{})
	if change {
		a.SetToolDocs(docs("New.", newSchema))
	}
	return a, f
}

func TestControlHandsOverAfterUpdate(t *testing.T) {
	w := startWork(t, Options{})
	a, f := w.updated(t, true)
	if err := a.Input(w.idea, "", "", "and windows", nil); err != nil {
		t.Fatal(err)
	}
	ho := f.next(t)
	if ho.isNew || ho.caller(t, a).AgentID != w.control {
		t.Errorf("the old control agent did not get the handover: %+v", ho)
	}
	wantContains(t, "handover", ho.prompt, "[hand over]", updateReason, "> and windows")
	ho.answer("state of things")
	next := f.next(t)
	if !next.isNew || next.caller(t, a).AgentID == w.control {
		t.Error("no new control agent")
	}
	wantContains(t, "first prompt", next.prompt, "state of things", "and windows")
	if strings.Contains(next.prompt, "[hand over]") {
		t.Error("the new control agent is asked to hand over")
	}
	next.answer("ok")
	waitStatus(t, a, w.idea, next.caller(t, a).AgentID, store.StatusIdle)

	// Only once.
	if err := a.Input(w.idea, "", "", "and roofs", nil); err != nil {
		t.Fatal(err)
	}
	again := f.next(t)
	if again.isNew || strings.Contains(again.prompt, "[hand over]") {
		t.Errorf("second turn = %+v", again)
	}
	again.answer("ok")
}

func TestNoHandoverWithoutUpdate(t *testing.T) {
	w := startWork(t, Options{})
	a, f := w.updated(t, false)
	if err := a.Input(w.idea, "", "", "and windows", nil); err != nil {
		t.Fatal(err)
	}
	tr := f.next(t)
	if tr.isNew || strings.Contains(tr.prompt, "[hand over]") {
		t.Errorf("turn = %+v", tr)
	}
	c := tr.caller(t, a)
	if err := a.SendToAgent(c, w.sub, nil, "Go on.", false); err != nil {
		t.Fatal(err)
	}
	sub := f.next(t)
	if sub.prompt != "Go on." {
		t.Errorf("subagent's prompt = %q", sub.prompt)
	}
	sub.answer("ok")
	tr.answer("ok")
}

// A control agent that was cut off finishes that message first.
func TestCutOffControlFinishesFirst(t *testing.T) {
	w := startWork(t, Options{})
	w.ctl.cfg.OnEvent(agents.Event{Kind: agents.EventSession, Session: "session-1"})
	a, f := reopen(t, w.crash(t), Options{})
	a.SetToolDocs(docs("New.", newSchema))
	if err := a.Input(w.idea, "", "", "and windows", nil); err != nil {
		t.Fatal(err)
	}
	first := f.next(t)
	wantContains(t, "first turn", first.prompt, "[continue after a restart of the app]")
	first.answer("ok")
	ho := f.next(t)
	wantContains(t, "second turn", ho.prompt, "[hand over]", updateReason)
	ho.answer("state")
	next := f.next(t)
	wantContains(t, "third turn", next.prompt, "and windows")
	next.answer("ok")
}

func TestSubagentIsToldOfUpdate(t *testing.T) {
	w := startWork(t, Options{})
	a, f := w.updated(t, true)
	// What it knows: the old tools and another rule.
	old := store.Instructions{Prompt: strings.Replace(SubagentSystemPrompt, "- Do the task", "- An old rule.\n- Do the task", 1) + "\n" + helperPrompt + "\n" + skillPrompt, Tools: docs("Old.", oldSchema)("")}
	id, err := a.st.SaveInstructions(w.idea, old)
	if err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	ag, err := a.lookupLocked(w.idea, w.sub)
	if err == nil {
		ag.rec.Instructions = id
	}
	a.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	c := Caller{IdeaID: w.idea, AgentID: w.control, Role: store.RoleControl}
	send := func(text string) turn {
		t.Helper()
		if err := a.SendToAgent(c, w.sub, nil, text, false); err != nil {
			t.Fatal(err)
		}
		return f.next(t)
	}
	tr := send("Now the windows.")
	if tr.isNew {
		t.Error("the subagent lost its session")
	}
	wantContains(t, "note", tr.prompt, "your instructions have changed", "> - An old rule.", "create_memo",
		"description: New.", `field input_ids, required: {"type":"array"}`, "field prompt: removed")
	for _, s := range []string{"new or changed, in full", "field title", "- same", "Do the task with"} {
		if strings.Contains(tr.prompt, s) {
			t.Errorf("the note repeats what has not changed (%q):\n%s", s, tr.prompt)
		}
	}
	if !strings.HasSuffix(tr.prompt, "\n\nNow the windows.") {
		t.Errorf("the message does not end the prompt:\n%s", tr.prompt)
	}
	// A turn that failed may not have given it the note.
	tr.reply <- reply{err: errClosed}
	waitStatus(t, a, w.idea, w.sub, store.StatusFailed)
	drain(t, a, f)
	tr = send("Again.")
	wantContains(t, "note after a failure", tr.prompt, "your instructions have changed")
	tr.answer("ok")
	waitStatus(t, a, w.idea, w.sub, store.StatusFinished)
	drain(t, a, f)
	if tr = send("More."); tr.prompt != "More." {
		t.Errorf("told twice: %q", tr.prompt)
	}
	tr.answer("ok")
}

// An agent from before instructions were recorded gets all of them.
func TestUpdateNoteWithoutRecord(t *testing.T) {
	n := updateNote(nil, store.Instructions{Prompt: "- one\n- two", Tools: docs("New.", newSchema)("")})
	wantContains(t, "note", n, "here is everything", "- one\n- two", "- create_memo", "field title, required", "- same")
	if strings.Contains(n, "no longer count") {
		t.Errorf("note = %s", n)
	}
}

func TestDoing(t *testing.T) {
	w := startWork(t, Options{})
	c := w.ctl.caller(t, w.a)
	emit := w.job.cfg.OnEvent
	emit(agents.Event{Kind: agents.EventToolUse, Tool: "Bash", ToolID: "1", Input: json.RawMessage(`{"command":"go test ./..."}`)})
	emit(agents.Event{Kind: agents.EventToolUse, Tool: "Read", ToolID: "2", Input: json.RawMessage(`{"file_path":"/x"}`)})
	emit(agents.Event{Kind: agents.EventToolResult, ToolID: "2"})
	start := time.Now().Add(-time.Hour)
	changed, cancel := w.a.SubscribeTranscript(w.idea, w.sub)
	defer cancel()
	emit(agents.Event{Kind: agents.EventTasks, Tasks: []agents.Task{{Description: "Build it", Start: start}}})
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Error("no change published for a command in the background")
	}
	d := w.a.Doing(c)[w.sub]
	if d.TurnStarted.IsZero() || d.LastActivity.Before(d.TurnStarted) {
		t.Errorf("times = %+v", d)
	}
	if len(d.Running) != 2 || !d.Running[0].Background || d.Running[0].Action != "Build it" || !d.Running[0].Since.Equal(start) ||
		d.Running[1].Tool != "Bash" || d.Running[1].Action != "go test ./..." {
		t.Errorf("running = %+v", d.Running)
	}
	commands := func() []agents.Task {
		t.Helper()
		ts, err := w.a.BackgroundCommands(w.idea, w.sub)
		if err != nil {
			t.Fatal(err)
		}
		return ts
	}
	emit(agents.Event{Kind: agents.EventTasks, Tasks: []agents.Task{{Description: "Look", Helper: true}, {Description: "Build it", Start: start}}})
	if ts := commands(); len(ts) != 1 || ts[0].Description != "Build it" || !ts[0].Start.Equal(start) {
		t.Errorf("commands in the background = %+v", ts)
	}
	emit(agents.Event{Kind: agents.EventTasks})
	if ts := commands(); len(ts) != 0 {
		t.Errorf("commands in the background = %+v, want none", ts)
	}
	emit(agents.Event{Kind: agents.EventTasks, Tasks: []agents.Task{{Description: "Left over", Start: start}}})
	waits := func() bool {
		t.Helper()
		recs, err := w.a.Agents(w.idea)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(recs, func(r store.AgentRecord) bool { return r.ID == w.sub && r.WaitsForBackground })
	}
	if waits() {
		t.Error("a working agent waits for the background")
	}
	ideaChanged, cancelIdea := w.a.Subscribe(w.idea)
	defer cancelIdea()
	emit(agents.Event{Kind: agents.EventWaiting, Waiting: true})
	select {
	case <-ideaChanged:
	case <-time.After(5 * time.Second):
		t.Error("no change published for an agent that waits for the background")
	}
	if !waits() {
		t.Error("the agent does not wait for the background")
	}
	if d := w.a.Doing(c)[w.sub]; len(d.Running) != 2 {
		t.Errorf("running = %+v", d.Running)
	}
	w.job.answer("ok")
	waitStatus(t, w.a, w.idea, w.sub, store.StatusFinished)
	if _, ok := w.a.Doing(c)[w.sub]; ok {
		t.Error("a finished agent is doing something")
	}
	if waits() {
		t.Error("a finished agent waits for the background")
	}
	if ts := commands(); len(ts) != 0 {
		t.Errorf("commands of a finished agent = %+v, want none", ts)
	}
	if _, err := w.a.BackgroundCommands(w.idea, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("commands of an unknown agent: %v", err)
	}
	w.ctl.answer("ok")
	drain(t, w.a, w.f)
}
