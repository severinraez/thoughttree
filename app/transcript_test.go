package app

import (
	"errors"
	"fmt"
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

// The first entry of each step has the context size at the step's start and
// at the step before.
func TestTranscriptContext(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("hello", nil)
	if err != nil {
		t.Fatal(err)
	}
	tr := f.next(t)
	id := tr.caller(t, a).AgentID
	on := tr.cfg.OnEvent
	step := func(size int) { on(agents.Event{Kind: agents.EventContext, Context: size}) }
	sizes := func() string {
		t.Helper()
		es, p, _, err := a.Transcript(idea.ID, id, 0)
		if err != nil {
			t.Fatal(err)
		}
		if p != nil {
			es = append(es, *p)
		}
		var parts []string
		for _, e := range es {
			parts = append(parts, fmt.Sprintf("%s:%d/%d", e.Kind, e.Context, e.ContextWas))
		}
		return strings.Join(parts, " ")
	}
	check := func(want string) {
		t.Helper()
		if got := sizes(); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}

	step(1000)
	on(agents.Event{Kind: agents.EventThinking, Partial: true})
	check("prompt:0/0 thinking:1000/0") // also while it is being written
	on(agents.Event{Kind: agents.EventThinking})
	check("prompt:0/0") // left out, so the next entry has the size
	on(agents.Event{Kind: agents.EventToolUse, Tool: "Bash", ToolID: "t1"})
	on(agents.Event{Kind: agents.EventToolUse, Tool: "Bash", ToolID: "t2"})
	want := "prompt:0/0 tool_use:1000/0 tool_use:0/0"
	check(want)

	// A step that leaves no entry; a result does not take the size.
	step(1500)
	step(1800)
	on(agents.Event{Kind: agents.EventToolResult, ToolID: "t1", Text: "r"})
	on(agents.Event{Kind: agents.EventText, Text: "Hm"})
	want += " tool_result:0/0 text:1800/1000"
	check(want)

	// The same size again, then a smaller one, as after compaction.
	step(1800)
	on(agents.Event{Kind: agents.EventText, Text: "Same"})
	step(300)
	on(agents.Event{Kind: agents.EventText, Text: "Less"})
	check(want + " text:1800/1800 text:300/1800")
}

// A compaction is a line of its own. One that is cut off leaves none.
func TestTranscriptCompaction(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("hello", nil)
	if err != nil {
		t.Fatal(err)
	}
	tr := f.next(t)
	id := tr.caller(t, a).AgentID
	on := tr.cfg.OnEvent
	_, _, start, err := a.Transcript(idea.ID, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want, wantPartial string) {
		t.Helper()
		es, p, _, err := a.Transcript(idea.ID, id, start)
		if err != nil {
			t.Fatal(err)
		}
		partial := ""
		if p != nil {
			partial = show([]store.TranscriptEntry{*p})
		}
		if got := show(es); got != want || partial != wantPartial {
			t.Errorf("got %q, partial %q; want %q, %q", got, partial, want, wantPartial)
		}
	}

	on(agents.Event{Kind: agents.EventCompaction, Partial: true})
	check("", "compaction:Compacting the context…")
	on(agents.Event{Kind: agents.EventCompaction, Context: 383_677})
	want := "compaction:Context compacted, was 383k tokens"
	check(want, "")
	on(agents.Event{Kind: agents.EventCompaction, IsError: true, Text: "no"})
	want += "|compaction:Compacting the context failed: no"
	check(want, "")

	on(agents.Event{Kind: agents.EventCompaction, Partial: true})
	if err := a.CancelAgent(idea.ID, id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the turn to end", func() bool {
		es, _, _, _ := a.Transcript(idea.ID, id, start)
		return len(es) == 3
	})
	check(want+"|error:Interrupted", "")
}
