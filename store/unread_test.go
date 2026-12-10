package store

import (
	"errors"
	"maps"
	"testing"
)

func TestUnread(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	a := mustMemo(t, s, idea.ID, Memo{Title: "a"})
	b := mustMemo(t, s, idea.ID, Memo{Title: "b"})
	check := func(when string, want Unread) {
		t.Helper()
		if got, err := s.Unread(idea.ID); err != nil || got == nil || !maps.Equal(got, want) {
			t.Errorf("%s: Unread = %v, %v; want %v", when, got, err, want)
		}
	}
	mark := func(m Memo, isNew bool) {
		t.Helper()
		if err := s.MarkUnread(idea.ID, m, isNew); err != nil {
			t.Fatal(err)
		}
	}
	seen := func(m Memo, version int, want bool) {
		t.Helper()
		if got, err := s.MarkSeen(idea.ID, m.ID, version); err != nil || got != want {
			t.Errorf("MarkSeen(%s, %d) = %v, %v; want %v", m.Title, version, got, err, want)
		}
	}
	update := func(m Memo) Memo {
		t.Helper()
		m, err := s.UpdateMemo(idea.ID, m)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}

	check("no record", Unread{})
	seen(a, 1, false)

	mark(a, true)
	a1 := a
	a = update(a)
	mark(a, false)
	b = update(b)
	mark(b, false)
	check("marked", Unread{a.ID: {New: true, Version: 2, Time: a.Updated}, b.ID: {Version: 2, Time: b.Updated}})

	seen(a, a1.Version, false) // the page still showed the version before
	seen(a, a.Version, true)
	seen(a, a.Version, false)
	check("a seen", Unread{b.ID: {Version: 2, Time: b.Updated}})

	// Not new any more. Inputs raise the version without being a change.
	a = update(a)
	mark(a, false)
	if _, err := s.AddInput(idea.ID, b.ID, Input{Text: "hm"}); err != nil {
		t.Fatal(err)
	}
	seen(b, 3, true)
	check("b seen", Unread{a.ID: {Version: 3, Time: a.Updated}})
	if m, err := s.Memo(idea.ID, a.ID); err != nil || m.Version != 3 {
		t.Errorf("marking changed the memo to %+v, %v", m, err)
	}

	if _, err := s.MarkSeen(idea.ID, "00000000", 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("see a missing memo: err = %v; want ErrNotFound", err)
	}
	if err := s.MarkUnread(idea.ID, Memo{ID: "00000000"}, false); !errors.Is(err, ErrNotFound) {
		t.Errorf("mark a missing memo: err = %v; want ErrNotFound", err)
	}
	if _, err := s.Unread("00000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unread of a missing idea: err = %v; want ErrNotFound", err)
	}
}
