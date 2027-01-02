package app

import (
	"errors"
	"slices"
	"strings"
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

// The control agent says where the result of an input goes when it passes it on.
func TestResultInCorrectsPlaceholders(t *testing.T) {
	a, f := newApp(t, Options{})
	c, first, sub, sc := passInput(t, a, f)
	at, _ := placeholder(t, a, c.IdeaID, first)
	doors, err := a.CreateMemo(c, "doors", "", nil, forInput())
	if err != nil {
		t.Fatal(err)
	}
	// pass has the user write on the idea and the control agent pass it on.
	pass := func(in string, more ...string) string {
		t.Helper()
		if err := a.Input(c.IdeaID, "", "", "more", nil); err != nil {
			t.Fatal(err)
		}
		ctl := f.next(t)
		idea, err := a.Idea(c.IdeaID)
		if err != nil {
			t.Fatal(err)
		}
		id := idea.Inputs[len(idea.Inputs)-1].ID
		if _, ok := placeholder(t, a, c.IdeaID, id); !ok {
			t.Fatal("no placeholder at first")
		}
		if _, err := a.Send(c, sc.AgentID, Send{Inputs: append(more, id), ResultIn: in}); err != nil {
			t.Fatal(err)
		}
		ctl.answer("ok")
		waitStatus(t, a, c.IdeaID, c.AgentID, store.StatusIdle)
		return id
	}
	has := func(id string) bool { _, ok := placeholder(t, a, c.IdeaID, id); return ok }

	if id := pass(ResultInNew); !has(id) {
		t.Error("new: the placeholder is gone")
	}
	if id := pass(ResultInNone); has(id) {
		t.Error("none: the placeholder is still there")
	}
	// The first input is only background here.
	if id := pass(doors.ID, first); has(id) || !has(first) {
		t.Errorf("a memo: placeholder %v, that of the background input %v", has(id), has(first))
	}
	added := pass(first)
	if has(added) || !has(first) {
		t.Errorf("another input: placeholder %v, that of the other %v", has(added), has(first))
	}
	again := pass(added) // joins the first one too
	if has(again) || !has(first) {
		t.Errorf("an addition to an addition: placeholder %v, that of the first %v", has(again), has(first))
	}
	for _, in := range []string{"nope", sc.AgentID} {
		if _, err := a.Send(c, sc.AgentID, Send{Note: "x", ResultIn: in}); err == nil {
			t.Errorf("result_in %q was accepted", in)
		}
	}
	// The agent names only the addition it read last.
	m, err := a.CreateMemo(sc, "new", "", nil, forInput(again))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := frameOf(t, a, c.IdeaID, m.ID); got != at || has(first) {
		t.Errorf("the memo is at %v, want %v; placeholder %v", got, at, has(first))
	}
	sub.answer("done")
}

// The control agent ended its turn before it passed the input on, so its
// placeholder went.
func TestPlaceholderComesBack(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := idea.Inputs[0].ID
	ctl := f.next(t)
	c := ctl.caller(t, a)
	ctl.answer("too many agents are running")
	waitStatus(t, a, c.IdeaID, c.AgentID, store.StatusIdle)
	if _, ok := placeholder(t, a, idea.ID, id); ok {
		t.Fatal("the placeholder is still there")
	}
	if _, err := a.SpawnAgent(c, Spawn{Task: "work", Inputs: []string{id}, ResultIn: ResultInNew}); err != nil {
		t.Fatal(err)
	}
	if _, ok := placeholder(t, a, idea.ID, id); !ok {
		t.Error("the placeholder did not come back")
	}
	f.next(t).answer("done")
}

// The work on the first input fails, that on an addition to it goes on.
func TestPlaceholderPassesOn(t *testing.T) {
	a, f := newApp(t, Options{})
	c, first, sub, _ := passInput(t, a, f)
	at, _ := placeholder(t, a, c.IdeaID, first)
	if err := a.Input(c.IdeaID, "", "", "more", nil); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	idea, _ := a.Idea(c.IdeaID)
	added := idea.Inputs[1].ID
	if _, err := a.SpawnAgent(c, Spawn{Task: "more", Inputs: []string{added}, ResultIn: first}); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	other := f.next(t)
	sc := sub.caller(t, a)
	sub.answer("no memo")
	waitStatus(t, a, c.IdeaID, sc.AgentID, store.StatusFinished)
	if got, ok := placeholder(t, a, c.IdeaID, added); !ok || got != at {
		t.Errorf("the addition's placeholder is at %v, %v, want %v", got, ok, at)
	}
	other.answer("done")
}

// userInput has the user write on the idea and returns the input.
func userInput(t *testing.T, a *App, ideaID string, o InputOptions) store.Input {
	t.Helper()
	if err := a.InputWith(ideaID, "", "", "more", nil, o); err != nil {
		t.Fatal(err)
	}
	idea, err := a.Idea(ideaID)
	if err != nil {
		t.Fatal(err)
	}
	return idea.Inputs[len(idea.Inputs)-1]
}

// The user chose the place: the memo stays there, also with links.
func TestMemoAtChosenPlace(t *testing.T) {
	a, f := newApp(t, Options{})
	c, _, sub, sc := passInput(t, a, f)
	doors, err := a.CreateMemo(c, "doors", "", nil, forInput())
	if err != nil {
		t.Fatal(err)
	}
	at := store.Position{X: 2000, Y: 700}
	in := userInput(t, a, c.IdeaID, InputOptions{At: &at})
	ctl := f.next(t)
	if !strings.Contains(ctl.prompt, "[input "+in.ID+" on the idea, for a new memo]") {
		t.Errorf("prompt %q", ctl.prompt)
	}
	if p, ok := placeholder(t, a, c.IdeaID, in.ID); !ok || p.X != at.X || p.Y != at.Y {
		t.Errorf("placeholder at %v, %v", p, ok)
	}
	// A second one there goes beside it.
	near, err := a.FreePlace(c.IdeaID, at)
	if err != nil || near == at {
		t.Errorf("free place %v, %v", near, err)
	}
	// It comes back there after the control agent's turn ended too early.
	ctl.answer("too many agents")
	waitStatus(t, a, c.IdeaID, c.AgentID, store.StatusIdle)
	if _, err := a.Send(c, sc.AgentID, Send{Inputs: []string{in.ID}, ResultIn: ResultInNew}); err != nil {
		t.Fatal(err)
	}
	if p, ok := placeholder(t, a, c.IdeaID, in.ID); !ok || p.X != at.X || p.Y != at.Y {
		t.Errorf("back at %v, %v", p, ok)
	}
	m, err := a.CreateMemo(sc, "new", "", []string{doors.ID}, forInput(in.ID))
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := frameOf(t, a, c.IdeaID, m.ID); p.X != at.X || p.Y != at.Y {
		t.Errorf("memo at %v", p)
	}
	sub.answer("done")
}

// What the user writes on a placeholder joins it at once.
func TestAddition(t *testing.T) {
	a, f := newApp(t, Options{})
	c, first, sub, sc := passInput(t, a, f)
	has := func(id string) bool { _, ok := placeholder(t, a, c.IdeaID, id); return ok }
	in := userInput(t, a, c.IdeaID, InputOptions{AddsTo: first})
	if has(in.ID) || !has(first) {
		t.Errorf("placeholder %v, that of the first %v", has(in.ID), has(first))
	}
	ctl := f.next(t)
	if !strings.Contains(ctl.prompt, "[input "+in.ID+" on the idea, adds to input "+first+"]") {
		t.Errorf("prompt %q", ctl.prompt)
	}
	if _, err := a.Send(c, sc.AgentID, Send{Inputs: []string{in.ID}, ResultIn: first}); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	waitStatus(t, a, c.IdeaID, c.AgentID, store.StatusIdle)
	// The agent names only the addition, and still the first input has the memo:
	// another addition to it is an input on that memo.
	m, err := a.CreateMemo(sc, "new", "", nil, forInput(in.ID))
	if err != nil {
		t.Fatal(err)
	}
	if has(first) {
		t.Error("the placeholder is still there")
	}
	if err := a.InputWith(c.IdeaID, "", "", "late", nil, InputOptions{AddsTo: first}); err != nil {
		t.Fatal(err)
	}
	if got, err := a.st.Memo(c.IdeaID, m.ID); err != nil || len(got.Inputs) != 1 {
		t.Errorf("inputs of the memo: %v, %v", got.Inputs, err)
	}
	if err := a.InputWith(c.IdeaID, "", "", "x", nil, InputOptions{AddsTo: "nope"}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an unknown input: %v", err)
	}
	f.next(t).answer("ok")
	sub.answer("done")
}

// The control agent passes an input and an addition to it on together.
func TestAdditionPassedOnTogether(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	first := idea.Inputs[0].ID
	ctl := f.next(t)
	c := ctl.caller(t, a)
	in := userInput(t, a, idea.ID, InputOptions{AddsTo: first})
	if _, err := a.SpawnAgent(c, Spawn{Task: "work", Inputs: []string{first, in.ID}, ResultIn: ResultInNew}); err != nil {
		t.Fatal(err)
	}
	_, one := placeholder(t, a, idea.ID, first)
	_, two := placeholder(t, a, idea.ID, in.ID)
	if !one || two {
		t.Errorf("placeholders: %v, %v", one, two)
	}
	sub := f.next(t)
	ctl.answer("ok")
	f.next(t).answer("ok") // its turn for the addition
	sub.answer("done")
}

// The work on the input ends without a memo before the control agent passed the
// addition on: the addition keeps the placeholder, and takes further ones.
func TestAdditionKeepsPlaceholder(t *testing.T) {
	a, f := newApp(t, Options{})
	c, first, sub, sc := passInput(t, a, f)
	at, _ := placeholder(t, a, c.IdeaID, first)
	in := userInput(t, a, c.IdeaID, InputOptions{AddsTo: first})
	ctl := f.next(t)
	sub.answer("no memo")
	waitStatus(t, a, c.IdeaID, sc.AgentID, store.StatusFinished)
	if p, ok := placeholder(t, a, c.IdeaID, in.ID); !ok || p != at {
		t.Errorf("the addition's placeholder is at %v, %v, want %v", p, ok, at)
	}
	again := userInput(t, a, c.IdeaID, InputOptions{AddsTo: in.ID})
	if _, ok := placeholder(t, a, c.IdeaID, again.ID); ok {
		t.Error("an addition to the addition has a placeholder of its own")
	}
	if _, err := a.SpawnAgent(c, Spawn{Task: "more", Inputs: []string{in.ID}, ResultIn: first}); err != nil {
		t.Fatal(err)
	}
	if p, ok := placeholder(t, a, c.IdeaID, in.ID); !ok || p != at {
		t.Errorf("passed on, it is at %v, %v, want %v", p, ok, at)
	}
	ctl.answer("ok")
}

// A memo appears where the user dropped its placeholder, also with links.
func TestMovePlaceholder(t *testing.T) {
	a, f := newApp(t, Options{})
	c, first, sub, sc := passInput(t, a, f)
	doors, err := a.CreateMemo(c, "doors", "", nil, forInput())
	if err != nil {
		t.Fatal(err)
	}
	move := func(in string, x, y int) {
		t.Helper()
		if err := a.MoveMemo(c.IdeaID, store.PlaceholderID(in), store.Position{X: x, Y: y}); err != nil {
			t.Fatal(err)
		}
	}
	is := func(id string, x, y int) {
		t.Helper()
		if p, ok := frameOf(t, a, c.IdeaID, id); !ok || p.X != x || p.Y != y {
			t.Errorf("%s is at %v, %v, want %d, %d", id, p, ok, x, y)
		}
	}
	move(first, -500, 300)
	is(store.PlaceholderID(first), -500, 300)
	m, err := a.CreateMemo(sc, "new", "", []string{doors.ID}, forInput(first))
	if err != nil {
		t.Fatal(err)
	}
	is(m.ID, -500, 300)
	// The memo came while the user was dragging.
	move(first, 1500, -40)
	is(m.ID, 1500, -40)
	if _, ok := placeholder(t, a, c.IdeaID, first); ok {
		t.Error("the placeholder is back")
	}

	// It comes back where it was dropped.
	in := userInput(t, a, c.IdeaID, InputOptions{})
	ctl := f.next(t)
	move(in.ID, 3000, 800)
	ctl.answer("too many agents")
	waitStatus(t, a, c.IdeaID, c.AgentID, store.StatusIdle)
	if _, ok := placeholder(t, a, c.IdeaID, in.ID); ok {
		t.Fatal("it did not go")
	}
	move(in.ID, 0, 0) // gone during the drag, without a memo
	if _, ok := placeholder(t, a, c.IdeaID, in.ID); ok {
		t.Error("moving brought it back")
	}
	if _, err := a.Send(c, sc.AgentID, Send{Inputs: []string{in.ID}, ResultIn: ResultInNew}); err != nil {
		t.Fatal(err)
	}
	is(store.PlaceholderID(in.ID), 3000, 800)

	if err := a.MoveMemo(c.IdeaID, store.PlaceholderID("nope"), store.Position{}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an unknown input: %v", err)
	}
	sub.answer("done")
}

// A memo is linked to the one that the user drew a link from, whether the agent
// links it or not, and agents don't hear of user memos.
func TestMemoWithDrawnLink(t *testing.T) {
	a, f := newApp(t, Options{})
	c, _, sub, sc := passInput(t, a, f)
	doors, err := a.CreateMemo(c, "doors", "", nil, forInput())
	if err != nil {
		t.Fatal(err)
	}
	note, err := a.CreateUserMemo(c.IdeaID, store.Position{X: 900, Y: 900})
	if err != nil {
		t.Fatal(err)
	}
	at := store.Position{X: 2000, Y: 700}
	ask := func(from string) (in store.Input, prompt string) {
		t.Helper()
		in = userInput(t, a, c.IdeaID, InputOptions{At: &at, LinkTo: from})
		ctl := f.next(t)
		ctl.answer("ok")
		waitStatus(t, a, c.IdeaID, c.AgentID, store.StatusIdle)
		if _, err := a.Send(c, sc.AgentID, Send{Inputs: []string{in.ID}, ResultIn: ResultInNew}); err != nil {
			t.Fatal(err)
		}
		return in, ctl.prompt
	}
	create := func(in store.Input, links ...string) store.Memo {
		t.Helper()
		m, err := a.CreateMemo(sc, "new", "", links, forInput(in.ID))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}

	in, prompt := ask(doors.ID)
	if !strings.Contains(prompt, "[input "+in.ID+" on the idea, for a new memo linked to memo "+doors.ID+"]") {
		t.Errorf("prompt %q", prompt)
	}
	if m := create(in); !slices.Equal(m.LinkIDs(true), []string{doors.ID}) {
		t.Errorf("links %v", m.LinkIDs(true))
	}
	if m := create(in); len(m.LinkIDs(true)) != 0 {
		t.Errorf("the second memo has links %v", m.LinkIDs(true))
	}
	in, _ = ask(doors.ID)
	if m := create(in, doors.ID); !slices.Equal(m.LinkIDs(true), []string{doors.ID}) {
		t.Errorf("links %v", m.LinkIDs(true))
	}

	in, prompt = ask(note.ID)
	if strings.Contains(prompt, note.ID) || !strings.Contains(prompt, "for a new memo]") {
		t.Errorf("prompt %q", prompt)
	}
	m := create(in)
	if len(m.LinkIDs(true)) != 0 {
		t.Errorf("the agent's memo has links %v", m.LinkIDs(true))
	}
	if u, err := a.UserMemo(c.IdeaID, note.ID); err != nil || !slices.Equal(u.Links, []string{m.ID}) {
		t.Errorf("user memo links %v, %v", u.Links, err)
	}

	in, _ = ask(doors.ID)
	if err := a.ArchiveMemo(c.IdeaID, doors.ID); err != nil {
		t.Fatal(err)
	}
	if m := create(in); len(m.LinkIDs(true)) != 0 {
		t.Errorf("linked to an archived memo: %v", m.LinkIDs(true))
	}
	sub.answer("done")
}
