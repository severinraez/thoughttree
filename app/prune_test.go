package app

import (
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

	if n := a.Prunable(idea.ID); n != 1 {
		t.Errorf("Prunable = %d, want 1", n)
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
	if n := a.Prunable(idea.ID); n != 0 {
		t.Errorf("Prunable after pruning = %d", n)
	}
	if err := a.SendToAgent(c, done, nil, "more"); err == nil || !strings.Contains(err.Error(), "pruned") {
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
	if n := a.Prunable(idea.ID); n != 0 {
		t.Errorf("Prunable with only a retired control agent = %d", n)
	}

	if err := a.Input(idea.ID, "", "", "more", nil); err != nil {
		t.Fatal(err)
	}
	next := f.next(t)
	next.answer("ok")
	nc := next.caller(t, a)
	waitStatus(t, a, idea.ID, nc.AgentID, store.StatusIdle)
	if n := a.Prunable(idea.ID); n != 1 {
		t.Errorf("Prunable with a successor = %d, want 1", n)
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
	if n := a.Prunable(idea.ID); n != 0 {
		t.Errorf("Prunable during a reset = %d", n)
	}
	ctl.answer("ok")
	waitResetDone(t, a, idea.ID)
}
