package store

import (
	"errors"
	"slices"
	"testing"
)

func mustUserMemo(t *testing.T, s *Store, ideaID, title, content string) UserMemo {
	t.Helper()
	u, err := s.CreateUserMemo(ideaID)
	if err != nil {
		t.Fatal(err)
	}
	if u, err = s.SaveUserMemo(ideaID, u.ID, u.Version, title, content); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestUserMemo(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	u, err := s.CreateUserMemo(idea.ID)
	if err != nil || u.Version != 1 {
		t.Fatalf("CreateUserMemo = %+v, %v", u, err)
	}
	if u, err = s.SaveUserMemo(idea.ID, u.ID, 1, "Costs", "Text"); err != nil || u.Version != 2 {
		t.Fatalf("SaveUserMemo = %+v, %v", u, err)
	}
	if u, err = s.SaveUserMemo(idea.ID, u.ID, 2, "Costs", "Text"); err != nil || u.Version != 2 {
		t.Errorf("saving the same text: %+v, %v; want version 2", u, err)
	}
	if _, err := s.SaveUserMemo(idea.ID, u.ID, 1, "Old", "Old"); !errors.Is(err, ErrConflict) {
		t.Errorf("an old version: err = %v; want ErrConflict", err)
	}
	if got, err := s.UserMemo(idea.ID, u.ID); err != nil || got.Title != "Costs" || got.Content != "Text" {
		t.Errorf("UserMemo = %+v, %v", got, err)
	}

	for _, on := range []bool{true, true, false, false} {
		before, _ := s.UserMemo(idea.ID, u.ID)
		changed, err := s.SetUserMemoArchived(idea.ID, u.ID, on)
		if want := before.ArchivedAt.IsZero() == on; err != nil || changed != want {
			t.Errorf("SetUserMemoArchived(%v) = %v, %v; want %v", on, changed, err, want)
		}
		_, err = s.SaveUserMemo(idea.ID, u.ID, 2, "Costs", "Text")
		if errors.Is(err, ErrArchived) != on {
			t.Errorf("save with archived %v: err = %v", on, err)
		}
	}

	for _, id := range []string{"00000000", "../idea", ""} {
		if _, err := s.UserMemo(idea.ID, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("UserMemo(%q): err = %v; want ErrNotFound", id, err)
		}
	}
	if _, err := s.CreateUserMemo("00000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a missing idea: err = %v; want ErrNotFound", err)
	}
}

// Only CanvasMemos has user memos and their links. The memos that agents get
// have no trace of them.
func TestUserMemosApart(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	m := mustMemo(t, s, idea.ID, Memo{Title: "Roof"})
	u := mustUserMemo(t, s, idea.ID, "", "Mine")
	v := mustUserMemo(t, s, idea.ID, "Second", "")

	link := func(a, b string, on, changed bool) {
		t.Helper()
		if got, err := s.LinkUserMemo(idea.ID, a, b, on); err != nil || got != changed {
			t.Errorf("LinkUserMemo(%v) = %v, %v; want %v", on, got, err, changed)
		}
	}
	link(m.ID, u.ID, true, true)
	link(u.ID, m.ID, true, false)
	link(u.ID, v.ID, true, true)
	link(v.ID, u.ID, true, false)
	other := mustMemo(t, s, idea.ID, Memo{Title: "Walls"})
	if _, err := s.LinkUserMemo(idea.ID, m.ID, other.ID, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("link two memos of agents: err = %v; want ErrNotFound", err)
	}
	if _, err := s.LinkUserMemo(idea.ID, u.ID, "00000000", true); !errors.Is(err, ErrNotFound) {
		t.Errorf("link a missing memo: err = %v; want ErrNotFound", err)
	}

	canvas := func() map[string]Memo {
		t.Helper()
		memos, err := s.CanvasMemos(idea.ID)
		if err != nil {
			t.Fatal(err)
		}
		all := map[string]Memo{}
		for _, c := range memos {
			all[c.ID] = c
		}
		return all
	}
	ids := func(m Memo) []string {
		var ids []string
		for _, l := range m.Links {
			ids = append(ids, l.ID)
		}
		slices.Sort(ids)
		return ids
	}
	sorted := func(ids ...string) []string { slices.Sort(ids); return ids }
	all := canvas()
	if len(all) != 4 || !all[u.ID].User || all[m.ID].User || all[u.ID].Title != NoTitle || all[u.ID].Content != "Mine" {
		t.Errorf("CanvasMemos = %+v", all)
	}
	if got := ids(all[u.ID]); !slices.Equal(got, sorted(m.ID, v.ID)) {
		t.Errorf("links of the user memo: %v", got)
	}
	if got := ids(all[m.ID]); !slices.Equal(got, []string{u.ID}) {
		t.Errorf("links of the agent's memo on the canvas: %v", got)
	}

	memos, err := s.Memos(idea.ID)
	if err != nil || len(memos) != 2 {
		t.Fatalf("Memos = %+v, %v; want the two of agents", memos, err)
	}
	for _, got := range memos {
		if got.User || len(got.Links) > 0 {
			t.Errorf("Memos has %+v", got)
		}
	}
	if got, err := s.Memo(idea.ID, m.ID); err != nil || got.Version != m.Version || len(got.Links) > 0 {
		t.Errorf("Memo = %+v, %v; want it unchanged", got, err)
	}
	if _, err := s.Memo(idea.ID, u.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Memo with the ID of a user memo: err = %v; want ErrNotFound", err)
	}

	// Archiving either end hides the link, for as long as it lasts.
	if _, err := s.SetUserMemoArchived(idea.ID, u.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := canvas()[m.ID].Links; len(got) != 1 || !got[0].Archived {
		t.Errorf("links while archived: %+v", got)
	}
	if _, err := s.LinkUserMemo(idea.ID, u.ID, m.ID, false); !errors.Is(err, ErrArchived) {
		t.Errorf("unlink an archived memo: err = %v; want ErrArchived", err)
	}
	if _, err := s.SetUserMemoArchived(idea.ID, u.ID, false); err != nil {
		t.Fatal(err)
	}
	link(v.ID, u.ID, false, true) // the link is stored on u
	link(m.ID, u.ID, false, true)
	link(m.ID, u.ID, false, false)
	if got := canvas()[u.ID].Links; len(got) > 0 {
		t.Errorf("links after unlinking: %+v", got)
	}
}

// Places and the user's marks work for user memos as for others.
func TestUserMemoMarks(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	u := mustUserMemo(t, s, idea.ID, "Mine", "some words")
	if _, err := s.SetLook(idea.ID, u.ID, true); err != nil {
		t.Errorf("SetLook: %v", err)
	}
	if _, err := s.ChangeHighlights(idea.ID, u.ID, &Highlight{Text: "words"}, nil); err != nil {
		t.Errorf("ChangeHighlights: %v", err)
	}
	if got, err := s.UserMemo(idea.ID, u.ID); err != nil || got.Version != u.Version {
		t.Errorf("a mark changed the memo to %+v, %v", got, err)
	}
}
