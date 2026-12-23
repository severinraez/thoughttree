package store

import (
	"errors"
	"reflect"
	"testing"
)

func TestDrawn(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idea, err := s.CreateIdea("idea")
	if err != nil {
		t.Fatal(err)
	}
	if d, err := s.Drawn(idea.ID); err != nil || d.Columns != 0 || len(d.Cards) != 0 {
		t.Errorf("before: %+v, %v", d, err)
	}
	want := Drawn{Columns: 4, Cards: map[string]DrawnCard{"m": {Height: 170, ContentVersion: 3}}}
	if err := s.SetDrawn(idea.ID, want); err != nil {
		t.Fatal(err)
	}
	if d, err := s.Drawn(idea.ID); err != nil || !reflect.DeepEqual(d, want) {
		t.Errorf("got %+v, %v; want %+v", d, err, want)
	}
	if _, err := s.Drawn("nope0000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing idea: %v", err)
	}
	if err := s.SetDrawn("nope0000", want); !errors.Is(err, ErrNotFound) {
		t.Errorf("set on a missing idea: %v", err)
	}
}
