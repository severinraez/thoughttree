package store

import (
	"errors"
	"slices"
	"testing"
)

func TestHighlights(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	a := mustMemo(t, s, idea.ID, Memo{Title: "a", Content: "one two three"})
	texts := func() []string {
		t.Helper()
		all, err := s.Highlights(idea.ID)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, h := range all[a.ID] {
			got = append(got, h.Text)
		}
		return got
	}
	change := func(add *Highlight, remove []string, changed bool, want ...string) {
		t.Helper()
		if got, err := s.ChangeHighlights(idea.ID, a.ID, add, remove); err != nil || got != changed {
			t.Errorf("ChangeHighlights(%v, %q) = %v, %v; want %v", add, remove, got, err, changed)
		}
		if got := texts(); !slices.Equal(got, want) {
			t.Errorf("highlights %q; want %q", got, want)
		}
	}
	change(nil, []string{"00000000"}, false)
	change(&Highlight{Text: "one", After: " two"}, nil, true, "one")
	change(&Highlight{Text: "three"}, nil, true, "one", "three")
	all, err := s.Highlights(idea.ID)
	if err != nil {
		t.Fatal(err)
	}
	one := all[a.ID][0]
	if one.ID == "" || one.Time.IsZero() || one.After != " two" {
		t.Errorf("stored %+v", one)
	}
	change(&Highlight{Text: "one two"}, []string{one.ID}, true, "three", "one two") // takes its place

	if m, err := s.Memo(idea.ID, a.ID); err != nil || m.Version != a.Version {
		t.Errorf("a highlight changed the memo to %+v, %v", m, err)
	}
	if _, err := s.ChangeHighlights(idea.ID, a.ID, &Highlight{Text: " "}, nil); !errors.Is(err, ErrHighlight) {
		t.Errorf("without text: err = %v; want ErrHighlight", err)
	}
	if _, err := s.ChangeHighlights(idea.ID, "00000000", &Highlight{Text: "x"}, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("a missing memo: err = %v; want ErrNotFound", err)
	}
	if _, err := s.Highlights("00000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a missing idea: err = %v; want ErrNotFound", err)
	}
	if _, err := s.ArchiveMemo(idea.ID, a.ID, ArchivedByUser); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeHighlights(idea.ID, a.ID, &Highlight{Text: "x"}, nil); !errors.Is(err, ErrArchived) {
		t.Errorf("an archived memo: err = %v; want ErrArchived", err)
	}
	if got := texts(); len(got) != 2 {
		t.Errorf("after archiving: highlights %q; want both", got)
	}
}
