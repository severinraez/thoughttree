package app

import (
	"slices"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

func TestSetQuickReplies(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, _ := newApp(t, Options{Store: st})
	idea, err := st.CreateIdea("x")
	if err != nil {
		t.Fatal(err)
	}
	events, cancel := a.Subscribe(idea.ID)
	defer cancel()

	if err := a.SetQuickReplies([]string{" Build it ", "", "Go  on\t", "Build it"}); err != nil {
		t.Fatal(err)
	}
	if got, err := a.QuickReplies(); err != nil || !slices.Equal(got, []string{"Build it", "Go on"}) {
		t.Errorf("QuickReplies = %q, %v", got, err)
	}
	select {
	case <-events:
	default:
		t.Error("the idea's page was not notified")
	}
}
