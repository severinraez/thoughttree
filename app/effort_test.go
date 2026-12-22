package app

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// An agent runs at the level chosen for it, else at the idea's for its role,
// else at the app's. A change applies from its next turn, in the same session.
func TestEffort(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, f := newApp(t, Options{Store: st})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	level := func(tr turn, want, when string) {
		t.Helper()
		if tr.cfg.Effort != want {
			t.Errorf("effort %s = %q, want %q", when, tr.cfg.Effort, want)
		}
	}
	ctl := f.next(t)
	level(ctl, "medium", "of the control agent by default")
	c := ctl.caller(t, a)

	if _, err := a.SpawnAgent(c, Spawn{Task: "t", Note: "p", Effort: "huge"}); err == nil || !strings.Contains(err.Error(), "low, medium, high, xhigh, max") {
		t.Errorf("SpawnAgent with an unknown effort = %v; want an error that lists the levels", err)
	}
	id, err := a.SpawnAgent(c, Spawn{Task: "t", Note: "p", Tools: []string{"Read"}})
	if err != nil {
		t.Fatal(err)
	}
	sub := f.next(t)
	level(sub, "medium", "of a subagent by default")

	// The idea's level, for each role on its own.
	if err := a.SetIdeaEffort(idea.ID, store.RoleSubagent, "high"); err != nil {
		t.Fatal(err)
	}
	if e, _ := a.IdeaEffort(idea.ID); e != (store.IdeaEffort{Control: "medium", Subagent: "high"}) {
		t.Errorf("idea's effort = %+v", e)
	}
	// again gives the subagent another message and returns the turn it gets.
	again := func(prev turn, s Send) turn {
		t.Helper()
		prev.answer("done")
		s.Note = "more"
		if _, err := a.Send(c, id, s); err != nil {
			t.Fatal(err)
		}
		tr := f.next(t)
		if tr.isNew || tr.session != sub.session {
			t.Errorf("the turn is in session %s (new: %v), want %s", tr.session, tr.isNew, sub.session)
		}
		return tr
	}
	tr := again(sub, Send{})
	level(tr, "high", "after the idea's changed")
	if _, err := a.Send(c, id, Send{Note: "x", Effort: "nope"}); err == nil {
		t.Error("Send with an unknown effort succeeded")
	}
	tr = again(tr, Send{Effort: "xhigh"})
	level(tr, "xhigh", "chosen with a message")
	if err := a.SetAgentEffort(idea.ID, id, "low"); err != nil {
		t.Fatal(err)
	}
	tr = again(tr, Send{})
	level(tr, "low", "chosen by the user")
	if rec := listed(t, a, idea.ID, id); rec.Effort != "low" || rec.DefaultEffort != "high" || rec.EffortLevel() != "low" {
		t.Errorf("record: effort %q, default %q", rec.Effort, rec.DefaultEffort)
	}
	if err := a.SetAgentEffort(idea.ID, id, "nope"); err == nil {
		t.Error("SetAgentEffort with an unknown level succeeded")
	}
	if err := a.SetAgentEffort(idea.ID, "00000000", "low"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("SetAgentEffort of an unknown agent = %v", err)
	}
	// A control agent has the idea's level.
	if err := a.SetAgentEffort(idea.ID, c.AgentID, "max"); err != nil {
		t.Fatal(err)
	}
	if e, _ := a.IdeaEffort(idea.ID); e.Control != "max" || e.Subagent != "high" {
		t.Errorf("idea's effort = %+v", e)
	}
	a.Close()

	// The levels outlive the app, and "" goes back to the idea's.
	a2, f2 := newApp(t, Options{Store: st, Effort: "low"})
	if err := a2.ResumeAgents(idea.ID, id); err != nil {
		t.Fatal(err)
	}
	level(f2.next(t), "low", "after a restart")
	if err := a2.SetAgentEffort(idea.ID, id, ""); err != nil {
		t.Fatal(err)
	}
	if rec := listed(t, a2, idea.ID, id); rec.EffortLevel() != "high" {
		t.Errorf("effort without an own one = %q, want the idea's", rec.EffortLevel())
	}
	if _, err := New(Options{Store: st, Effort: "nope"}); err == nil {
		t.Error("New with an unknown effort succeeded")
	}
}

// listed returns the agent's record as App.Agents gives it.
func listed(t *testing.T, a *App, ideaID, id string) store.AgentRecord {
	t.Helper()
	recs, err := a.Agents(ideaID)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(recs, func(r store.AgentRecord) bool { return r.ID == id })
	if i < 0 {
		t.Fatalf("no agent %s", id)
	}
	return recs[i]
}
