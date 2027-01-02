package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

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

// placeholders returns the idea's placeholders that are not archived.
func placeholders(t *testing.T, a *App, ideaID string) []store.Memo {
	t.Helper()
	memos, err := a.Memos(ideaID)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(memos, func(m store.Memo) bool { return !m.Placeholder || m.Archived() })
}

func memoOf(t *testing.T, a *App, ideaID, id string) store.Memo {
	t.Helper()
	m, err := a.st.Memo(ideaID, id)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// addMemo has the user add a memo at a place, and returns its placeholder.
func addMemo(t *testing.T, a *App, ideaID, text, from string, at store.Position) store.Memo {
	t.Helper()
	before := placeholders(t, a, ideaID)
	if err := a.InputWith(ideaID, "", "", text, nil, InputOptions{At: &at, LinkTo: from}); err != nil {
		t.Fatal(err)
	}
	for _, m := range placeholders(t, a, ideaID) {
		if !slices.ContainsFunc(before, func(o store.Memo) bool { return o.ID == m.ID }) {
			return m
		}
	}
	t.Fatal("no placeholder")
	return store.Memo{}
}

func fill(t *testing.T, a *App, c Caller, m store.Memo, content string, r MemoReport) store.Memo {
	t.Helper()
	m = memoOf(t, a, c.IdeaID, m.ID)
	title := "result"
	m, err := a.UpdateMemo(c, m.ID, m.Version, &title, &content, r)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

const fillHeader = "[note from the app: fill in the placeholder]"

// From "Add Memo" to the finished memo, with an addition.
func TestAddMemo(t *testing.T) {
	a, f := newApp(t, Options{})
	c, _, sub, sc := passInput(t, a, f)
	doors, err := a.CreateMemo(c, "doors", "", nil, forInput())
	if err != nil {
		t.Fatal(err)
	}
	at := store.Position{X: 2000, Y: 700}
	m := addMemo(t, a, c.IdeaID, "Compare *roofs*\n\nprice", doors.ID, at)
	if m.Title != "Compare roofs" || len(m.Inputs) != 1 || m.StartedFrom != doors.ID || !slices.Equal(m.LinkIDs(true), []string{doors.ID}) {
		t.Errorf("the placeholder is %+v", m)
	}
	if p, _ := frameOf(t, a, c.IdeaID, m.ID); p.X != at.X || p.Y != at.Y {
		t.Errorf("it is at %v", p)
	}
	if u, err := a.Unread(c.IdeaID); err != nil || u[m.ID] != (store.Change{}) {
		t.Errorf("it counts as unread: %v, %v", u, err)
	}
	in := m.Inputs[0].ID
	ctl := f.next(t)
	header := "[input " + in + " on placeholder memo " + m.ID + ` "Compare roofs"]`
	if !strings.Contains(ctl.prompt, header) || strings.Contains(ctl.prompt, "[note from the app") {
		t.Errorf("prompt %q", ctl.prompt)
	}
	if _, err := a.SpawnAgent(c, Spawn{Task: "roofs", Inputs: []string{in}, Note: "an answer", MemoID: m.ID, ResultIn: m.ID}); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	roofs := f.next(t)
	rc := roofs.caller(t, a)
	want := header + `
Compare *roofs*

price

[note from the control agent]
an answer

[note from the app: fill in the placeholder]
Memo ` + m.ID + ` is a placeholder: it is empty, and the user waits for your result there.
- Write the result into it with update_memo, with a title and the content. Don't create another memo for it.
- It becomes an ordinary memo with your first content, and can't become a placeholder again.
- The user started it from memo ` + doors.ID + ` "doors", and the two are linked already. Read that memo first: the input is likely about it.`
	if !strings.Contains(roofs.prompt, want) {
		t.Errorf("the subagent got\n%s\nwant\n%s", roofs.prompt, want)
	}

	// An addition while it is empty says the same again.
	if err := a.Input(c.IdeaID, m.ID, "", "and weight", nil); err != nil {
		t.Fatal(err)
	}
	ctl = f.next(t)
	added := memoOf(t, a, c.IdeaID, m.ID).Inputs[1].ID
	if !strings.Contains(ctl.prompt, "[input "+added+" on placeholder memo "+m.ID) {
		t.Errorf("prompt %q", ctl.prompt)
	}
	if msg, err := a.delegationTo(c, rc.AgentID, []string{added}, m.ID); err != nil || !strings.Contains(msg, fillHeader) {
		t.Errorf("the addition says %q, %v", msg, err)
	}

	// No other memo for the input, neither by the agent nor by one that got it
	// as background.
	if _, err := a.Send(c, sc.AgentID, Send{Inputs: []string{in}, ResultIn: ResultInNone}); err != nil {
		t.Fatal(err)
	}
	for _, by := range []Caller{rc, sc, c} {
		_, err := a.CreateMemo(by, "another", "x", nil, forInput(in))
		if err == nil || !strings.Contains(err.Error(), m.ID) || !strings.Contains(err.Error(), "update_memo") {
			t.Errorf("a second memo by %s: %v", by.AgentID, err)
		}
	}
	// A title alone leaves it a placeholder.
	title := "Roofs"
	if got, err := a.EditMemo(rc, m.ID, &title, nil, forInput(in)); err != nil || !got.Placeholder || got.Title != title {
		t.Errorf("with a title: %+v, %v", got, err)
	}
	got := fill(t, a, rc, m, "an outline", forInput(in))
	if got.Placeholder || got.StartedFrom != "" || !got.Created.After(m.Created) || !slices.Equal(got.LinkIDs(true), []string{doors.ID}) {
		t.Errorf("filled in: %+v", got)
	}
	if u, err := a.Unread(c.IdeaID); err != nil || !u[m.ID].New {
		t.Errorf("it does not count as new: %v, %v", u[m.ID], err)
	}
	acts, err := a.Activities(c.IdeaID)
	if err != nil {
		t.Fatal(err)
	}
	acts = slices.DeleteFunc(acts, func(act store.Activity) bool { return act.MemoID != m.ID })
	if len(acts) != 1 || acts[0].Kind != store.ActivityCreated {
		t.Errorf("activities %+v", acts)
	}
	// From now on it is a memo like any other.
	if msg, err := a.delegationTo(c, rc.AgentID, []string{added}, m.ID); err != nil || strings.Contains(msg, "[note from the app") || !strings.Contains(msg, " on memo "+m.ID) {
		t.Errorf("an addition afterwards says %q, %v", msg, err)
	}
	if _, err := a.CreateMemo(rc, "details", "x", []string{m.ID}, forInput(in)); err != nil {
		t.Errorf("a further memo: %v", err)
	}
	ctl.answer("ok")
	roofs.answer("done")
	sub.answer("done")
}

// delegationTo returns what an agent would get with inputs whose result goes
// into a memo.
func (a *App) delegationTo(c Caller, agent string, inputs []string, in string) (string, error) {
	msg, err := a.delegation(c.IdeaID, inputs, "")
	if err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	r, err := a.resultLocked(c, agent, msg.Inputs, in)
	if err != nil {
		return "", err
	}
	err = a.giveResultLocked(c.IdeaID, &msg, r, "", "")
	return msg.Text, err
}

// A user memo that the user started a memo from is linked to it, and no agent
// hears of that.
func TestAddMemoFromUserMemo(t *testing.T) {
	a, f := newApp(t, Options{})
	c, _, sub, sc := passInput(t, a, f)
	note, err := a.CreateUserMemo(c.IdeaID, store.Position{X: 900, Y: 900})
	if err != nil {
		t.Fatal(err)
	}
	at := store.Position{X: 2000, Y: 700}
	m := addMemo(t, a, c.IdeaID, "roofs", note.ID, at)
	if u, err := a.UserMemo(c.IdeaID, note.ID); err != nil || !slices.Equal(u.Links, []string{m.ID}) {
		t.Errorf("the note links to %v, %v", u.Links, err)
	}
	if m.StartedFrom != "" || len(m.Links) > 0 {
		t.Errorf("the placeholder tells of the note: %+v", m)
	}
	ctl := f.next(t)
	msg, err := a.delegationTo(c, sc.AgentID, []string{m.Inputs[0].ID}, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if text := ctl.prompt + msg; strings.Contains(text, note.ID) || strings.Contains(msg, "linked") {
		t.Errorf("agents hear of the note: %s", text)
	}
	// Linking fails, here as the note is archived: that is no agent's business.
	if err := a.ArchiveMemo(c.IdeaID, note.ID); err != nil {
		t.Fatal(err)
	}
	if m := addMemo(t, a, c.IdeaID, "walls", note.ID, at); m.StartedFrom != "" || len(m.Inputs) != 1 {
		t.Errorf("from an archived note: %+v", m)
	}
	ctl.answer("ok")
	f.next(t).answer("ok")
	sub.answer("done")
}

// A message to the control agent gets a placeholder once it asks for a new memo.
func TestNewMemoForInputOnIdea(t *testing.T) {
	a, f := newApp(t, Options{MaxSubagents: 1})
	c, first, sub, sc := passInput(t, a, f)
	if got := placeholders(t, a, c.IdeaID); len(got) > 0 {
		t.Fatalf("placeholders before the control agent asked for one: %+v", got)
	}
	if _, err := a.SpawnAgent(c, Spawn{Task: "x", Inputs: []string{first}, ResultIn: ResultInNew}); err == nil || len(placeholders(t, a, c.IdeaID)) > 0 {
		t.Errorf("refused (%v), and still there is a placeholder", err)
	}
	for _, in := range []string{"nope", first, sc.AgentID} {
		if _, err := a.Send(c, sc.AgentID, Send{Inputs: []string{first}, ResultIn: in}); err == nil || !strings.Contains(err.Error(), "result_in") {
			t.Errorf("result_in %q: %v", in, err)
		}
	}
	if _, err := a.Send(c, sc.AgentID, Send{Note: "x", ResultIn: ResultInNew}); err != nil || len(placeholders(t, a, c.IdeaID)) > 0 {
		t.Errorf("without inputs: %v, %+v", err, placeholders(t, a, c.IdeaID))
	}
	if _, err := a.Send(c, sc.AgentID, Send{Inputs: []string{first}, ResultIn: ResultInNew}); err != nil {
		t.Fatal(err)
	}
	got := placeholders(t, a, c.IdeaID)
	if len(got) != 1 || got[0].Title != "idea" || !slices.Equal(got[0].For, []string{first}) || len(got[0].Inputs) > 0 {
		t.Fatalf("placeholders %+v", got)
	}
	m := got[0]
	// Sent again, it is the same one.
	if msg, err := a.delegationTo(c, sc.AgentID, []string{first}, ResultInNew); err != nil || !strings.Contains(msg, "Memo "+m.ID+" is a placeholder") {
		t.Errorf("again: %q, %v", msg, err)
	}
	// The agent may link it to others, as it can't with update_memo.
	doors, err := a.CreateMemo(c, "doors", "", nil, forInput())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.LinkMemos(sc, m.ID, doors.ID); err != nil {
		t.Errorf("link: %v", err)
	}
	if got := fill(t, a, sc, m, "text", forInput(first)); got.Placeholder || got.For != nil {
		t.Errorf("filled in: %+v", got)
	}
	sub.answer("done")
}

// A new memo for an input on another memo is linked to that. A second agent for
// the same input gets a memo of its own.
func TestNewMemoForInputOnMemo(t *testing.T) {
	a, f := newApp(t, Options{})
	c, first, sub, _ := passInput(t, a, f)
	doors, err := a.CreateMemo(c, "doors", "", nil, forInput())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Input(c.IdeaID, doors.ID, "", "two lists", nil); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	in := memoOf(t, a, c.IdeaID, doors.ID).Inputs[0].ID
	// The first input is only background.
	var subs []turn
	for range 2 {
		if _, err := a.SpawnAgent(c, Spawn{Task: "list", Inputs: []string{first, in}, MemoID: doors.ID, ResultIn: ResultInNew}); err != nil {
			t.Fatal(err)
		}
		subs = append(subs, f.next(t))
	}
	got := placeholders(t, a, c.IdeaID)
	if len(got) != 2 {
		t.Fatalf("placeholders %+v", got)
	}
	for i, m := range got {
		if m.Title != "two lists" || !slices.Equal(m.For, []string{in}) || !slices.Equal(m.LinkIDs(true), []string{doors.ID}) {
			t.Errorf("placeholder %+v", m)
		}
		if p := subs[i].prompt; !strings.Contains(p, "- It is linked to memo "+doors.ID+` "doors" already.`) || strings.Contains(p, "started it from") {
			t.Errorf("prompt %q", p)
		}
	}
	// The second agent, done with its own, is not held to that of the first.
	sc2 := subs[1].caller(t, a)
	fill(t, a, sc2, got[1], "list", forInput(in))
	if _, err := a.CreateMemo(sc2, "more", "x", nil, forInput(in)); err != nil {
		t.Errorf("a further memo: %v", err)
	}
	ctl.answer("ok")
	for _, s := range append(subs, sub) {
		s.answer("done")
	}
}

// Work that ends without a result leaves the placeholder, for the user to go on
// with or to archive.
func TestPlaceholderStaysWithoutResult(t *testing.T) {
	a, f := newApp(t, Options{})
	c, _, sub, sc := passInput(t, a, f)
	m := addMemo(t, a, c.IdeaID, "roofs", "", store.Position{})
	ctl := f.next(t)
	if _, err := a.Send(c, sc.AgentID, Send{Inputs: []string{m.Inputs[0].ID}, ResultIn: m.ID}); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	sub.answer("ok")
	f.next(t).answer("nothing to write down")
	waitStatus(t, a, c.IdeaID, sc.AgentID, store.StatusFinished)
	if got := memoOf(t, a, c.IdeaID, m.ID); !got.Placeholder || got.Archived() {
		t.Errorf("the placeholder is %+v", got)
	}
	// The control agent can put the agent's answer there.
	got, err := a.CreateMemoFromResult(c, "Roofs", sc.AgentID, nil, forInput(m.Inputs[0].ID))
	if err != nil || got.ID != m.ID || got.Placeholder || got.Title != "Roofs" || got.Content != "nothing to write down" {
		t.Errorf("from the result: %+v, %v", got, err)
	}

	m = addMemo(t, a, c.IdeaID, "walls", "", store.Position{})
	if err := a.ArchiveMemo(c.IdeaID, m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateMemo(c, "elsewhere", "x", nil, forInput(m.Inputs[0].ID)); err != nil {
		t.Errorf("with the placeholder archived: %v", err)
	}
}
