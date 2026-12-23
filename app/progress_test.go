package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// steps returns the kinds of progress of an input, in order.
func steps(t *testing.T, a *App, ideaID, inputID string) string {
	t.Helper()
	ps, err := a.InputProgress(ideaID)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, p := range ps {
		if p.InputID == inputID {
			kinds = append(kinds, p.Kind)
		}
	}
	return strings.Join(kinds, " ")
}

// passInput starts an idea and a subagent that gets its input.
func passInput(t *testing.T, a *App, f *fakeStarter) (c Caller, inputID string, sub turn, sc Caller) {
	t.Helper()
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	inputID = idea.Inputs[0].ID
	ctl := f.next(t)
	c = ctl.caller(t, a)
	if _, err := a.SpawnAgent(c, Spawn{Task: "work", Inputs: []string{inputID}}); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	sub = f.next(t)
	waitStatus(t, a, c.IdeaID, c.AgentID, store.StatusIdle)
	return c, inputID, sub, sub.caller(t, a)
}

func TestMemoChangeNamesInputAndChapters(t *testing.T) {
	a, f := newApp(t, Options{})
	c, id, sub, sc := passInput(t, a, f)
	later, err := a.st.AddInput(c.IdeaID, "", store.Input{Text: "later"}) // not passed to the subagent
	if err != nil {
		t.Fatal(err)
	}
	report := func(ids []string, minor bool, changes ...Change) MemoReport {
		return MemoReport{Status: store.MemoAnswer, Summary: "s", Inputs: ids, Minor: minor, Changes: changes}
	}
	content := "x\n\n## The `new` plan\n\ny\n\n## Costs\n\nz\n\n## Costs"
	for name, tt := range map[string]struct {
		r    MemoReport
		want string
	}{
		"no input":        {report(nil, true), id},
		"other input":     {report([]string{later.ID}, true), id},
		"nothing said":    {report([]string{id}, false), "minor"},
		"empty note":      {report([]string{id}, false, Change{Note: " "}), "empty"},
		"unknown heading": {report([]string{id}, false, Change{Heading: "Price", Note: "n"}), `"The new plan", "Costs"`},
	} {
		if _, err := a.CreateMemo(sc, "Plan", content, nil, tt.r); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: err = %v, want one with %q", name, err, tt.want)
		}
	}
	if ms, _ := a.st.Memos(c.IdeaID); len(ms) != 0 {
		t.Fatalf("refused changes made memos: %v", ms)
	}

	m, err := a.CreateMemo(sc, "Plan", content, nil, report([]string{id, id}, false,
		Change{Note: "The plan"}, Change{Heading: "## the new plan", Note: "How\nit goes"}, Change{Heading: "costs-1", Note: strings.Repeat("x", 200)}))
	if err != nil {
		t.Fatal(err)
	}
	// The heading must be there after the change, not before.
	edit := func(old, new, heading string) error {
		_, err := a.EditMemo(sc, m.ID, nil, []Replacement{{Old: old, New: new}}, report([]string{id}, false, Change{Heading: heading, Note: "n"}))
		return err
	}
	if err := edit("## The `new` plan", "## The old plan", "The new plan"); err == nil {
		t.Error("a heading that the change removes was accepted")
	}
	if err := edit("## The `new` plan", "## The old plan", "The old plan"); err != nil {
		t.Error(err)
	}
	acts, _ := a.Activities(c.IdeaID)
	if len(acts) != 2 {
		t.Fatalf("activities = %+v", acts)
	}
	n := acts[0].Notes
	if !slices.Equal(acts[0].Inputs, []string{id}) || len(n) != 3 || n[0] != (store.ChangeNote{Note: "The plan"}) ||
		n[1] != (store.ChangeNote{Chapter: "the-new-plan", Note: "How it goes"}) || n[2].Chapter != "costs-1" || len([]rune(n[2].Note)) != maxNote {
		t.Errorf("activity = %+v", acts[0])
	}
	if acts[0].Turn.IsZero() || !acts[0].Turn.Equal(acts[1].Turn) {
		t.Errorf("turns = %v, %v; want the same", acts[0].Turn, acts[1].Turn)
	}
	// An agent memo needs none of it.
	if _, err := a.CreateMemoOfKind(sc, "Raw", "x", store.KindNotes, nil, MemoReport{}); err != nil {
		t.Error(err)
	}
	// The control agent may name any input, but only one there is.
	if _, err := a.CreateMemo(c, "x", "", nil, MemoReport{Minor: true, Inputs: []string{later.ID}}); err != nil {
		t.Error(err)
	}
	if _, err := a.CreateMemo(c, "x", "", nil, MemoReport{Minor: true, Inputs: []string{"deadbeef"}}); err == nil {
		t.Error("the control agent named an unknown input")
	}
	sub.answer("done")
	f.next(t).answer("ok")
}

func TestInputProgress(t *testing.T) {
	a, f := newApp(t, Options{})
	c, id, sub, sc := passInput(t, a, f)
	// The control agent is done with it, but the subagent is not.
	if got := steps(t, a, c.IdeaID, id); got != "sent" {
		t.Errorf("while the subagent works: %q", got)
	}
	sub.answer("done")
	f.next(t).answer("ok")
	if got := steps(t, a, c.IdeaID, id); got != "sent finished" {
		t.Errorf("after its turn: %q", got)
	}
	ps, err := a.InputProgress(c.IdeaID)
	if err != nil {
		t.Fatal(err)
	}
	if end := ps[len(ps)-1]; end.Task == "" || end.Runner != store.HostRunner {
		t.Errorf("the end names no task and runner: %+v", end)
	}
	// Passed on again as background, it stays as it was, also if the agent is cancelled.
	if err := a.SendToAgent(c, sc.AgentID, []string{id}, "", false); err != nil {
		t.Fatal(err)
	}
	f.next(t)
	if _, err := a.CancelSubagent(c, sc.AgentID); err != nil {
		t.Fatal(err)
	}
	if got := steps(t, a, c.IdeaID, id); got != "sent finished" {
		t.Errorf("after background work: %q", got)
	}
}

func TestInputProgressStoppedThenFinished(t *testing.T) {
	a, f := newApp(t, Options{})
	c, id, _, sc := passInput(t, a, f)
	if _, err := a.CancelSubagent(c, sc.AgentID); err != nil {
		t.Fatal(err)
	}
	if got := steps(t, a, c.IdeaID, id); got != "sent stopped" {
		t.Errorf("after the cancel: %q", got)
	}
	waitStatus(t, a, c.IdeaID, sc.AgentID, store.StatusCancelled)
	if err := a.SendToAgent(c, sc.AgentID, []string{id}, "", false); err != nil {
		t.Fatal(err)
	}
	f.next(t).answer("done")
	f.next(t).answer("ok")
	if got := steps(t, a, c.IdeaID, id); got != "sent stopped finished" {
		t.Errorf("after another try: %q", got)
	}
}

// An archiving is for the input the control agent is working on.
func TestArchivingIsForTheInput(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	m, err := a.CreateMemo(c, "Old", "", nil, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.ArchiveMemos(c, []string{m.ID}); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	acts, _ := a.Activities(idea.ID)
	if len(acts) != 2 || len(acts[0].Inputs) != 0 || !slices.Equal(acts[1].Inputs, []string{idea.Inputs[0].ID}) {
		t.Errorf("activities = %+v", acts)
	}
}

// What an input was part of when the app stopped still counts as its work.
func TestSuspendKeepsInputs(t *testing.T) {
	ag := &agent{rec: store.AgentRecord{Current: &store.Message{Text: "a", Inputs: []string{"i1"}}, Read: []store.Message{{Text: "b", Inputs: []string{"i2"}}}}}
	suspendLocked(ag)
	if !ag.rec.Has("i1") || !ag.rec.Has("i2") {
		t.Errorf("queue = %+v", ag.rec.Queue)
	}
}
