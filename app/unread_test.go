package app

import (
	"errors"
	"maps"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// What an agent writes is unread until the user sees it. Links, the user's own
// input and updates that change nothing are not marked.
func TestUnread(t *testing.T) {
	a, f := newApp(t, Options{})
	if _, err := a.StartIdea("idea", nil); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	defer ctl.answer("ok")
	c := ctl.caller(t, a)
	check := func(when string, want store.Unread) {
		t.Helper()
		if got, err := a.Unread(c.IdeaID); err != nil || !maps.Equal(got, want) {
			t.Errorf("%s: unread = %v, %v; want %v", when, got, err, want)
		}
	}
	see := func(m store.Memo, version int) {
		t.Helper()
		if err := a.SeeMemo(c.IdeaID, m.ID, version); err != nil {
			t.Fatal(err)
		}
	}

	root, err := a.CreateMemo(c, "root", "text", nil, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	check("created", store.Unread{root.ID: {New: true, Version: 1, Time: root.Updated}})
	events, cancel := a.Subscribe(c.IdeaID)
	defer cancel()
	see(root, 1)
	check("seen", store.Unread{})
	select {
	case <-events:
	default:
		t.Error("no change published")
	}
	see(root, 1)
	select {
	case <-events:
		t.Error("change published though it was seen before")
	default:
	}

	// Creating a linked memo stores the link on the root too.
	child, err := a.CreateMemo(c, "child", "", []string{root.ID}, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	see(child, child.Version)
	if err := a.Input(c.IdeaID, root.ID, "", "more", nil); err != nil {
		t.Fatal(err)
	}
	same := "text"
	root, err = a.UpdateMemo(c, root.ID, 3, nil, &same, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	check("linked, written on and updated with the same text", store.Unread{})

	content := "more text"
	root, err = a.UpdateMemo(c, root.ID, root.Version, nil, &content, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	check("updated", store.Unread{root.ID: {Version: root.Version, Time: root.Updated}})
	if _, err := a.UpdateMemo(c, child.ID, 99, nil, &content, MemoReport{Minor: true}); !errors.Is(err, store.ErrConflict) {
		t.Errorf("update of an old version: %v", err)
	}
	see(root, root.Version-1)
	check("refused update, and an older version seen", store.Unread{root.ID: {Version: root.Version, Time: root.Updated}})
}
