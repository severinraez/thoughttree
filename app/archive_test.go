package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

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
	root, err := a.CreateMemo(c, "root", "house", nil)
	if err != nil {
		t.Fatal(err)
	}
	gone, err := a.CreateMemo(c, "gone", "house too", []string{root.ID})
	if err != nil {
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
	_, refusals["update"] = a.UpdateMemo(c, gone.ID, gone.Version, nil, &text)
	refusals["link"] = a.LinkMemos(c, root.ID, gone.ID)
	_, refusals["create linked"] = a.CreateMemo(c, "new", "", []string{gone.ID})
	_, refusals["spawn"] = a.SpawnAgent(c, Spawn{Task: "t", Prompt: "p", MemoID: gone.ID})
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
	b, _ := a.CreateMemo(c, "Balcony", "", nil)
	g, _ := a.CreateMemo(c, "Garage", "", nil)
	keep, _ := a.CreateMemo(c, "Kitchen", "", nil)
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
	if !strings.HasPrefix(ctl.prompt, "[input on memo") {
		t.Errorf("the note is not after the message: %q", ctl.prompt)
	}
	if _, err := a.SpawnAgent(c, Spawn{Task: "t", Prompt: "do it"}); err != nil {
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
	b, _ := a.CreateMemo(c, "Balcony", "", nil)
	g, _ := a.CreateMemo(c, "Garage", "", nil)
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
	if ctl.prompt != finishWorkPrompt {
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
