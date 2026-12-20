package app

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/severinraez/thoughttree/agents"
)

// Finished calls are kept for an hour, per idea, also when their turn is
// cancelled. They change neither the transcript nor the stored record.
func TestCalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, f := newApp(t, Options{})
		defer a.Close()
		idea, err := a.StartIdea("hello", nil)
		if err != nil {
			t.Fatal(err)
		}
		tr := f.next(t)
		before, err := a.Agents(idea.ID)
		if err != nil || len(before) != 1 {
			t.Fatalf("agents = %+v, %v", before, err)
		}
		changed, cancel := a.Subscribe(idea.ID)
		defer cancel()
		finish := func(output int) {
			now := time.Now()
			tr.cfg.OnEvent(agents.Event{Kind: agents.EventCall, Call: &agents.Call{
				Start: now.Add(-time.Second), End: now, Usage: agents.Usage{InputTokens: 7, OutputTokens: output}}})
		}
		check := func(when string, want ...int) {
			t.Helper()
			got := a.Calls(idea.ID)
			if len(got) != len(want) {
				t.Fatalf("%s: calls = %+v, want output %v", when, got, want)
			}
			for i, c := range got {
				if c.Usage.OutputTokens != want[i] || c.Usage.InputTokens != 7 {
					t.Errorf("%s: calls = %+v, want output %v", when, got, want)
				}
			}
		}

		check("before")
		time.Sleep(time.Minute)
		finish(1)
		select {
		case <-changed:
		default:
			t.Error("no change published")
		}
		if after, err := a.Agents(idea.ID); err != nil || !after[0].Updated.Equal(before[0].Updated) {
			t.Errorf("agents = %+v, %v; the record was saved", after, err)
		}
		if es, _, _, err := a.Transcript(idea.ID, before[0].ID, 0); err != nil || len(es) != 1 {
			t.Errorf("transcript = %s, %v; want only the prompt", show(es), err)
		}
		time.Sleep(30 * time.Minute)
		finish(2)
		if err := a.CancelAgent(idea.ID, before[0].ID); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		check("after the turn was cancelled", 1, 2)
		if other := a.Calls("other"); len(other) != 0 {
			t.Errorf("calls of another idea = %+v", other)
		}

		time.Sleep(31 * time.Minute)
		check("an hour later", 2)
		finish(3)
		if n := len(a.calls.byIdea[idea.ID]); n != 2 {
			t.Errorf("%d calls kept, want 2", n)
		}
	})
}

// The calls tell the control agent's from those of subagents.
func TestCallsOfControlAgent(t *testing.T) {
	a, f := newApp(t, Options{})
	defer a.Close()
	idea, err := a.StartIdea("hello", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	if _, err := a.SpawnAgent(ctl.caller(t, a), Spawn{Task: "t", Note: "work"}); err != nil {
		t.Fatal(err)
	}
	ctl.cfg.OnEvent(agents.Event{Kind: agents.EventCall, Call: &agents.Call{End: time.Now(), Usage: agents.Usage{OutputTokens: 1}}})
	ctl.answer("Spawned.")
	sub := f.next(t)
	sub.cfg.OnEvent(agents.Event{Kind: agents.EventCall, Call: &agents.Call{End: time.Now(), Usage: agents.Usage{OutputTokens: 2}}})
	sub.answer("done")

	got := a.Calls(idea.ID)
	if len(got) != 2 || got[0].Usage.OutputTokens != 1 || !got[0].Control || got[1].Usage.OutputTokens != 2 || got[1].Control {
		t.Errorf("calls = %+v; want the first one by the control agent", got)
	}
}
