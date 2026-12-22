package store

import (
	"errors"
	"slices"
	"testing"
)

func TestBookmarks(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	a := mustMemo(t, s, idea.ID, Memo{Title: "a"})
	b := mustMemo(t, s, idea.ID, Memo{Title: "b"})
	set := func(m Memo, on, changed bool, want ...string) {
		t.Helper()
		if got, err := s.SetBookmark(idea.ID, m.ID, on); err != nil || got != changed {
			t.Errorf("SetBookmark(%s, %v) = %v, %v; want %v", m.Title, on, got, err, changed)
		}
		if got, err := s.Bookmarks(idea.ID); err != nil || !slices.Equal(got, want) {
			t.Errorf("Bookmarks = %v, %v; want %v", got, err, want)
		}
	}
	set(a, false, false)
	set(b, true, true, b.ID)
	set(a, true, true, b.ID, a.ID) // in the order they were bookmarked
	set(a, true, false, b.ID, a.ID)
	set(b, false, true, a.ID)
	if m, err := s.Memo(idea.ID, a.ID); err != nil || m.Version != a.Version {
		t.Errorf("a bookmark changed the memo to %+v, %v", m, err)
	}

	if _, err := s.ArchiveMemo(idea.ID, a.ID, ArchivedByUser); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetBookmark(idea.ID, a.ID, false); !errors.Is(err, ErrArchived) {
		t.Errorf("change an archived memo: err = %v; want ErrArchived", err)
	}
	if got, err := s.Bookmarks(idea.ID); err != nil || !slices.Equal(got, []string{a.ID}) {
		t.Errorf("after archiving: Bookmarks = %v, %v", got, err)
	}
	if _, err := s.SetBookmark(idea.ID, "00000000", true); !errors.Is(err, ErrNotFound) {
		t.Errorf("a missing memo: err = %v; want ErrNotFound", err)
	}
	if _, err := s.Bookmarks("00000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a missing idea: err = %v; want ErrNotFound", err)
	}
}
