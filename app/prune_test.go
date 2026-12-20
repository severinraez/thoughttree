package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

func TestPruneAgents(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a, f := newApp(t, Options{Store: st})
	idea, err := a.StartIdea("What does a house need?", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	done, err := a.SpawnAgent(c, Spawn{Task: "parts", Note: "List the parts.", Tools: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("Spawned.")
	f.next(t).answer("door, window")
	f.next(t).answer("ok") // the result reaches the control agent
	waitStatus(t, a, idea.ID, done, store.StatusFinished)

	if err := a.Input(idea.ID, "", "", "and rooms?", nil); err != nil {
		t.Fatal(err)
	}
	ctl = f.next(t)
	working, err := a.SpawnAgent(c, Spawn{Task: "rooms", Note: "List the rooms.", Tools: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("Spawned.")
	sub := f.next(t) // working stays in its turn

	if ids := a.Prunable(idea.ID); len(ids) != 1 || ids[0] != done {
		t.Errorf("Prunable = %q, want [%s]", ids, done)
	}
	if err := a.PruneAgents(idea.ID); err != nil {
		t.Fatal(err)
	}
	recs, err := a.Agents(idea.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 || recs[0].ID != c.AgentID || recs[1].ID != working {
		t.Errorf("agents after pruning: %+v", recs)
	}
	if files := archived(t, st, dir, idea.ID); len(files) != 2 {
		t.Errorf("dropped files = %q, want the record and the transcript", files)
	}
	if ids := a.Prunable(idea.ID); len(ids) != 0 {
		t.Errorf("Prunable after pruning = %q", ids)
	}
	if err := a.SendToAgent(c, done, nil, "more", false); err == nil || !strings.Contains(err.Error(), "pruned") {
		t.Errorf("send_to_agent to a pruned agent: %v", err)
	}

	// The control agent is told once, with its next message.
	sub.answer("kitchen, bath")
	ctl = f.next(t)
	if !strings.Contains(ctl.prompt, "[note from the app: pruned agents]") || !strings.Contains(ctl.prompt, done+` "parts"`) {
		t.Errorf("prompt after pruning = %q", ctl.prompt)
	}
	ctl.answer("ok")
	if err := a.Input(idea.ID, "", "", "thanks", nil); err != nil {
		t.Fatal(err)
	}
	ctl = f.next(t)
	if strings.Contains(ctl.prompt, "pruned") {
		t.Errorf("told twice: %q", ctl.prompt)
	}
	ctl.answer("ok")
}

func TestPruneKeepsLastControlAgent(t *testing.T) {
	a, f := newApp(t, Options{RotateAt: 100})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	old := ctl.caller(t, a)
	ctl.reply <- reply{answer: "ok", usage: usage(150)}
	ctl = f.next(t) // finish work
	if err := a.FinishWork(old, "summary"); err != nil {
		t.Fatal(err)
	}
	ctl.answer("Done.")
	waitStatus(t, a, idea.ID, old.AgentID, store.StatusFinished)

	// Retired, but its summary is what the next control agent starts with.
	if ids := a.Prunable(idea.ID); len(ids) != 0 {
		t.Errorf("Prunable with only a retired control agent = %q", ids)
	}
	if err := a.PruneAgent(idea.ID, old.AgentID); err == nil {
		t.Error("pruned the last control agent")
	}

	if err := a.Input(idea.ID, "", "", "more", nil); err != nil {
		t.Fatal(err)
	}
	next := f.next(t)
	next.answer("ok")
	nc := next.caller(t, a)
	waitStatus(t, a, idea.ID, nc.AgentID, store.StatusIdle)
	if ids := a.Prunable(idea.ID); len(ids) != 1 || ids[0] != old.AgentID {
		t.Errorf("Prunable with a successor = %q, want [%s]", ids, old.AgentID)
	}
	if err := a.PruneAgents(idea.ID); err != nil {
		t.Fatal(err)
	}
	recs, err := a.Agents(idea.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].ID != nc.AgentID {
		t.Errorf("agents after pruning: %+v", recs)
	}
}

func TestPruneRefusedDuringReset(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	if err := a.ResetAgents(idea.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.PruneAgents(idea.ID); err == nil {
		t.Error("prune during a reset succeeded")
	}
	if ids := a.Prunable(idea.ID); len(ids) != 0 {
		t.Errorf("Prunable during a reset = %q", ids)
	}
	ctl.answer("ok")
	waitResetDone(t, a, idea.ID)
}

func TestPruneOneAgent(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	for _, task := range []string{"one", "two"} {
		if _, err := a.SpawnAgent(c, Spawn{Task: task, Note: task, Tools: []string{}}); err != nil {
			t.Fatal(err)
		}
	}
	ctl.answer("Spawned.")
	first := f.next(t)
	second := f.next(t)
	first.answer("done")
	f.next(t).answer("ok") // its result reaches the control agent
	done := first.caller(t, a).AgentID
	waitStatus(t, a, idea.ID, done, store.StatusFinished)
	running := second.caller(t, a).AgentID

	if err := a.PruneAgent(idea.ID, running); err == nil || !strings.Contains(err.Error(), "not idle") {
		t.Errorf("pruning a running agent: %v", err)
	}
	if err := a.PruneAgent(idea.ID, c.AgentID); err == nil {
		t.Error("pruned the control agent")
	}
	if err := a.PruneAgent(idea.ID, done); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.Agent(idea.ID, done); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("pruned agent's record: %v", err)
	}
	if _, err := a.st.Agent(idea.ID, running); err != nil {
		t.Errorf("the running agent is gone: %v", err)
	}
	second.answer("done too")
	ctl = f.next(t)
	if !strings.Contains(ctl.prompt, done) || strings.Contains(ctl.prompt, "[note from the app: pruned agents]\nThe user removed these idle subagents since your last message: "+running) {
		t.Errorf("prompt after pruning one = %q", ctl.prompt)
	}
	ctl.answer("ok")
}
