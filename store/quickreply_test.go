package store

import (
	"slices"
	"testing"
)

func TestQuickReplies(t *testing.T) {
	s := openTest(t)
	want := func(want ...string) {
		t.Helper()
		if got, err := s.QuickReplies(); err != nil || !slices.Equal(got, want) {
			t.Errorf("QuickReplies = %q, %v; want %q", got, err, want)
		}
	}
	set := func(changed bool, replies ...string) {
		t.Helper()
		if got, err := s.SetQuickReplies(replies); err != nil || got != changed {
			t.Errorf("SetQuickReplies(%q) = %v, %v; want %v", replies, got, err, changed)
		}
		want(replies...)
	}
	want(DefaultQuickReplies...)
	set(true, "b", "a")
	set(false, "b", "a")
	set(true) // none: the default does not come back
	set(false)

	// The file in the ideas directory is not taken for an idea.
	if ideas, err := s.Ideas(); err != nil || len(ideas) != 0 {
		t.Errorf("Ideas = %v, %v; want none", ideas, err)
	}
}
