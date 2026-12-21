package store

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The runner fields come back as stored, from the store's own files.
func TestRunnerFieldsRoundTrip(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")

	m := mustMemo(t, s, idea.ID, Memo{Title: "a", Runner: "devvm"})
	in, err := s.AddInput(idea.ID, m.ID, Input{Text: "go", Runner: "devvm"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddInput(idea.ID, "", Input{Text: "on the idea", Runner: "other"}); err != nil {
		t.Fatal(err)
	}
	rec, err := s.SaveAgent(AgentRecord{IdeaID: idea.ID, Role: RoleSubagent, Runner: "devvm"})
	if err != nil {
		t.Fatal(err)
	}

	got, err := s.Memo(idea.ID, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Runner != "devvm" || len(got.Inputs) != 1 || got.Inputs[0].Runner != "devvm" || got.Inputs[0].ID != in.ID {
		t.Errorf("memo = %+v; want runner devvm with one input on devvm", got)
	}
	got.Title = "b"
	if got, err = s.UpdateMemo(idea.ID, got); err != nil || got.Runner != "devvm" {
		t.Errorf("after update: runner %q, err %v; want devvm", got.Runner, err)
	}
	gotIdea, _ := s.Idea(idea.ID)
	if len(gotIdea.Inputs) != 1 || gotIdea.Inputs[0].Runner != "other" {
		t.Errorf("idea inputs = %+v; want one on runner other", gotIdea.Inputs)
	}
	gotRec, err := s.Agent(idea.ID, rec.ID)
	if err != nil || gotRec.Runner != "devvm" {
		t.Errorf("agent runner = %q, err %v; want devvm", gotRec.Runner, err)
	}
}

func TestSetIdeaRunnersAndInstructions(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")

	r := IdeaRunners{Allowed: []string{"devvm", "host"}, Default: "devvm"}
	if changed, err := s.SetIdeaRunners(idea.ID, r); err != nil || !changed {
		t.Fatalf("SetIdeaRunners: changed %v, err %v; want a change", changed, err)
	}
	r.Allowed[0] = "mutated" // the store keeps its own copy
	if changed, err := s.SetIdeaRunners(idea.ID, IdeaRunners{Allowed: []string{"devvm", "host"}, Default: "devvm"}); err != nil || changed {
		t.Errorf("same runners again: changed %v, err %v; want no change", changed, err)
	}
	if changed, err := s.SetIdeaInstructions(idea.ID, "Code on **devvm**."); err != nil || !changed {
		t.Errorf("SetIdeaInstructions: changed %v, err %v; want a change", changed, err)
	}
	if changed, err := s.SetIdeaInstructions(idea.ID, "Code on **devvm**."); err != nil || changed {
		t.Errorf("same instructions again: changed %v, err %v; want no change", changed, err)
	}

	got, err := s.Idea(idea.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := IdeaRunners{Allowed: []string{"devvm", "host"}, Default: "devvm"}
	if !reflect.DeepEqual(got.Runners, want) || got.Instructions != "Code on **devvm**." || got.Title != "x" {
		t.Errorf("idea = %+v; want runners %+v and the instructions", got, want)
	}
	if got.Runners.DefaultOrHost() != "devvm" || !reflect.DeepEqual(got.Runners.AllowedOrHost(), want.Allowed) {
		t.Errorf("OrHost = %v, %q; want the stored ones", got.Runners.AllowedOrHost(), got.Runners.DefaultOrHost())
	}

	// Clearing them leaves no trace in the file.
	if _, err := s.SetIdeaRunners(idea.ID, IdeaRunners{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetIdeaInstructions(idea.ID, ""); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(s.ideaFile(idea.ID))
	if strings.Contains(string(data), "runner") || strings.Contains(string(data), "instructions") {
		t.Errorf("cleared idea file still mentions them:\n%s", data)
	}

	for name, err := range map[string]error{
		"runners":      second(s.SetIdeaRunners("00000000", want)),
		"instructions": second(s.SetIdeaInstructions("00000000", "x")),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s on unknown idea: err = %v; want ErrNotFound", name, err)
		}
	}
}

func second[T any](_ T, err error) error { return err }

// Files written before runners existed read as host everywhere, and the store
// writes no runner fields for things nobody set one on.
func TestOldFilesReadAsHost(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "x")
	m := mustMemo(t, s, idea.ID, Memo{Title: "a"})
	if _, err := s.AddInput(idea.ID, m.ID, Input{Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	rec, err := s.SaveAgent(AgentRecord{IdeaID: idea.ID, Role: RoleControl})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{s.ideaFile(idea.ID), s.memoFile(idea.ID, m.ID), s.agentFile(idea.ID, rec.ID)} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "runner") || strings.Contains(string(data), "instructions") {
			t.Errorf("%s mentions runners:\n%s", filepath.Base(path), data)
		}
	}

	// A file in the format from before the fields, written by hand.
	old := `{"id":"` + m.ID + `","version":3,"title":"old","content":"c",` +
		`"inputs":[{"id":"0000000a","text":"t","time":"2026-12-01T00:00:00Z","version":2}],` +
		`"created":"2026-12-01T00:00:00Z","updated":"2026-12-01T00:00:00Z"}`
	if err := os.WriteFile(s.memoFile(idea.ID, m.ID), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := s.Memo(idea.ID, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if RunnerOrHost(got.Runner) != HostRunner || RunnerOrHost(got.Inputs[0].Runner) != HostRunner {
		t.Errorf("old memo runners = %q, %q; want host", RunnerOrHost(got.Runner), RunnerOrHost(got.Inputs[0].Runner))
	}
	gotIdea, _ := s.Idea(idea.ID)
	if a := gotIdea.Runners.AllowedOrHost(); !reflect.DeepEqual(a, []string{HostRunner}) {
		t.Errorf("allowed = %v; want [host]", a)
	}
	if d := gotIdea.Runners.DefaultOrHost(); d != HostRunner {
		t.Errorf("default = %q; want host", d)
	}
	gotRec, _ := s.Agent(idea.ID, rec.ID)
	if r := RunnerOrHost(gotRec.Runner); r != HostRunner {
		t.Errorf("agent runner = %q; want host", r)
	}
}

func TestRunnerOrHost(t *testing.T) {
	for in, want := range map[string]string{"": "host", "host": "host", "devvm": "devvm"} {
		if got := RunnerOrHost(in); got != want {
			t.Errorf("RunnerOrHost(%q) = %q; want %q", in, got, want)
		}
	}
	// AllowedOrHost hands out a copy.
	r := IdeaRunners{Allowed: []string{"devvm"}}
	r.AllowedOrHost()[0] = "x"
	if r.Allowed[0] != "devvm" {
		t.Errorf("AllowedOrHost let the caller change the idea's list: %v", r.Allowed)
	}
}

func TestSettingChanges(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "idea")
	for _, setting := range []string{SettingRunners, SettingInstructions, SettingRunners} {
		if err := s.NoteSettingChange(idea.ID, setting); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.TakeSettingChanges(idea.ID)
	if err != nil || !slices.Equal(got, []string{SettingRunners, SettingInstructions}) {
		t.Errorf("TakeSettingChanges = %v, %v", got, err)
	}
	if got, err := s.TakeSettingChanges(idea.ID); err != nil || got != nil {
		t.Errorf("TakeSettingChanges again = %v, %v", got, err)
	}
}
