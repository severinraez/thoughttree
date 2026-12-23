package app

import (
	"fmt"
	"log"
	"maps"
	"strings"
	"sync"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/store"
)

// transcripts records what happens in the agents' sessions. Complete entries
// go to the store; the one an agent is still writing is only kept in memory.
type transcripts struct {
	st     *store.Store
	events *broker // by agent key, not by idea

	// mu also covers the step from partial to stored entry, so that a reader
	// never sees an entry twice or not at all.
	mu      sync.Mutex
	partial map[source]store.TranscriptEntry // the entry being written; none for helpers
	steps   map[source]stepContext           // the step that has no stored entry yet
}

// source is whose transcript it is: an agent's, or with helper set that of a
// helper of the agent.
type source struct{ ideaID, agentID, helper string }

// topic is where changes are published. Helpers share it with their agent,
// whose tooltip shows all of them.
func (s source) topic() string { return key(s.ideaID, s.agentID) }

// stepContext is the size of an agent's context, in tokens, at the start of a
// step (API call) and at the step before, 0 if there is none in the session.
type stepContext struct{ size, was int }

func newTranscripts(st *store.Store) *transcripts {
	return &transcripts{st: st, events: newBroker(), partial: make(map[source]store.TranscriptEntry), steps: make(map[source]stepContext)}
}

// step notes that an agent begins a step with a context of size tokens, after
// was tokens at the step before. The step's first entry gets the sizes.
func (t *transcripts) step(k source, size, was int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	// If the step before left no entry, count from the last one that did. In
	// a new session (was is 0), there is nothing to count from.
	if s, ok := t.steps[k]; ok && was > 0 {
		was = s.was
	}
	t.steps[k] = stepContext{size: size, was: was}
}

// event records something that happened in an agent's session.
func (t *transcripts) event(k source, e agents.Event) {
	entry := store.TranscriptEntry{
		Kind: entryKinds[e.Kind], Text: e.Text,
		Tool: e.Tool, ToolID: e.ToolID, Input: e.Input, IsError: e.IsError,
	}
	if e.Kind == agents.EventCompaction {
		entry.Text = compactionText(e)
	}
	if e.Partial {
		t.mu.Lock()
		if s, ok := t.steps[k]; ok && e.Kind != agents.EventCompaction {
			entry.Context, entry.ContextWas = s.size, s.was
		}
		t.partial[k] = entry
		t.mu.Unlock()
		t.events.publish(k.topic())
		return
	}
	t.add(k, entry)
}

// entryKinds maps the kinds of session events to those of the store, which
// does not know the agents package.
var entryKinds = map[agents.EventKind]string{
	agents.EventText:       store.EntryText,
	agents.EventThinking:   store.EntryThinking,
	agents.EventToolUse:    store.EntryToolUse,
	agents.EventToolResult: store.EntryToolResult,
	agents.EventCompaction: store.EntryCompaction,
}

// compactionText says in the transcript what claude reports about a
// compaction. The size after it is left out: claude's figure does not count
// the system prompt and tools, and the next step has the real one.
func compactionText(e agents.Event) string {
	switch {
	case e.Partial:
		return "Compacting the context…"
	case e.IsError && e.Text != "":
		return "Compacting the context failed: " + e.Text
	case e.IsError:
		return "Compacting the context failed"
	case e.Context > 0:
		return fmt.Sprintf("Context compacted, was %dk tokens", e.Context/1000)
	default:
		return "Context compacted"
	}
}

// forget drops what is kept in memory for an agent that is gone, and its
// helpers.
func (t *transcripts) forget(ideaID, agentID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	of := func(k source) bool { return k.ideaID == ideaID && k.agentID == agentID }
	maps.DeleteFunc(t.partial, func(k source, _ store.TranscriptEntry) bool { return of(k) })
	maps.DeleteFunc(t.steps, func(k source, _ stepContext) bool { return of(k) })
}

// add stores a complete entry. A failure is logged: the transcript is for
// the user to look at, and the agent's work does not depend on it.
func (t *transcripts) add(k source, e store.TranscriptEntry) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.addLocked(k, e)
}

func (t *transcripts) addLocked(k source, e store.TranscriptEntry) {
	// The complete entry replaces the partial one. Results of earlier tool
	// calls can arrive while the next block is being written.
	if e.Kind != store.EntryToolResult {
		delete(t.partial, k)
	}
	// claude leaves out the text of some thinking, and then there is
	// nothing to show.
	if e.Kind != store.EntryThinking || strings.TrimSpace(e.Text) != "" {
		switch e.Kind {
		case store.EntryText, store.EntryThinking, store.EntryToolUse: // what the agent writes
			if s, ok := t.steps[k]; ok {
				e.Context, e.ContextWas = s.size, s.was
				delete(t.steps, k)
			}
		}
		if err := t.append(k, e); err != nil {
			log.Printf("app: transcript of agent %s: %v", k.agentID, err)
		}
	}
	t.events.publish(k.topic())
}

func (t *transcripts) append(k source, e store.TranscriptEntry) error {
	if k.helper != "" {
		return t.st.AppendHelperTranscript(k.ideaID, k.agentID, k.helper, e)
	}
	return t.st.AppendTranscript(k.ideaID, k.agentID, e)
}

// endTurn closes the transcript of a turn. If the turn was cut short, what
// the agent was writing is kept, followed by the reason.
func (t *transcripts) endTurn(k source, err error, interrupted bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if p, ok := t.partial[k]; ok {
		if p.Kind != store.EntryToolUse && p.Kind != store.EntryCompaction && p.Text != "" {
			t.addLocked(k, p)
		}
		delete(t.partial, k)
		t.events.publish(k.topic())
	}
	switch {
	case err == nil:
	case interrupted:
		t.addLocked(k, store.TranscriptEntry{Kind: store.EntryError, Text: "Interrupted"})
	default:
		t.addLocked(k, store.TranscriptEntry{Kind: store.EntryError, Text: err.Error()})
	}
}

// Transcript returns what happened in an agent's session from offset on (0
// is the start), the entry the agent is writing at the moment (nil if none),
// and the offset to continue from.
func (a *App) Transcript(ideaID, agentID string, offset int64) (entries []store.TranscriptEntry, partial *store.TranscriptEntry, next int64, err error) {
	t := a.transcripts
	t.mu.Lock()
	defer t.mu.Unlock()
	entries, next, err = t.st.Transcript(ideaID, agentID, offset)
	if err != nil {
		return nil, nil, 0, err
	}
	if p, ok := t.partial[source{ideaID, agentID, ""}]; ok {
		partial = &p
	}
	return entries, partial, next, nil
}

// HelperTranscript is Transcript for a helper of the agent. There is never an
// entry being written: claude reports only complete ones.
func (a *App) HelperTranscript(ideaID, agentID, helperID string, offset int64) (entries []store.TranscriptEntry, next int64, err error) {
	return a.st.HelperTranscript(ideaID, agentID, helperID, offset)
}

// SubscribeTranscript returns a channel that receives a value whenever the
// agent's transcript changes, or one of its helpers or their transcripts, or its
// commands in the background, and a function that ends the subscription.
func (a *App) SubscribeTranscript(ideaID, agentID string) (<-chan struct{}, func()) {
	return a.transcripts.events.subscribe(key(ideaID, agentID))
}
