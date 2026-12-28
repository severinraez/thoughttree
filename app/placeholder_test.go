package app

import (
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// placeholder returns the frame of an input's placeholder, if it has one.
func placeholder(t *testing.T, a *App, ideaID, inputID string) (store.Frame, bool) {
	t.Helper()
	f, ok := frameOf(t, a, ideaID, store.PlaceholderID(inputID))
	return f, ok
}

func frameOf(t *testing.T, a *App, ideaID, id string) (store.Frame, bool) {
	t.Helper()
	l, err := a.Layout(ideaID)
	if err != nil {
		t.Fatal(err)
	}
	f, ok := l[id]
	return f, ok
}

func forInput(ids ...string) MemoReport {
	return MemoReport{Status: store.MemoAnswer, Summary: "s", Inputs: ids, Minor: true}
}

func TestPlaceholderBecomesMemo(t *testing.T) {
	a, f := newApp(t, Options{})
	c, id, sub, sc := passInput(t, a, f)
	at, ok := placeholder(t, a, c.IdeaID, id)
	if !ok {
		t.Fatal("the first input has no placeholder")
	}
	// A memo for no input, and a second placeholder, stay clear of it.
	other, err := a.CreateMemo(c, "other", "", nil, forInput())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Input(c.IdeaID, "", "", "more", nil); err != nil {
		t.Fatal(err)
	}
	idea, err := a.Idea(c.IdeaID)
	if err != nil {
		t.Fatal(err)
	}
	second := idea.Inputs[1].ID
	o, _ := frameOf(t, a, c.IdeaID, other.ID)
	p2, ok := placeholder(t, a, c.IdeaID, second)
	if !ok || o == at || p2 == at || p2 == o {
		t.Errorf("placeholder at %v, memo at %v, second placeholder at %v, %v", at, o, p2, ok)
	}
	// A reset moves them along with the memos, and undoing it puts them back.
	before, err := a.ResetLayout(c.IdeaID, false, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := placeholder(t, a, c.IdeaID, id); !ok {
		t.Error("the reset lost the placeholder")
	}
	if before != nil {
		if err := a.SetLayout(c.IdeaID, before); err != nil {
			t.Fatal(err)
		}
	}
	if p, _ := placeholder(t, a, c.IdeaID, id); p != at {
		t.Errorf("after undoing the reset it is at %v, want %v", p, at)
	}
	m, err := a.CreateMemo(sc, "new", "", nil, forInput(id))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := frameOf(t, a, c.IdeaID, m.ID); got != at {
		t.Errorf("the memo is at %v, want the placeholder's place %v", got, at)
	}
	if _, ok := placeholder(t, a, c.IdeaID, id); ok {
		t.Error("the placeholder is still there")
	}
	if _, ok := placeholder(t, a, c.IdeaID, second); !ok {
		t.Error("the other placeholder is gone")
	}
	sub.answer("done")
}

func TestPlaceholderOfLinkedMemo(t *testing.T) {
	a, f := newApp(t, Options{})
	c, id, sub, sc := passInput(t, a, f)
	doors, err := a.CreateMemo(c, "doors", "", nil, forInput())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateMemo(sc, "new", "", []string{doors.ID}, forInput(id)); err != nil {
		t.Fatal(err)
	}
	if _, ok := placeholder(t, a, c.IdeaID, id); ok {
		t.Error("the placeholder is still there")
	}
	sub.answer("done")
}

func TestPlaceholderGoesWithoutMemo(t *testing.T) {
	a, f := newApp(t, Options{})
	c, id, sub, _ := passInput(t, a, f)
	if _, ok := placeholder(t, a, c.IdeaID, id); !ok {
		t.Fatal("it went when the control agent passed the input on")
	}
	sub.answer("nothing to write down")
	waitStatus(t, a, c.IdeaID, sub.caller(t, a).AgentID, store.StatusFinished)
	if _, ok := placeholder(t, a, c.IdeaID, id); ok {
		t.Error("the placeholder is still there")
	}
}

func TestNoPlaceholderForInputOnMemo(t *testing.T) {
	a, f := newApp(t, Options{})
	c, id, sub, sc := passInput(t, a, f)
	m, err := a.CreateMemo(sc, "new", "", nil, forInput(id))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Input(c.IdeaID, m.ID, "", "more", nil); err != nil {
		t.Fatal(err)
	}
	l, err := a.Layout(c.IdeaID)
	if err != nil {
		t.Fatal(err)
	}
	if len(l) != 1 {
		t.Errorf("layout %v, want only the memo", l)
	}
	sub.answer("done")
}
