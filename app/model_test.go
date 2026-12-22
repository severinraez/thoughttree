package app

import (
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/store"
)

// The control agent may choose a subagent's model, which the agent keeps for
// follow-ups and across a restart. Without a choice, Options.Model applies.
func TestSpawnModel(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, f := newApp(t, Options{Store: st, Model: "default-model"})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	if ctl.cfg.Model != "default-model" {
		t.Errorf("control agent's model = %q", ctl.cfg.Model)
	}
	c := ctl.caller(t, a)
	for _, m := range []string{"fable", "claude-opus-5-6", "Opus"} {
		if _, err := a.SpawnAgent(c, Spawn{Task: "t", Note: "p", Model: m}); err == nil || !strings.Contains(err.Error(), "opus, sonnet, haiku") {
			t.Errorf("SpawnAgent with model %q = %v; want an error that lists the models", m, err)
		}
	}

	if _, err := a.SpawnAgent(c, Spawn{Task: "t", Note: "p"}); err != nil {
		t.Fatal(err)
	}
	def := f.next(t)
	if def.cfg.Model != "default-model" {
		t.Errorf("model without a choice = %q", def.cfg.Model)
	}
	id, err := a.SpawnAgent(c, Spawn{Task: "t", Note: "p", Tools: []string{"Read"}, Model: "haiku"})
	if err != nil {
		t.Fatal(err)
	}
	sub := f.next(t)
	if sub.cfg.Model != "haiku" {
		t.Errorf("chosen model = %q, want haiku", sub.cfg.Model)
	}
	if rec := agentStatus(t, a, idea.ID, id); rec.UsedModel != "" {
		t.Errorf("used model before an answer = %q", rec.UsedModel)
	}
	sub.cfg.OnEvent(agents.Event{Kind: agents.EventModel, Model: "claude-haiku-5-5"})
	a.Close()

	a2, f2 := newApp(t, Options{Store: st, Model: "default-model"})
	if rec := agentStatus(t, a2, idea.ID, id); rec.Model != "haiku" || rec.UsedModel != "claude-haiku-5-5" {
		t.Errorf("stored model = %q, used %q", rec.Model, rec.UsedModel)
	}
	if err := a2.ResumeAgents(idea.ID, id); err != nil {
		t.Fatal(err)
	}
	if got := f2.next(t); got.cfg.Model != "haiku" {
		t.Errorf("model after a restart = %q, want haiku", got.cfg.Model)
	}
	a2.Close()

	// A record edited by hand cannot bring in another model.
	rec := agentStatus(t, a2, idea.ID, id)
	rec.Model = "other"
	if _, err := st.SaveAgent(rec); err != nil {
		t.Fatal(err)
	}
	a3, f3 := newApp(t, Options{Store: st})
	recs, err := a3.Agents(idea.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		if r.ID != id && r.Model != "opus" {
			t.Errorf("model of %s agent %s = %q, want the default opus", r.Role, r.ID, r.Model)
		}
	}
	if err := a3.ResumeAgents(idea.ID, id); err != nil {
		t.Fatal(err)
	}
	if got := f3.next(t); got.cfg.Model != "opus" {
		t.Errorf("unknown model restored as %q", got.cfg.Model)
	}
}
