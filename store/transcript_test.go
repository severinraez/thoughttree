package store

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
)

func TestTranscript(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idea, err := s.CreateIdea("Idea")
	if err != nil {
		t.Fatal(err)
	}
	rec, err := s.SaveAgent(AgentRecord{IdeaID: idea.ID})
	if err != nil {
		t.Fatal(err)
	}
	add := func(e TranscriptEntry) {
		t.Helper()
		if err := s.AppendTranscript(idea.ID, rec.ID, e); err != nil {
			t.Fatal(err)
		}
	}
	read := func(offset int64, want ...string) int64 {
		t.Helper()
		es, next, err := s.Transcript(idea.ID, rec.ID, offset)
		if err != nil {
			t.Fatal(err)
		}
		if len(es) != len(want) {
			t.Fatalf("got %d entries %+v, want %q", len(es), es, want)
		}
		for i, e := range es {
			if e.Text != want[i] || e.Time.IsZero() {
				t.Errorf("entry %d = %+v, want text %q and a time", i, e, want[i])
			}
		}
		return next
	}

	read(0)
	add(TranscriptEntry{Kind: EntryText, Text: "one\ntwo"})
	add(TranscriptEntry{Kind: EntryToolUse, Text: "three", Tool: "Read", Input: json.RawMessage(`{"a":1}`)})
	next := read(0, "one\ntwo", "three")
	read(next)
	add(TranscriptEntry{Kind: EntryText, Text: "four"})
	next = read(next, "four")

	// A crash while writing leaves half a line.
	f, err := os.OpenFile(s.transcriptFile(idea.ID, rec.ID), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"kind":"te`); err != nil {
		t.Fatal(err)
	}
	f.Close()
	read(next)
	add(TranscriptEntry{Kind: EntryText, Text: "five"})
	read(next, "five")

	// The transcripts are not mistaken for agent records.
	if recs, err := s.Agents(idea.ID); err != nil || len(recs) != 1 {
		t.Errorf("Agents = %+v, %v, want one", recs, err)
	}
}

func TestTranscriptMissing(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idea, err := s.CreateIdea("Idea")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"00000000", "../x"} {
		if _, _, err := s.Transcript(idea.ID, id, 0); !errors.Is(err, ErrNotFound) {
			t.Errorf("Transcript(%q): err = %v, want ErrNotFound", id, err)
		}
		if err := s.AppendTranscript(idea.ID, id, TranscriptEntry{}); !errors.Is(err, ErrNotFound) {
			t.Errorf("AppendTranscript(%q): err = %v, want ErrNotFound", id, err)
		}
	}
}
