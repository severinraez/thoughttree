package store

import (
	"errors"
	"slices"
	"testing"
)

func TestReads(t *testing.T) {
	s := openTest(t)
	idea, err := s.CreateIdea("House")
	if err != nil {
		t.Fatal(err)
	}
	if rs, err := s.Reads(idea.ID); err != nil || len(rs) != 0 {
		t.Fatalf("Reads before any = %v, %v; want none", rs, err)
	}
	for _, c := range []struct {
		r    MemoRead
		want bool
	}{
		{MemoRead{MemoID: "m1", AgentID: "a1"}, true},
		{MemoRead{MemoID: "m2", AgentID: "a1"}, true},
		{MemoRead{MemoID: "m1", AgentID: "a1"}, false},
		{MemoRead{MemoID: "m1", AgentID: "a1", Helper: "h1"}, true},
		{MemoRead{MemoID: "m1", AgentID: "a1", Helper: "h1"}, false},
		{MemoRead{MemoID: "m1", AgentID: "a2"}, true},
	} {
		if added, err := s.AddRead(idea.ID, c.r); err != nil || added != c.want {
			t.Errorf("AddRead(%+v) = %v, %v; want %v", c.r, added, err, c.want)
		}
	}
	rs, err := s.Reads(idea.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rs {
		if r.Time.IsZero() {
			t.Errorf("%+v has no time", r)
		}
		got = append(got, r.AgentID+r.Helper+r.MemoID)
	}
	if want := []string{"a1m1", "a1m2", "a1h1m1", "a2m1"}; !slices.Equal(got, want) {
		t.Errorf("Reads = %v, want %v", got, want)
	}
	if _, err := s.Reads("00000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Reads of a missing idea: %v, want ErrNotFound", err)
	}
	if _, err := s.AddRead("00000000", MemoRead{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("AddRead to a missing idea: %v, want ErrNotFound", err)
	}
}
