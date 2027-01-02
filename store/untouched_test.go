package store

import (
	"slices"
	"testing"
)

// There is only ever one untouched idea; whatever the user does with it ends
// that.
func TestUntouchedIdea(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runners := IdeaRunners{Allowed: []string{"host", "vm"}, Default: "vm"}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, touch := range map[string]func(id string) error{
		"input":     func(id string) error { _, err := s.AddInput(id, "", Input{Text: "x"}); return err },
		"memo":      func(id string) error { _, err := s.CreateMemo(id, Memo{Title: "x"}); return err },
		"user memo": func(id string) error { _, err := s.CreateUserMemo(id); return err },
		"name":      func(id string) error { _, err := s.RenameIdea(id, UntitledIdea); return err },
		"title":     func(id string) error { _, err := s.TitleIdea(id, "x"); return err },
		"settings":  func(id string) error { return s.NoteSettingChange(id, SettingRunners) },
	} {
		idea, created, err := s.UntouchedIdea(runners)
		must(err)
		if !created || !idea.Untitled || idea.Title != UntitledIdea || !slices.Equal(idea.Runners.Allowed, runners.Allowed) || idea.Runners.Default != "vm" {
			t.Errorf("before %s: created %v, %+v", name, created, idea)
		}
		again, created, err := s.UntouchedIdea(runners)
		must(err)
		if created || again.ID != idea.ID {
			t.Errorf("before %s: a second untouched idea", name)
		}
		must(touch(idea.ID))
	}
}

func TestTitleIdea(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idea, _, err := s.UntouchedIdea(IdeaRunners{})
	if err != nil {
		t.Fatal(err)
	}
	for i, title := range []string{"First", "Second"} {
		if changed, err := s.TitleIdea(idea.ID, title); err != nil || changed != (i == 0) {
			t.Errorf("TitleIdea(%q) = %v, %v", title, changed, err)
		}
	}
	if got, _ := s.Idea(idea.ID); got.Title != "First" || got.Untitled {
		t.Errorf("idea = %+v", got)
	}
}
