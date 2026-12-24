package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/layout"
	"github.com/severinraez/thoughttree/store"
)

func memoIDs(ms []store.Memo) []string {
	var ids []string
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	return ids
}

func TestArchiveMemo(t *testing.T) {
	a, f := newApp(t, Options{})
	if _, err := a.StartIdea("idea", nil); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	defer ctl.answer("ok")
	c := ctl.caller(t, a)
	root, err := a.CreateMemo(c, "root", "house", nil, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	gone, err := a.CreateMemo(c, "gone", "house too", []string{root.ID}, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.MarkLook(c.IdeaID, gone.ID, true); err != nil {
		t.Fatal(err)
	}
	events, cancel := a.Subscribe(c.IdeaID)
	defer cancel()

	if err := a.ArchiveMemo(c.IdeaID, gone.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-events:
	case <-time.After(timeout):
		t.Error("no event")
	}
	if u, _ := a.Unread(c.IdeaID); u[gone.ID] != (store.Change{}) {
		t.Errorf("archived memo still unread: %v", u[gone.ID])
	}
	if ids, err := a.Looks(c.IdeaID); err != nil || len(ids) > 0 {
		t.Errorf("after archiving: Looks = %v, %v; want none", ids, err)
	}
	if err := a.ArchiveMemo(c.IdeaID, "00000000"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown memo: %v", err)
	}

	// The tools leave it out unless asked for archived memos.
	_, memos, err := a.GetIdea(c, false)
	if err != nil || fmt.Sprint(memoIDs(memos)) != fmt.Sprint([]string{root.ID}) {
		t.Errorf("GetIdea = %v, %v; want only root", memoIDs(memos), err)
	}
	if _, memos, _ = a.GetIdea(c, true); len(memos) != 2 {
		t.Errorf("GetIdea(archived) = %v; want both", memoIDs(memos))
	}
	if memos, _ = a.SearchMemos(c, "house", false); fmt.Sprint(memoIDs(memos)) != fmt.Sprint([]string{root.ID}) {
		t.Errorf("SearchMemos = %v; want only root", memoIDs(memos))
	}
	if memos, _ = a.SearchMemos(c, "house", true); len(memos) != 2 {
		t.Errorf("SearchMemos(archived) = %v; want both", memoIDs(memos))
	}
	if m, err := a.GetMemo(c, gone.ID); err != nil || !m.Archived() {
		t.Errorf("GetMemo = %+v, %v; want the archived memo", m, err)
	}

	// Nobody changes it.
	text := "new"
	gone, _ = a.GetMemo(c, gone.ID)
	refusals := map[string]error{}
	_, refusals["update"] = a.UpdateMemo(c, gone.ID, gone.Version, nil, &text, MemoReport{Minor: true})
	refusals["link"] = a.LinkMemos(c, root.ID, gone.ID)
	_, refusals["create linked"] = a.CreateMemo(c, "new", "", []string{gone.ID}, MemoReport{Minor: true})
	_, refusals["spawn"] = a.SpawnAgent(c, Spawn{Task: "t", Note: "p", MemoID: gone.ID})
	refusals["input"] = a.Input(c.IdeaID, gone.ID, "", "hello", nil)
	refusals["move"] = a.MoveMemo(c.IdeaID, gone.ID, store.Position{X: 5, Y: 5})
	for what, err := range refusals {
		if !errors.Is(err, store.ErrArchived) {
			t.Errorf("%s: err = %v; want ErrArchived", what, err)
		} else if what != "move" && !strings.Contains(err.Error(), "archived") {
			t.Errorf("%s: err = %v", what, err)
		}
	}
	if _, memos, _ = a.GetIdea(c, true); len(memos) != 2 {
		t.Errorf("a memo was created: %v", memoIDs(memos))
	}
}

const archivedNote = "[note from the app: archived memos]"

// The control agent is told which memos the user archived with its next
// prompt, once; subagents are not told.
func TestControlAgentToldOfArchivedMemos(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	if strings.Contains(ctl.prompt, archivedNote) {
		t.Errorf("first prompt mentions archived memos: %q", ctl.prompt)
	}
	c := ctl.caller(t, a)
	b, _ := a.CreateMemo(c, "Balcony", "", nil, MemoReport{Minor: true})
	g, _ := a.CreateMemo(c, "Garage", "", nil, MemoReport{Minor: true})
	keep, _ := a.CreateMemo(c, "Kitchen", "", nil, MemoReport{Minor: true})
	// Archived during the turn: told with the next prompt.
	if err := a.ArchiveMemo(idea.ID, g.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.ArchiveMemo(idea.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	waitStatus(t, a, idea.ID, c.AgentID, store.StatusIdle)

	if err := a.Input(idea.ID, keep.ID, "", "more", nil); err != nil {
		t.Fatal(err)
	}
	ctl = f.next(t)
	want := fmt.Sprintf("The user archived these memos since your last message: %s \"Garage\", %s \"Balcony\".", g.ID, b.ID)
	if !strings.Contains(ctl.prompt, archivedNote) || !strings.Contains(ctl.prompt, want) ||
		!strings.Contains(ctl.prompt, "archived: true") || strings.Contains(ctl.prompt, keep.ID+" \"Kitchen\".") {
		t.Errorf("prompt = %q; want it to contain %q", ctl.prompt, want)
	}
	if !strings.HasPrefix(anonInputs(ctl.prompt), "[input ID on memo") {
		t.Errorf("the note is not after the message: %q", ctl.prompt)
	}
	if _, err := a.SpawnAgent(c, Spawn{Task: "t", Note: "do it"}); err != nil {
		t.Fatal(err)
	}
	ctl.answer("spawned")

	sub := f.next(t)
	if sub.prompt != "do it" {
		t.Errorf("subagent prompt = %q", sub.prompt)
	}
	sub.answer("done")
	ctl = f.next(t)
	if strings.Contains(ctl.prompt, archivedNote) {
		t.Errorf("told again: %q", ctl.prompt)
	}
	ctl.answer("ok")
}

// A successor is not told again what its predecessor heard, but is told about
// memos archived while no control agent was running.
func TestSuccessorToldOfArchivedMemos(t *testing.T) {
	a, f := newApp(t, Options{RotateAt: 100})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	b, _ := a.CreateMemo(c, "Balcony", "", nil, MemoReport{Minor: true})
	g, _ := a.CreateMemo(c, "Garage", "", nil, MemoReport{Minor: true})
	if err := a.ArchiveMemo(idea.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	waitStatus(t, a, idea.ID, c.AgentID, store.StatusIdle)
	if err := a.Input(idea.ID, "", "", "go on", nil); err != nil {
		t.Fatal(err)
	}
	ctl = f.next(t)
	if !strings.Contains(ctl.prompt, b.ID) {
		t.Errorf("not told about %s: %q", b.ID, ctl.prompt)
	}
	ctl.reply <- reply{answer: "ok", usage: usage(150)}

	ctl = f.next(t)
	if !strings.HasPrefix(ctl.prompt, "[hand over]") {
		t.Fatalf("expected finish work, got %q", ctl.prompt)
	}
	if err := a.ArchiveMemo(idea.ID, g.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.FinishWork(c, "summary"); err != nil {
		t.Fatal(err)
	}
	ctl.answer("Done.")
	if err := a.Input(idea.ID, "", "", "next", nil); err != nil {
		t.Fatal(err)
	}
	next := f.next(t)
	if !next.isNew || !strings.Contains(next.prompt, g.ID+` "Garage"`) || strings.Contains(next.prompt, b.ID) {
		t.Errorf("successor prompt = %q; want only %s", next.prompt, g.ID)
	}
	next.answer("ok")
}

// The control agent archives memos with ArchiveMemos: all or nothing on
// unknown IDs, already archived ones are reported, and it is recorded as the
// one who archived them.
func TestArchiveMemos(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	defer ctl.answer("ok")
	c := ctl.caller(t, a)
	root, _ := a.CreateMemo(c, "root", "", nil, MemoReport{Minor: true})
	x, _ := a.CreateMemo(c, "x", "", []string{root.ID}, MemoReport{Minor: true})
	y, _ := a.CreateMemo(c, "y", "", nil, MemoReport{Minor: true})
	old, _ := a.CreateMemo(c, "old", "", nil, MemoReport{Minor: true})
	if err := a.ArchiveMemo(idea.ID, old.ID); err != nil {
		t.Fatal(err)
	}

	if _, _, err := a.ArchiveMemos(c, nil); err == nil {
		t.Error("no IDs: no error")
	}
	if _, _, err := a.ArchiveMemos(c, []string{x.ID, "00000000"}); !errors.Is(err, store.ErrNotFound) || !strings.Contains(err.Error(), "Nothing was archived") {
		t.Errorf("unknown ID: err = %v; want ErrNotFound, nothing archived", err)
	}
	if m, _ := a.GetMemo(c, x.ID); m.Archived() {
		t.Error("x archived despite the unknown ID")
	}

	events, cancel := a.Subscribe(idea.ID)
	defer cancel()
	archived, already, err := a.ArchiveMemos(c, []string{x.ID, old.ID, y.ID, x.ID})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(archived) != fmt.Sprint([]string{x.ID, y.ID}) || fmt.Sprint(already) != fmt.Sprint([]string{old.ID}) {
		t.Errorf("ArchiveMemos = %v, %v; want [x y], [old]", archived, already)
	}
	select {
	case <-events:
	case <-time.After(timeout):
		t.Error("no event")
	}
	for id, by := range map[string]string{x.ID: c.AgentID, y.ID: c.AgentID, old.ID: store.ArchivedByUser} {
		if m, _ := a.GetMemo(c, id); !m.Archived() || m.ArchivedBy != by {
			t.Errorf("memo %s: archived %v by %q; want by %q", id, m.Archived(), m.ArchivedBy, by)
		}
	}
	if r, _ := a.GetMemo(c, root.ID); !slices.Equal(r.Links, []store.Link{{ID: x.ID, Archived: true}}) {
		t.Errorf("root links = %v; want x archived", r.Links)
	}
	if u, _ := a.Unread(idea.ID); u[x.ID] != (store.Change{}) || u[y.ID] != (store.Change{}) {
		t.Errorf("archived memos still unread: %v", u)
	}
}

// The control agent is not told about the memos it archived itself, but
// still about those the user archived around the same time.
func TestControlAgentNotToldOfOwnArchiving(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	mine, _ := a.CreateMemo(c, "Mine", "", nil, MemoReport{Minor: true})
	users, _ := a.CreateMemo(c, "Users", "", nil, MemoReport{Minor: true})
	mine2, _ := a.CreateMemo(c, "Mine too", "", nil, MemoReport{Minor: true})
	keep, _ := a.CreateMemo(c, "Kitchen", "", nil, MemoReport{Minor: true})
	if _, _, err := a.ArchiveMemos(c, []string{mine.ID}); err != nil {
		t.Fatal(err)
	}
	if err := a.ArchiveMemo(idea.ID, users.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.ArchiveMemos(c, []string{mine2.ID}); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	waitStatus(t, a, idea.ID, c.AgentID, store.StatusIdle)

	if err := a.Input(idea.ID, keep.ID, "", "more", nil); err != nil {
		t.Fatal(err)
	}
	ctl = f.next(t)
	want := fmt.Sprintf("The user archived these memos since your last message: %s \"Users\".", users.ID)
	if !strings.Contains(ctl.prompt, want) || strings.Contains(ctl.prompt, mine.ID) || strings.Contains(ctl.prompt, mine2.ID) {
		t.Errorf("prompt = %q; want only %s in the note", ctl.prompt, users.ID)
	}
	ctl.answer("ok")
	waitStatus(t, a, idea.ID, c.AgentID, store.StatusIdle)

	// Only its own since: no note.
	if err := a.Input(idea.ID, keep.ID, "", "again", nil); err != nil {
		t.Fatal(err)
	}
	ctl = f.next(t)
	if strings.Contains(ctl.prompt, archivedNote) {
		t.Errorf("told again: %q", ctl.prompt)
	}
	ctl.answer("ok")
}

// An unarchived memo is placed anew under the memo it links to, and the
// control agent is told with its next prompt.
func TestUnarchiveMemo(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	root, _ := a.CreateMemo(c, "Root", "", nil, MemoReport{Minor: true})
	child, _ := a.CreateMemo(c, "Child", "", []string{root.ID}, MemoReport{Minor: true})
	if err := a.ArchiveMemo(idea.ID, child.ID); err != nil {
		t.Fatal(err)
	}
	// The root moves away from the child's old place.
	l, _ := a.Layout(idea.ID)
	old := l[child.ID]
	if err := a.MoveMemo(idea.ID, root.ID, store.Position{X: 1000, Y: 0}); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	waitStatus(t, a, idea.ID, c.AgentID, store.StatusIdle)

	events, cancel := a.Subscribe(idea.ID)
	defer cancel()
	if err := a.UnarchiveMemo(idea.ID, child.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-events:
	case <-time.After(timeout):
		t.Error("no event")
	}
	l, _ = a.Layout(idea.ID)
	r, ch := l[root.ID], l[child.ID]
	if want := (store.Frame{X: r.X + layout.CardWidth + layout.ColumnGap, Y: r.Y}); ch != want || ch == old {
		t.Errorf("child at %+v, root at %+v (child was at %+v); want it beside root, at %+v", ch, r, old, want)
	}
	if _, memos, _ := a.GetIdea(c, false); len(memos) != 2 {
		t.Errorf("GetIdea = %v; want both", memoIDs(memos))
	}
	if err := a.UnarchiveMemo(idea.ID, child.ID); err != nil {
		t.Errorf("unarchive again: %v", err)
	}

	if err := a.Input(idea.ID, root.ID, "", "more", nil); err != nil {
		t.Fatal(err)
	}
	ctl = f.next(t)
	want := fmt.Sprintf("The user restored these memos from the archive since your last message: %s \"Child\".", child.ID)
	if !strings.Contains(ctl.prompt, want) {
		t.Errorf("prompt = %q; want it to contain %q", ctl.prompt, want)
	}
	if strings.Contains(ctl.prompt, archivedNote) {
		t.Errorf("told of an archiving that was undone before it was told: %q", ctl.prompt)
	}
	ctl.answer("ok")
}
