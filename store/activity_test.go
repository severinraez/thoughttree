package store

import (
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestActivities(t *testing.T) {
	s := openTest(t)
	idea, err := s.CreateIdea("House")
	if err != nil {
		t.Fatal(err)
	}
	if as, err := s.Activities(idea.ID); err != nil || len(as) != 0 {
		t.Fatalf("Activities before any = %v, %v; want none", as, err)
	}
	want := []Activity{
		{MemoID: "m1", Version: 1, Kind: ActivityCreated, AgentID: "a1", Role: RoleSubagent, Status: MemoAnswer, Questions: true},
		{MemoID: "m1", Version: 2, Kind: ActivityUpdated, AgentID: "a0", Role: RoleControl},
	}
	for _, a := range want {
		if err := s.AppendActivity(idea.ID, a); err != nil {
			t.Fatal(err)
		}
	}
	// Half a line, as a crash may leave it, costs only that line.
	f, err := os.OpenFile(s.activityFile(idea.ID), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"time":"2026-`)
	f.Close()
	third := Activity{MemoID: "m1", Version: 3, Kind: ActivityArchived, AgentID: "a0", Role: RoleControl}
	if err := s.AppendActivity(idea.ID, third); err != nil {
		t.Fatal(err)
	}
	want = append(want, third)

	got, err := s.Activities(idea.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d activities, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Time.IsZero() {
			t.Errorf("activity %d has no time", i)
		}
		got[i].Time = want[i].Time
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("activity %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	if _, err := s.Activities("00000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Activities of a missing idea: err = %v, want ErrNotFound", err)
	}
	if err := s.AppendActivity("00000000", third); !errors.Is(err, ErrNotFound) {
		t.Errorf("AppendActivity to a missing idea: err = %v, want ErrNotFound", err)
	}
}
