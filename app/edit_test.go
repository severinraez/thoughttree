package app

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// A subagent changes parts of a memo by replacing text. It needs no version,
// so input from the user in between does not get in the way; replacements
// that do not fit change nothing.
func TestEditMemo(t *testing.T) {
	a, f := newApp(t, Options{})
	c, sub, sc := startSubagent(t, a, f)
	defer func() { sub.answer("done"); f.next(t).answer("ok") }()
	report := MemoReport{Minor: true, Status: store.MemoAnswer, Summary: "s"}
	m, err := a.CreateMemo(sc, "Parts", "# Parts\n\n- door\n- window\n- door frame\n", nil, report)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Input(c.IdeaID, m.ID, "", "add a balcony", nil); err != nil {
		t.Fatal(err)
	}

	edits := []Replacement{{Old: "- window\n", New: "- window\n- balcony\n"}, {Old: "", New: "Done."}}
	got, err := a.EditMemo(sc, m.ID, nil, edits, report)
	if err != nil {
		t.Fatal(err)
	}
	want := "# Parts\n\n- door\n- window\n- balcony\n- door frame\n\nDone."
	if got.Content != want || got.Title != "Parts" {
		t.Errorf("after edit: %q, %q; want %q", got.Title, got.Content, want)
	}
	if got.ContentVersion != got.Version {
		t.Errorf("content version %d, version %d", got.ContentVersion, got.Version)
	}

	for name, e := range map[string]Replacement{
		"not found": {Old: "- garage", New: "x"},
		"ambiguous": {Old: "door", New: "gate"},
	} {
		// The first replacement fits, but nothing may be changed.
		_, err := a.EditMemo(sc, m.ID, nil, []Replacement{{Old: "Done.", New: "x"}, e}, report)
		if err == nil || !strings.Contains(err.Error(), "edit 2") {
			t.Errorf("%s: err = %v; want one about edit 2", name, err)
		}
	}
	if now := mustMemo(t, a, m.ID); now.Content != want || now.Version != got.Version {
		t.Errorf("refused edits changed the memo: %+v", now)
	}

	// Only the title, status and questions.
	title, questions := "Parts of the house", []string{"Which floor?", "Which roof?\n- flat\n- none"}
	got, err = a.EditMemo(sc, m.ID, &title, nil, MemoReport{Minor: true, Status: store.MemoWaitingForUser, Summary: "s", Questions: questions})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != title || got.Content != want || got.Status != store.MemoWaitingForUser || !slices.Equal(got.Questions, questions) {
		t.Errorf("after title edit: %+v", got)
	}
	// Questions are kept unless given; an empty list removes them.
	got, _ = a.EditMemo(sc, m.ID, nil, nil, report)
	if !slices.Equal(got.Questions, questions) || got.Status != store.MemoAnswer {
		t.Errorf("questions not kept: %+v", got)
	}
	if got, _ = a.EditMemo(sc, m.ID, nil, nil, MemoReport{Minor: true, Status: store.MemoAnswer, Summary: "s", Questions: []string{}}); len(got.Questions) > 0 {
		t.Errorf("questions not removed: %q", got.Questions)
	}

	// The app numbers the questions.
	if _, err := a.EditMemo(sc, m.ID, nil, nil, MemoReport{Minor: true, Status: store.MemoAnswer, Summary: "s", Questions: []string{"1. A?\n2. B?"}}); err == nil || !strings.Contains(err.Error(), `"1."`) {
		t.Errorf("numbered questions: err = %v", err)
	}

	// A report is still required.
	if _, err := a.EditMemo(sc, m.ID, nil, nil, MemoReport{Minor: true, Status: store.MemoAnswer}); err == nil {
		t.Error("edit without summary accepted")
	}
	// The control agent may not give an unknown status.
	if _, err := a.UpdateMemo(c, m.ID, got.Version, &title, nil, MemoReport{Minor: true, Status: "done"}); err == nil {
		t.Error("control agent's unknown status accepted")
	}
	if _, _, err := a.ArchiveMemos(c, []string{m.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.EditMemo(sc, m.ID, nil, nil, report); !errors.Is(err, store.ErrArchived) {
		t.Errorf("edit of archived memo: %v", err)
	}
}

func TestReplace(t *testing.T) {
	for _, tc := range []struct {
		content string
		edits   []Replacement
		want    string
	}{
		{"", []Replacement{{New: "first"}}, "first"},
		{"a\n\n\n", []Replacement{{New: "b"}}, "a\n\nb"},
		{"a b c", []Replacement{{Old: "b ", New: ""}}, "a c"},
		{"a b a", []Replacement{{Old: "a", New: "aa", All: true}, {Old: "b", New: "c", All: true}}, "aa c aa"},
		{"a b", []Replacement{{Old: "a", New: "x"}, {Old: "x b", New: "y"}}, "y"},
	} {
		if got, _, err := replace(tc.content, tc.edits); err != nil || got != tc.want {
			t.Errorf("replace(%q, %v) = %q, %v; want %q", tc.content, tc.edits, got, err, tc.want)
		}
	}
}
