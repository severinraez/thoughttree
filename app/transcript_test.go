package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/store"
)

// show formats a transcript compactly, one "kind:text" per entry.
func show(es []store.TranscriptEntry) string {
	var parts []string
	for _, e := range es {
		parts = append(parts, e.Kind+":"+e.Text)
	}
	return strings.Join(parts, "|")
}

func TestTranscript(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("hello", nil)
	if err != nil {
		t.Fatal(err)
	}
	tr := f.next(t)
	id := tr.caller(t, a).AgentID
	check := func(offset int64, want, wantPartial string) int64 {
		t.Helper()
		es, p, next, err := a.Transcript(idea.ID, id, offset)
		if err != nil {
			t.Fatal(err)
		}
		partial := ""
		if p != nil {
			partial = show([]store.TranscriptEntry{*p})
		}
		if got := anonInputs(show(es)); got != want || partial != wantPartial {
			t.Errorf("got %q, partial %q; want %q, %q", got, partial, want, wantPartial)
		}
		return next
	}
	on := tr.cfg.OnEvent

	next := check(0, "prompt:[new idea] [input ID on the idea]\nhello", "")
	changed, cancel := a.SubscribeTranscript(idea.ID, id)
	defer cancel()
	ideaChanged, cancelIdea := a.Subscribe(idea.ID)
	defer cancelIdea()

	on(agents.Event{Kind: agents.EventText, Partial: true, Text: "Loo"})
	select {
	case <-changed:
	case <-time.After(timeout):
		t.Fatal("no change published")
	}
	next = check(next, "", "text:Loo")
	// The result of an earlier call does not end the block being written.
	on(agents.Event{Kind: agents.EventToolResult, ToolID: "t1", Text: "r"})
	next = check(next, "tool_result:r", "text:Loo")
	on(agents.Event{Kind: agents.EventText, Text: "Looking"})
	next = check(next, "text:Looking", "")
	// Thinking without text leaves nothing behind.
	on(agents.Event{Kind: agents.EventThinking, Partial: true})
	next = check(next, "", "thinking:")
	on(agents.Event{Kind: agents.EventThinking})
	next = check(next, "", "")
	select {
	case <-ideaChanged:
		t.Error("transcript events must not make the whole page refresh")
	default:
	}

	// An interrupted turn keeps what was being written.
	on(agents.Event{Kind: agents.EventText, Partial: true, Text: "Half a"})
	if err := a.CancelAgent(idea.ID, id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the turn to end", func() bool {
		es, _, _, _ := a.Transcript(idea.ID, id, next)
		return len(es) == 2
	})
	next = check(next, "text:Half a|error:Interrupted", "")

	if err := a.Input(idea.ID, "", "", "again", nil); err != nil {
		t.Fatal(err)
	}
	f.next(t).reply <- reply{err: errors.New("boom")}
	waitFor(t, "the turn to fail", func() bool {
		es, _, _, _ := a.Transcript(idea.ID, id, next)
		return len(es) == 2
	})
	check(next, "prompt:[input ID on the idea]\nagain|error:boom", "")
}
