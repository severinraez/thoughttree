package store

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestHelpers(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idea, err := s.CreateIdea("house")
	if err != nil {
		t.Fatal(err)
	}
	ag, err := s.SaveAgent(AgentRecord{IdeaID: idea.ID, Role: RoleSubagent})
	if err != nil {
		t.Fatal(err)
	}
	if hs, err := s.Helpers(idea.ID, ag.ID); err != nil || len(hs) != 0 {
		t.Fatalf("helpers = %v, %v", hs, err)
	}
	var want []HelperRecord
	for _, id := range []string{"a2795dbde1ad8acf1", "a0"} {
		h, err := s.SaveHelper(idea.ID, HelperRecord{ID: id, AgentID: ag.ID, Task: "look", Status: StatusRunning})
		if err != nil {
			t.Fatal(err)
		}
		h.Status, h.Changes = StatusFinished, []MemoChange{{MemoID: "m"}}
		if h, err = s.SaveHelper(idea.ID, h); err != nil {
			t.Fatal(err)
		}
		if err := s.AppendHelperTranscript(idea.ID, ag.ID, id, TranscriptEntry{Kind: EntryText, Text: id}); err != nil {
			t.Fatal(err)
		}
		want = append(want, h)
	}
	if hs, err := s.Helpers(idea.ID, ag.ID); err != nil || !reflect.DeepEqual(hs, want) {
		t.Errorf("helpers = %+v, %v\nwant %+v", hs, err, want)
	}
	es, next, err := s.HelperTranscript(idea.ID, ag.ID, "a0", 0)
	if err != nil || len(es) != 1 || es[0].Text != "a0" {
		t.Errorf("transcript = %+v, %v", es, err)
	}
	if es, _, err := s.HelperTranscript(idea.ID, ag.ID, "a0", next); err != nil || len(es) != 0 {
		t.Errorf("the rest = %+v, %v", es, err)
	}
	for _, id := range []string{"", "../" + ag.ID, "a/b"} {
		if _, err := s.SaveHelper(idea.ID, HelperRecord{ID: id, AgentID: ag.ID}); !errors.Is(err, ErrNotFound) {
			t.Errorf("save helper %q: %v", id, err)
		}
		if _, _, err := s.HelperTranscript(idea.ID, ag.ID, id, 0); !errors.Is(err, ErrNotFound) {
			t.Errorf("transcript of helper %q: %v", id, err)
		}
	}

	// They go with their agent.
	dir, err := s.PruneAgents(idea.ID, []string{ag.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "helpers", ag.ID, "a0.jsonl")); err != nil {
		t.Error(err)
	}
	if ag, err = s.SaveAgent(AgentRecord{IdeaID: idea.ID, Role: RoleSubagent}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveHelper(idea.ID, HelperRecord{ID: "a1", AgentID: ag.ID}); err != nil {
		t.Fatal(err)
	}
	if dir, err = s.ArchiveAgents(idea.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "helpers", ag.ID, "a1.json")); err != nil {
		t.Error(err)
	}
}
