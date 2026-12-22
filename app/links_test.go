package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

const linksNote = "[note from the app: links]"

// The user links and unlinks memos; the control agent is told the net changes
// with its next prompt, once.
func TestControlAgentToldOfLinks(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	r, _ := a.CreateMemo(c, "Roof", "", nil, MemoReport{Minor: true})
	w, _ := a.CreateMemo(c, "Walls", "", []string{r.ID}, MemoReport{Minor: true})
	g, _ := a.CreateMemo(c, "Garden", "", nil, MemoReport{Minor: true})
	p, _ := a.CreateMemo(c, "Pool", "", nil, MemoReport{Minor: true})

	events, cancel := a.Subscribe(idea.ID)
	defer cancel()
	if err := a.Link(idea.ID, g.ID, r.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-events:
	default:
		t.Error("no event for the link")
	}
	if err := a.Link(idea.ID, r.ID, g.ID); err != nil { // already linked
		t.Fatal(err)
	}
	if err := a.Unlink(idea.ID, r.ID, w.ID); err != nil {
		t.Fatal(err)
	}
	// Linked and undone: not told.
	if err := a.Link(idea.ID, p.ID, g.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.Unlink(idea.ID, g.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.Unlink(idea.ID, g.ID, p.ID); err != nil { // not linked
		t.Fatal(err)
	}
	if err := a.Link(idea.ID, g.ID, g.ID); err == nil {
		t.Error("linked a memo to itself")
	}
	if err := a.Link(idea.ID, g.ID, "00000000"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown memo: err = %v", err)
	}
	if mr, _ := a.st.Memo(idea.ID, r.ID); !slices.Equal(mr.LinkIDs(true), []string{g.ID}) {
		t.Errorf("roof links = %v; want only garden", mr.LinkIDs(true))
	}
	ctl.answer("ok")
	waitStatus(t, a, idea.ID, c.AgentID, store.StatusIdle)

	if err := a.Input(idea.ID, "", "", "more", nil); err != nil {
		t.Fatal(err)
	}
	ctl = f.next(t)
	wantLinked := fmt.Sprintf("The user linked these memos since your last message: %s \"Garden\" and %s \"Roof\".", g.ID, r.ID)
	wantUnlinked := fmt.Sprintf("The user removed the links between these memos since your last message: %s \"Roof\" and %s \"Walls\".", r.ID, w.ID)
	if !strings.Contains(ctl.prompt, linksNote) || !strings.Contains(ctl.prompt, wantLinked) ||
		!strings.Contains(ctl.prompt, wantUnlinked) || strings.Contains(ctl.prompt, "Pool") {
		t.Errorf("prompt = %q; want %q and %q", ctl.prompt, wantLinked, wantUnlinked)
	}
	if strings.Index(ctl.prompt, linksNote) < strings.Index(ctl.prompt, "more") {
		t.Errorf("the note is not after the message: %q", ctl.prompt)
	}
	ctl.answer("ok")
	waitStatus(t, a, idea.ID, c.AgentID, store.StatusIdle)

	if err := a.Input(idea.ID, "", "", "again", nil); err != nil {
		t.Fatal(err)
	}
	ctl = f.next(t)
	if strings.Contains(ctl.prompt, linksNote) {
		t.Errorf("told again: %q", ctl.prompt)
	}
	ctl.answer("ok")
}

// Links of an archived memo cannot be changed.
func TestLinkArchived(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	defer ctl.answer("ok")
	c := ctl.caller(t, a)
	x, _ := a.CreateMemo(c, "x", "", nil, MemoReport{Minor: true})
	y, _ := a.CreateMemo(c, "y", "", []string{x.ID}, MemoReport{Minor: true})
	z, _ := a.CreateMemo(c, "z", "", nil, MemoReport{Minor: true})
	if err := a.ArchiveMemo(idea.ID, y.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.Unlink(idea.ID, x.ID, y.ID); !errors.Is(err, store.ErrArchived) {
		t.Errorf("unlink: err = %v; want ErrArchived", err)
	}
	if err := a.Link(idea.ID, z.ID, y.ID); !errors.Is(err, store.ErrArchived) {
		t.Errorf("link: err = %v; want ErrArchived", err)
	}
}
