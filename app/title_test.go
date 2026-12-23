package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

func TestRenameIdea(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, _ := newApp(t, Options{Store: st})
	idea, err := st.CreateIdea("Old")
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.CreateIdea("Other")
	if err != nil {
		t.Fatal(err)
	}
	// The pages of other ideas show the title too.
	events, cancel := a.Subscribe(other.ID)
	defer cancel()

	for _, tc := range []struct{ title, want string }{
		{"  A new\n name ", "A new name"},
		{"Not *Markdown*", "Not *Markdown*"},
		{strings.Repeat("ü", 80), strings.Repeat("ü", 80)},
		{strings.Repeat("ü", 81), strings.Repeat("ü", 79) + "…"},
	} {
		if err := a.RenameIdea(idea.ID, tc.title); err != nil {
			t.Fatal(err)
		}
		if got, _ := st.Idea(idea.ID); got.Title != tc.want {
			t.Errorf("RenameIdea(%q): title %q, want %q", tc.title, got.Title, tc.want)
		}
		select {
		case <-events:
		default:
			t.Errorf("RenameIdea(%q) did not notify the other idea's page", tc.title)
		}
	}

	if err := a.RenameIdea(idea.ID, " \n"); !errors.Is(err, store.ErrIdeaTitle) {
		t.Errorf("empty title: %v, want ErrIdeaTitle", err)
	}
	if err := a.RenameIdea("00000000", "x"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown idea: %v, want ErrNotFound", err)
	}
}
