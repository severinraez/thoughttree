package store

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestSubagentInstructions(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	set := func(in SubagentInstructions, want bool) {
		t.Helper()
		if changed, err := s.SetSubagentInstructions(idea.ID, in); err != nil || changed != want {
			t.Fatalf("SetSubagentInstructions(%+v) = %v, %v; want %v", in, changed, err, want)
		}
	}
	sorted := func() []SubagentInstructions {
		t.Helper()
		got, err := s.Idea(idea.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.SortedSubagentInstructions()
	}
	texts := func() (ts []string) {
		for _, in := range sorted() {
			ts = append(ts, in.Text)
		}
		return ts
	}
	set(SubagentInstructions{Runners: []string{"devvm"}, Text: "one"}, true)
	set(SubagentInstructions{All: true, Text: "two"}, true)
	set(SubagentInstructions{Runners: []string{"host"}, Text: "three"}, true)
	set(SubagentInstructions{All: true, Text: "four"}, true)
	if got, want := texts(), []string{"two", "four", "one", "three"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	one := sorted()[2]
	if !one.For("devvm") || one.For("") || !sorted()[3].For("") || !sorted()[0].For("added later") {
		t.Error("For is wrong")
	}
	set(one, false)
	one.All, one.Runners = true, nil
	set(one, true)
	if got, want := texts(), []string{"one", "two", "four", "three"}; !reflect.DeepEqual(got, want) {
		t.Errorf("order after a change = %v, want %v", got, want)
	}

	if _, err := s.SetSubagentInstructions(idea.ID, SubagentInstructions{ID: "00000000", Text: "x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown ID: %v", err)
	}
	for _, in := range sorted() {
		if deleted, err := s.DeleteSubagentInstructions(idea.ID, in.ID); err != nil || !deleted {
			t.Errorf("delete: %v, %v", deleted, err)
		}
	}
	if deleted, err := s.DeleteSubagentInstructions(idea.ID, one.ID); err != nil || deleted {
		t.Errorf("delete again: %v, %v", deleted, err)
	}
	if data, _ := os.ReadFile(s.ideaFile(idea.ID)); strings.Contains(string(data), "instructions") {
		t.Errorf("the idea file still mentions them:\n%s", data)
	}
}
