package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "ideas"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func mustIdea(t *testing.T, s *Store, title string) Idea {
	t.Helper()
	idea, err := s.CreateIdea(title)
	if err != nil {
		t.Fatal(err)
	}
	return idea
}

func mustMemo(t *testing.T, s *Store, ideaID string, m Memo) Memo {
	t.Helper()
	m, err := s.CreateMemo(ideaID, m)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestOpenCreatesDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("dir not created: %v", err)
	}
}

func TestIdeas(t *testing.T) {
	s := openTest(t)
	ideas, err := s.Ideas()
	if err != nil || len(ideas) != 0 {
		t.Fatalf("Ideas() = %v, %v; want empty", ideas, err)
	}
	a := mustIdea(t, s, "first")
	b := mustIdea(t, s, "second")
	if !validID(a.ID) || a.Created.IsZero() {
		t.Errorf("CreateIdea = %+v", a)
	}
	got, err := s.Idea(a.ID)
	if err != nil || got.Title != "first" || !got.Created.Equal(a.Created) {
		t.Errorf("Idea(%s) = %+v, %v", a.ID, got, err)
	}
	// Stray entries in the directory are ignored.
	os.WriteFile(filepath.Join(s.dir, "README"), []byte("x"), 0o644)
	os.Mkdir(filepath.Join(s.dir, "0000ffff"), 0o755)

	ideas, err = s.Ideas()
	if err != nil {
		t.Fatal(err)
	}
	if len(ideas) != 2 || ideas[0].ID != a.ID || ideas[1].ID != b.ID {
		t.Errorf("Ideas() = %+v; want %s, %s", ideas, a.ID, b.ID)
	}
	for _, sub := range []string{"memos", "agents"} {
		if _, err := os.Stat(filepath.Join(s.dir, a.ID, sub)); err != nil {
			t.Errorf("missing %s dir: %v", sub, err)
		}
	}
}

func TestSortTiesByID(t *testing.T) {
	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ideas := []Idea{
		{ID: "bbbbbbbb", Created: ts},
		{ID: "cccccccc", Created: ts.Add(-time.Second)},
		{ID: "aaaaaaaa", Created: ts},
	}
	sortOldestFirst(ideas, func(i Idea) (time.Time, string) { return i.Created, i.ID })
	var ids []string
	for _, i := range ideas {
		ids = append(ids, i.ID)
	}
	if want := []string{"cccccccc", "aaaaaaaa", "bbbbbbbb"}; !slices.Equal(ids, want) {
		t.Errorf("got %v, want %v", ids, want)
	}
}

func TestNotFoundAndInvalid(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	memo := mustMemo(t, s, idea.ID, Memo{Title: "m"})
	const missing = "deadbeef"
	tests := []struct {
		name string
		call func() error
	}{
		{"idea missing", func() error { _, err := s.Idea(missing); return err }},
		{"idea traversal", func() error { _, err := s.Idea("../../etc"); return err }},
		{"idea uppercase", func() error { _, err := s.Idea("DEADBEEF"); return err }},
		{"idea empty", func() error { _, err := s.Idea(""); return err }},
		{"memos of missing idea", func() error { _, err := s.Memos(missing); return err }},
		{"memo missing", func() error { _, err := s.Memo(idea.ID, missing); return err }},
		{"memo traversal", func() error { _, err := s.Memo(idea.ID, "../idea"); return err }},
		{"memo in missing idea", func() error { _, err := s.Memo(missing, memo.ID); return err }},
		{"create memo missing idea", func() error { _, err := s.CreateMemo(missing, Memo{}); return err }},
		{"update memo missing", func() error { _, err := s.UpdateMemo(idea.ID, Memo{ID: missing}); return err }},
		{"link missing", func() error { return s.LinkMemos(idea.ID, memo.ID, missing) }},
		{"input missing memo", func() error { _, err := s.AddInput(idea.ID, missing, Input{}); return err }},
		{"input missing idea", func() error { _, err := s.AddInput(missing, "", Input{}); return err }},
		{"search missing idea", func() error { _, err := s.SearchMemos(missing, ""); return err }},
		{"agents missing idea", func() error { _, err := s.Agents(missing); return err }},
		{"agent missing", func() error { _, err := s.Agent(idea.ID, missing); return err }},
		{"agent traversal", func() error { _, err := s.Agent(idea.ID, "../x"); return err }},
		{"save agent missing idea", func() error { _, err := s.SaveAgent(AgentRecord{IdeaID: missing}); return err }},
		{"save agent bad id", func() error { _, err := s.SaveAgent(AgentRecord{IdeaID: idea.ID, ID: "../../x"}); return err }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); !errors.Is(err, ErrNotFound) {
				t.Errorf("err = %v; want ErrNotFound", err)
			}
		})
	}
}

func TestMemos(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "house")
	a := mustMemo(t, s, idea.ID, Memo{Title: "Rooms", Content: "kitchen, bath"})
	b := mustMemo(t, s, idea.ID, Memo{Title: "Garden", Content: "trees"})
	if !validID(a.ID) || a.Created.IsZero() || !a.Updated.Equal(a.Created) {
		t.Errorf("CreateMemo = %+v", a)
	}
	got, err := s.Memo(idea.ID, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Rooms" || !got.Created.Equal(a.Created) {
		t.Errorf("Memo = %+v", got)
	}
	memos, err := s.Memos(idea.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(memos) != 2 || memos[0].ID != a.ID || memos[1].ID != b.ID {
		t.Errorf("Memos = %+v", memos)
	}

	// The file is pretty-printed JSON, and no temp files are left.
	data, err := os.ReadFile(filepath.Join(s.dir, idea.ID, "memos", a.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var m Memo
	if err := json.Unmarshal(data, &m); err != nil || m.ID != a.ID {
		t.Errorf("file = %s, %v", data, err)
	}
	if !json.Valid(data) || data[1] != '\n' {
		t.Errorf("not pretty-printed: %s", data)
	}
	entries, _ := os.ReadDir(filepath.Join(s.dir, idea.ID, "memos"))
	if len(entries) != 2 {
		t.Errorf("memos dir has %d entries; want 2", len(entries))
	}
}

func TestUpdateMemo(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	m := mustMemo(t, s, idea.ID, Memo{Title: "old", Content: "c"})
	if _, err := s.AddInput(idea.ID, m.ID, Input{Text: "more"}); err != nil {
		t.Fatal(err)
	}
	m, _ = s.Memo(idea.ID, m.ID)
	m.Title = "new"
	m.Created = time.Time{} // must be kept anyway
	if _, err := s.UpdateMemo(idea.ID, m); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Memo(idea.ID, m.ID)
	if got.Title != "new" || got.Content != "c" || len(got.Inputs) != 1 {
		t.Errorf("lost fields: %+v", got)
	}
	if got.Created.IsZero() || got.Updated.Before(got.Created) {
		t.Errorf("times: created %v updated %v", got.Created, got.Updated)
	}
}

func TestMemoVersionCountsChanges(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	a := mustMemo(t, s, idea.ID, Memo{Title: "a"})
	b := mustMemo(t, s, idea.ID, Memo{Title: "b"})

	steps := []struct {
		name         string
		do           func() error
		wantA, wantB int
	}{
		{"create", func() error { return nil }, 1, 1},
		{"update", func() error {
			m, err := s.UpdateMemo(idea.ID, a)
			if m.Version != 2 {
				t.Errorf("UpdateMemo returned version %d; want 2", m.Version)
			}
			return err
		}, 2, 1},
		{"link", func() error { return s.LinkMemos(idea.ID, a.ID, b.ID) }, 3, 2},
		{"link again", func() error { return s.LinkMemos(idea.ID, a.ID, b.ID) }, 3, 2},
		{"input", func() error { _, err := s.AddInput(idea.ID, b.ID, Input{Text: "hi"}); return err }, 3, 3},
	}
	for _, st := range steps {
		if err := st.do(); err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		gotA, _ := s.Memo(idea.ID, a.ID)
		gotB, _ := s.Memo(idea.ID, b.ID)
		if gotA.Version != st.wantA || gotB.Version != st.wantB {
			t.Errorf("after %s: versions %d, %d; want %d, %d", st.name, gotA.Version, gotB.Version, st.wantA, st.wantB)
		}
	}
}

// ContentVersion follows changes to title, content, status and questions,
// not those to links or inputs; an input records the version it made.
func TestContentVersion(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	a := mustMemo(t, s, idea.ID, Memo{Title: "a"})
	b := mustMemo(t, s, idea.ID, Memo{Title: "b"})
	if a.ContentVersion != 1 {
		t.Fatalf("new memo: content version %d", a.ContentVersion)
	}
	if err := s.LinkMemos(idea.ID, a.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	in, err := s.AddInput(idea.ID, a.ID, Input{Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	a, _ = s.Memo(idea.ID, a.ID)
	if a.Version != 3 || a.ContentVersion != 1 || in.Version != 3 || a.Inputs[0].Version != 3 {
		t.Fatalf("after link and input: version %d, content version %d, input version %d", a.Version, a.ContentVersion, in.Version)
	}
	if a, err = s.UpdateMemo(idea.ID, a); err != nil || a.ContentVersion != 1 {
		t.Fatalf("update that changes nothing: content version %d, %v", a.ContentVersion, err)
	}
	for _, change := range []func(*Memo){
		func(m *Memo) { m.Title = "A" },
		func(m *Memo) { m.Content = "text" },
		func(m *Memo) { m.Status = MemoAnswer },
		func(m *Memo) { m.Questions = []string{"Why?"} },
	} {
		change(&a)
		if a, err = s.UpdateMemo(idea.ID, a); err != nil || a.ContentVersion != a.Version {
			t.Errorf("after a change to %+v: content version %d, %v", a, a.ContentVersion, err)
		}
	}
}

func TestUpdateMemoRefusesOldVersion(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	stale := mustMemo(t, s, idea.ID, Memo{Title: "t", Content: "old"})
	if _, err := s.AddInput(idea.ID, stale.ID, Input{Text: "from the user"}); err != nil {
		t.Fatal(err)
	}

	stale.Content = "new"
	if _, err := s.UpdateMemo(idea.ID, stale); !errors.Is(err, ErrConflict) {
		t.Errorf("err = %v; want ErrConflict", err)
	}
	got, _ := s.Memo(idea.ID, stale.ID)
	if got.Content != "old" || len(got.Inputs) != 1 {
		t.Errorf("refused update changed the memo: %+v", got)
	}
}

func TestLinkMemos(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	a := mustMemo(t, s, idea.ID, Memo{Title: "a"})
	b := mustMemo(t, s, idea.ID, Memo{Title: "b"})
	c := mustMemo(t, s, idea.ID, Memo{Title: "c"})

	tests := []struct {
		name    string
		a, b    string
		wantErr bool
	}{
		{"link", a.ID, b.ID, false},
		{"again", a.ID, b.ID, false},
		{"reversed", b.ID, a.ID, false},
		{"another", a.ID, c.ID, false},
		{"self", a.ID, a.ID, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := s.LinkMemos(idea.ID, tt.a, tt.b)
			if (err != nil) != tt.wantErr {
				t.Errorf("err = %v; wantErr %v", err, tt.wantErr)
			}
		})
	}
	want := map[string][]Link{a.ID: {{ID: b.ID}, {ID: c.ID}}, b.ID: {{ID: a.ID}}, c.ID: {{ID: a.ID}}}
	for id, links := range want {
		m, _ := s.Memo(idea.ID, id)
		if !slices.Equal(m.Links, links) {
			t.Errorf("memo %s links = %v; want %v", id, m.Links, links)
		}
	}
}

func TestUnlinkMemos(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	a := mustMemo(t, s, idea.ID, Memo{Title: "a"})
	b := mustMemo(t, s, idea.ID, Memo{Title: "b"})
	c := mustMemo(t, s, idea.ID, Memo{Title: "c"})
	for _, other := range []string{b.ID, c.ID} {
		if err := s.LinkMemos(idea.ID, a.ID, other); err != nil {
			t.Fatal(err)
		}
	}
	before, _ := s.Memo(idea.ID, a.ID)

	if ok, err := s.UnlinkMemos(idea.ID, b.ID, a.ID); !ok || err != nil {
		t.Fatalf("UnlinkMemos = %v, %v; want true", ok, err)
	}
	ma, _ := s.Memo(idea.ID, a.ID)
	mb, _ := s.Memo(idea.ID, b.ID)
	if !slices.Equal(ma.Links, []Link{{ID: c.ID}}) || len(mb.Links) != 0 {
		t.Errorf("links = %v, %v; want only a-c", ma.Links, mb.Links)
	}
	if ma.Version != before.Version+1 {
		t.Errorf("version = %d; want %d", ma.Version, before.Version+1)
	}
	if ok, err := s.UnlinkMemos(idea.ID, a.ID, b.ID); ok || err != nil {
		t.Errorf("again: UnlinkMemos = %v, %v; want false", ok, err)
	}
	if _, err := s.ArchiveMemo(idea.ID, c.ID, ArchivedByUser); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UnlinkMemos(idea.ID, a.ID, c.ID); !errors.Is(err, ErrArchived) {
		t.Errorf("archived: err = %v; want ErrArchived", err)
	}
	if _, err := s.UnlinkMemos(idea.ID, a.ID, "00000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown: err = %v; want ErrNotFound", err)
	}
}

func TestLinkChanges(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	note := func(a, b string, linked bool) {
		t.Helper()
		if err := s.NoteLinkChange(idea.ID, a, b, linked); err != nil {
			t.Fatal(err)
		}
	}
	note("a", "b", true)
	note("c", "d", false)
	note("b", "a", true) // the same again: nothing new
	note("d", "c", true) // undoes the unlink
	note("e", "f", true)
	got, err := s.TakeLinkChanges(idea.ID)
	want := []LinkChange{{A: "a", B: "b", Linked: true}, {A: "e", B: "f", Linked: true}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("TakeLinkChanges = %v, %v; want %v", got, err, want)
	}
	if got, err := s.TakeLinkChanges(idea.ID); err != nil || got != nil {
		t.Errorf("again: TakeLinkChanges = %v, %v; want none", got, err)
	}
}

func TestLayout(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	a := mustMemo(t, s, idea.ID, Memo{Title: "a"})
	b := mustMemo(t, s, idea.ID, Memo{Title: "b"})
	if l, err := s.Layout(idea.ID); err != nil || l == nil || len(l) != 0 {
		t.Errorf("new idea: Layout = %#v, %v; want an empty, non-nil layout", l, err)
	}

	for _, p := range []struct {
		id  string
		pos Position
	}{{a.ID, Position{1, 2}}, {b.ID, Position{3, 4}}, {a.ID, Position{-5, 6}}} {
		if err := s.SetPosition(idea.ID, p.id, p.pos); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Layout(idea.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Layout{a.ID: {X: -5, Y: 6}, b.ID: {X: 3, Y: 4}}); !maps.Equal(got, want) {
		t.Errorf("Layout = %v; want %v", got, want)
	}

	// A memo keeps its position when it is resized, and its size when moved.
	if err := s.SetSize(idea.ID, a.ID, Size{500, 600}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPosition(idea.ID, a.ID, Position{7, 8}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSize(idea.ID, b.ID, Size{300, 200}); err != nil {
		t.Fatal(err)
	}
	want := Layout{a.ID: {X: 7, Y: 8, W: 500, H: 600}, b.ID: {X: 3, Y: 4, W: 300, H: 200}}
	if got, err := s.Layout(idea.ID); err != nil || !maps.Equal(got, want) {
		t.Errorf("after SetSize: Layout = %v, %v; want %v", got, err, want)
	}
	if m, _ := s.Memo(idea.ID, a.ID); m.Version != 1 {
		t.Errorf("moving and resizing a memo changed its version to %d", m.Version)
	}

	if err := s.SetPosition(idea.ID, "00000000", Position{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("position of a missing memo: err = %v; want ErrNotFound", err)
	}
	if err := s.SetSize(idea.ID, "00000000", Size{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("size of a missing memo: err = %v; want ErrNotFound", err)
	}
	if err := s.SetLayout(idea.ID, Layout{b.ID: {X: 7, Y: 8}}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Layout(idea.ID); err != nil || !maps.Equal(got, Layout{b.ID: {X: 7, Y: 8}}) {
		t.Errorf("after SetLayout: Layout = %v, %v", got, err)
	}
	if err := s.SetLayout("00000000", Layout{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("set layout of a missing idea: err = %v; want ErrNotFound", err)
	}
	if _, err := s.Layout("00000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("layout of a missing idea: err = %v; want ErrNotFound", err)
	}
}

// A layout file written before memos could be resized has only positions. It
// still loads, and memos that were not resized are stored the same way.
func TestLayoutWithoutSizes(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	m := mustMemo(t, s, idea.ID, Memo{Title: "a"})
	old := fmt.Sprintf("{\n  %q: {\n    \"x\": 1,\n    \"y\": 2\n  }\n}\n", m.ID)
	if err := os.WriteFile(s.layoutFile(idea.ID), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := s.Layout(idea.ID)
	if want := (Layout{m.ID: {X: 1, Y: 2}}); err != nil || !maps.Equal(l, want) {
		t.Errorf("Layout = %v, %v; want %v", l, err, want)
	}
	if err := s.SetLayout(idea.ID, l); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(s.layoutFile(idea.ID)); err != nil || string(got) != old {
		t.Errorf("stored again as %s, %v; want %s", got, err, old)
	}
}

func TestAddInput(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	m := mustMemo(t, s, idea.ID, Memo{Title: "m"})
	tests := []struct {
		name   string
		memoID string
		in     Input
	}{
		{"idea", "", Input{Text: "start"}},
		{"memo", m.ID, Input{Text: "why?", Target: "Balcony"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in, err := s.AddInput(idea.ID, tt.memoID, tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if !validID(in.ID) || in.Time.IsZero() || in.Text != tt.in.Text || in.Target != tt.in.Target {
				t.Errorf("AddInput = %+v", in)
			}
			var stored []Input
			if tt.memoID == "" {
				got, _ := s.Idea(idea.ID)
				stored = got.Inputs
			} else {
				got, _ := s.Memo(idea.ID, tt.memoID)
				stored = got.Inputs
			}
			if len(stored) != 1 || stored[0].ID != in.ID {
				t.Errorf("stored inputs = %+v", stored)
			}
		})
	}
}

func TestSearchMemos(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	a := mustMemo(t, s, idea.ID, Memo{Title: "Kitchen", Content: "an oven"})
	b := mustMemo(t, s, idea.ID, Memo{Title: "Bath", Content: "a kitchen sink? no, a basin"})
	c := mustMemo(t, s, idea.ID, Memo{Title: "Garden"})
	tests := []struct {
		query string
		want  []string
	}{
		{"kitchen", []string{a.ID, b.ID}},
		{"OVEN", []string{a.ID}},
		{"garden", []string{c.ID}},
		{"nothing", nil},
		{"", []string{a.ID, b.ID, c.ID}},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			memos, err := s.SearchMemos(idea.ID, tt.query)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, m := range memos {
				ids = append(ids, m.ID)
			}
			if !slices.Equal(ids, tt.want) {
				t.Errorf("got %v, want %v", ids, tt.want)
			}
		})
	}
}

func TestAgents(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	if _, err := s.SaveAgent(AgentRecord{Task: "no idea"}); err == nil {
		t.Error("SaveAgent without IdeaID succeeded")
	}
	ctl, err := s.SaveAgent(AgentRecord{IdeaID: idea.ID, Role: RoleControl, Status: StatusIdle})
	if err != nil {
		t.Fatal(err)
	}
	if !validID(ctl.ID) || ctl.Created.IsZero() || ctl.Updated.IsZero() {
		t.Errorf("SaveAgent = %+v", ctl)
	}
	sub, err := s.SaveAgent(AgentRecord{IdeaID: idea.ID, Role: RoleSubagent, Task: "research"})
	if err != nil {
		t.Fatal(err)
	}

	ctl.Status = StatusRunning
	ctl.Tokens = 42
	saved, err := s.SaveAgent(ctl)
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Created.Equal(ctl.Created) || saved.Updated.Before(ctl.Updated) {
		t.Errorf("times changed wrongly: %+v", saved)
	}
	got, err := s.Agent(idea.ID, ctl.ID)
	if err != nil || got.Status != StatusRunning || got.Tokens != 42 {
		t.Errorf("Agent = %+v, %v", got, err)
	}
	recs, err := s.Agents(idea.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 || recs[0].ID != ctl.ID || recs[1].ID != sub.ID {
		t.Errorf("Agents = %+v", recs)
	}
}

// An agent spawned without tools differs from one whose record was stored
// before tools were.
func TestAgentTools(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	for _, tools := range [][]string{nil, {}, {"Read", "Bash"}} {
		rec, err := s.SaveAgent(AgentRecord{IdeaID: idea.ID, Role: RoleSubagent, Tools: tools})
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(s.ideaDir(idea.ID), "agents", rec.ID+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if has := strings.Contains(string(data), `"tools"`); has != (tools != nil) {
			t.Errorf("tools %#v: stored field = %v", tools, has)
		}
		got, err := s.Agent(idea.ID, rec.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Tools, tools) {
			t.Errorf("tools %#v came back as %#v", tools, got.Tools)
		}
	}
}

func TestConcurrent(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	root := mustMemo(t, s, idea.ID, Memo{Title: "root"})
	const n = 20
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			m, err := s.CreateMemo(idea.ID, Memo{Title: "child"})
			if err != nil {
				t.Error(err)
				return
			}
			if err := s.LinkMemos(idea.ID, root.ID, m.ID); err != nil {
				t.Error(err)
			}
			if _, err := s.AddInput(idea.ID, root.ID, Input{Text: "hi"}); err != nil {
				t.Error(err)
			}
			if _, err := s.SaveAgent(AgentRecord{IdeaID: idea.ID}); err != nil {
				t.Error(err)
			}
			if _, err := s.Memos(idea.ID); err != nil {
				t.Error(err)
			}
			if _, err := s.Ideas(); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got, _ := s.Memo(idea.ID, root.ID)
	if len(got.Links) != n || len(got.Inputs) != n {
		t.Errorf("root has %d links, %d inputs; want %d each", len(got.Links), len(got.Inputs), n)
	}
	recs, _ := s.Agents(idea.ID)
	if len(recs) != n {
		t.Errorf("%d agents; want %d", len(recs), n)
	}
}

func TestArchiveMemo(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	a := mustMemo(t, s, idea.ID, Memo{Title: "a"})
	b := mustMemo(t, s, idea.ID, Memo{Title: "b"})
	c := mustMemo(t, s, idea.ID, Memo{Title: "c"})
	d := mustMemo(t, s, idea.ID, Memo{Title: "d"})
	for _, p := range [][2]string{{a.ID, b.ID}, {b.ID, c.ID}, {c.ID, d.ID}} {
		if err := s.LinkMemos(idea.ID, p[0], p[1]); err != nil {
			t.Fatal(err)
		}
	}
	before := map[string]Memo{}
	for _, id := range []string{a.ID, b.ID, c.ID, d.ID} {
		before[id], _ = s.Memo(idea.ID, id)
	}

	if ok, err := s.ArchiveMemo(idea.ID, b.ID, "c0ffee00"); err != nil || !ok {
		t.Fatalf("ArchiveMemo = %v, %v; want true", ok, err)
	}
	after := map[string]Memo{}
	for _, id := range []string{a.ID, b.ID, c.ID, d.ID} {
		after[id], _ = s.Memo(idea.ID, id)
	}
	if !after[b.ID].Archived() || after[a.ID].Archived() || after[c.ID].Archived() {
		t.Errorf("archived: a %v, b %v, c %v; want only b", after[a.ID].Archived(), after[b.ID].Archived(), after[c.ID].Archived())
	}
	want := map[string][]Link{
		a.ID: {{ID: b.ID, Archived: true}},
		b.ID: {{ID: a.ID, Archived: true}, {ID: c.ID, Archived: true}},
		c.ID: {{ID: b.ID, Archived: true}, {ID: d.ID}},
		d.ID: {{ID: c.ID}},
	}
	for id, links := range want {
		if !slices.Equal(after[id].Links, links) {
			t.Errorf("memo %s links = %v; want %v", id, after[id].Links, links)
		}
	}
	// The archived memo and its neighbours change; d does not.
	for _, id := range []string{a.ID, b.ID, c.ID} {
		if after[id].Version != before[id].Version+1 || !after[id].Updated.Equal(after[b.ID].ArchivedAt) {
			t.Errorf("memo %s: version %d → %d, updated %v → %v", id, before[id].Version, after[id].Version, before[id].Updated, after[id].Updated)
		}
	}
	if after[d.ID].Version != before[d.ID].Version {
		t.Errorf("d's version changed: %d → %d", before[d.ID].Version, after[d.ID].Version)
	}

	if by := after[b.ID].ArchivedBy; by != "c0ffee00" {
		t.Errorf("ArchivedBy = %q; want c0ffee00", by)
	}

	// Archiving again does nothing, whoever asks.
	if ok, err := s.ArchiveMemo(idea.ID, b.ID, ArchivedByUser); err != nil || ok {
		t.Fatalf("ArchiveMemo again = %v, %v; want false", ok, err)
	}
	if again, _ := s.Memo(idea.ID, b.ID); !reflect.DeepEqual(again, after[b.ID]) {
		t.Errorf("archiving again changed b: %+v → %+v", after[b.ID], again)
	}

	if _, err := s.ArchiveMemo(idea.ID, "00000000", ArchivedByUser); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown memo: err = %v; want ErrNotFound", err)
	}
	if _, err := s.ArchiveMemo(idea.ID, d.ID, ""); err == nil {
		t.Error("archived by nobody: no error")
	}
}

// An update based on the memo as it was before a neighbour was archived must
// not undo the archived mark on its link.
func TestArchiveMemoConflictsWithOldUpdate(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	a := mustMemo(t, s, idea.ID, Memo{Title: "a"})
	b := mustMemo(t, s, idea.ID, Memo{Title: "b"})
	if err := s.LinkMemos(idea.ID, a.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	old, _ := s.Memo(idea.ID, a.ID)
	if _, err := s.ArchiveMemo(idea.ID, b.ID, ArchivedByUser); err != nil {
		t.Fatal(err)
	}
	old.Content = "changed"
	if _, err := s.UpdateMemo(idea.ID, old); !errors.Is(err, ErrConflict) {
		t.Errorf("err = %v; want ErrConflict", err)
	}
}

func TestArchivedMemoCannotChange(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	a := mustMemo(t, s, idea.ID, Memo{Title: "a"})
	live := mustMemo(t, s, idea.ID, Memo{Title: "live"})
	if _, err := s.ArchiveMemo(idea.ID, a.ID, ArchivedByUser); err != nil {
		t.Fatal(err)
	}
	a, _ = s.Memo(idea.ID, a.ID)

	tests := []struct {
		name string
		do   func() error
	}{
		{"update", func() error {
			m := a
			m.Content = "new"
			_, err := s.UpdateMemo(idea.ID, m)
			return err
		}},
		{"link from", func() error { return s.LinkMemos(idea.ID, a.ID, live.ID) }},
		{"link to", func() error { return s.LinkMemos(idea.ID, live.ID, a.ID) }},
		{"input", func() error {
			_, err := s.AddInput(idea.ID, a.ID, Input{Text: "hi"})
			return err
		}},
		{"position", func() error { return s.SetPosition(idea.ID, a.ID, Position{X: 1, Y: 2}) }},
		{"size", func() error { return s.SetSize(idea.ID, a.ID, Size{W: 300, H: 200}) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.do(); !errors.Is(err, ErrArchived) {
				t.Errorf("err = %v; want ErrArchived", err)
			}
		})
	}
	if got, _ := s.Memo(idea.ID, a.ID); !reflect.DeepEqual(got, a) {
		t.Errorf("archived memo changed: %+v → %+v", a, got)
	}
	if got, _ := s.Memo(idea.ID, live.ID); len(got.Links) != 0 {
		t.Errorf("live memo got links %v", got.Links)
	}
	// Still found by the reading methods.
	if found, _ := s.SearchMemos(idea.ID, "a"); len(found) != 1 || found[0].ID != a.ID {
		t.Errorf("SearchMemos = %v; want the archived memo", found)
	}
}

func TestArchivedAtLeftOutWhileZero(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	m := mustMemo(t, s, idea.ID, Memo{Title: "a"})
	data, err := os.ReadFile(s.memoFile(idea.ID, m.ID))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "archived") {
		t.Errorf("memo file mentions archived:\n%s", data)
	}
	data, _ = os.ReadFile(s.ideaFile(idea.ID))
	if strings.Contains(string(data), "archive") {
		t.Errorf("idea file mentions archive:\n%s", data)
	}
}

func TestSetArchiveToldAt(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	if err := s.SetArchiveToldAt(idea.ID, at); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Idea(idea.ID)
	if !got.ArchiveToldAt.Equal(at) || got.Title != "x" {
		t.Errorf("idea = %+v; want ArchiveToldAt %v", got, at)
	}
	if err := s.SetArchiveToldAt("00000000", at); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown idea: err = %v; want ErrNotFound", err)
	}
}

// Unarchiving restores the memo and its links, except those to memos that are
// archived themselves.
func TestUnarchiveMemo(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	a := mustMemo(t, s, idea.ID, Memo{Title: "a"})
	b := mustMemo(t, s, idea.ID, Memo{Title: "b"})
	c := mustMemo(t, s, idea.ID, Memo{Title: "c"})
	for _, p := range [][2]string{{a.ID, b.ID}, {b.ID, c.ID}} {
		if err := s.LinkMemos(idea.ID, p[0], p[1]); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{b.ID, c.ID} {
		if _, err := s.ArchiveMemo(idea.ID, id, ArchivedByUser); err != nil {
			t.Fatal(err)
		}
	}
	before := map[string]Memo{}
	for _, id := range []string{a.ID, b.ID, c.ID} {
		before[id], _ = s.Memo(idea.ID, id)
	}

	if ok, err := s.UnarchiveMemo(idea.ID, b.ID); err != nil || !ok {
		t.Fatalf("UnarchiveMemo = %v, %v; want true", ok, err)
	}
	after := map[string]Memo{}
	for _, id := range []string{a.ID, b.ID, c.ID} {
		after[id], _ = s.Memo(idea.ID, id)
	}
	if after[b.ID].Archived() || after[b.ID].ArchivedBy != "" || !after[c.ID].Archived() {
		t.Errorf("archived: b %v (by %q), c %v; want only c", after[b.ID].Archived(), after[b.ID].ArchivedBy, after[c.ID].Archived())
	}
	if after[b.ID].UnarchivedAt.IsZero() {
		t.Error("UnarchivedAt not set")
	}
	want := map[string][]Link{
		a.ID: {{ID: b.ID}},
		b.ID: {{ID: a.ID}, {ID: c.ID, Archived: true}},
		c.ID: {{ID: b.ID, Archived: true}},
	}
	for id, links := range want {
		if !slices.Equal(after[id].Links, links) {
			t.Errorf("memo %s links = %v; want %v", id, after[id].Links, links)
		}
	}
	// b and a change; c, still archived, does not.
	for _, id := range []string{a.ID, b.ID} {
		if after[id].Version != before[id].Version+1 {
			t.Errorf("memo %s: version %d → %d", id, before[id].Version, after[id].Version)
		}
	}
	if after[c.ID].Version != before[c.ID].Version {
		t.Errorf("c's version changed: %d → %d", before[c.ID].Version, after[c.ID].Version)
	}

	// It can be changed again.
	m := after[b.ID]
	m.Content = "back"
	if _, err := s.UpdateMemo(idea.ID, m); err != nil {
		t.Errorf("update after unarchiving: %v", err)
	}
	// Unarchiving a memo that is not archived does nothing.
	if ok, err := s.UnarchiveMemo(idea.ID, a.ID); err != nil || ok {
		t.Errorf("UnarchiveMemo(not archived) = %v, %v; want false", ok, err)
	}
	if _, err := s.UnarchiveMemo(idea.ID, "00000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown memo: err = %v; want ErrNotFound", err)
	}
}
