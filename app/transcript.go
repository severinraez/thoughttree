package app

import (
	"log"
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
	partial map[string]store.TranscriptEntry // agent key → the entry being written
	steps   map[string]stepContext           // agent key → the step that has no stored entry yet
}

// stepContext is the size of an agent's context, in tokens, at the start of a
// step (API call) and at the step before, 0 if there is none in the session.
type stepContext struct{ size, was int }

func newTranscripts(st *store.Store) *transcripts {
	return &transcripts{st: st, events: newBroker(), partial: make(map[string]store.TranscriptEntry), steps: make(map[string]stepContext)}
}

// step notes that an agent begins a step with a context of size tokens, after
// was tokens at the step before. The step's first entry gets the sizes.
func (t *transcripts) step(ideaID, agentID string, size, was int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	k := key(ideaID, agentID)
	// If the step before left no entry, count from the last one that did. In
	// a new session (was is 0), there is nothing to count from.
	if s, ok := t.steps[k]; ok && was > 0 {
		was = s.was
	}
	t.steps[k] = stepContext{size: size, was: was}
}

// event records something that happened in an agent's session.
func (t *transcripts) event(ideaID, agentID string, e agents.Event) {
	entry := store.TranscriptEntry{
		Kind: entryKinds[e.Kind], Text: e.Text,
		Tool: e.Tool, ToolID: e.ToolID, Input: e.Input, IsError: e.IsError,
	}
	if e.Partial {
		t.mu.Lock()
		if s, ok := t.steps[key(ideaID, agentID)]; ok {
			entry.Context, entry.ContextWas = s.size, s.was
		}
		t.partial[key(ideaID, agentID)] = entry
		t.mu.Unlock()
		t.events.publish(key(ideaID, agentID))
		return
	}
	t.add(ideaID, agentID, entry)
}

// entryKinds maps the kinds of session events to those of the store, which
// does not know the agents package.
var entryKinds = map[agents.EventKind]string{
	agents.EventText:       store.EntryText,
	agents.EventThinking:   store.EntryThinking,
	agents.EventToolUse:    store.EntryToolUse,
	agents.EventToolResult: store.EntryToolResult,
}

// forget drops what is kept in memory for an agent that is gone.
func (t *transcripts) forget(ideaID, agentID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.partial, key(ideaID, agentID))
	delete(t.steps, key(ideaID, agentID))
}

// add stores a complete entry. A failure is logged: the transcript is for
// the user to look at, and the agent's work does not depend on it.
func (t *transcripts) add(ideaID, agentID string, e store.TranscriptEntry) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.addLocked(ideaID, agentID, e)
}

func (t *transcripts) addLocked(ideaID, agentID string, e store.TranscriptEntry) {
	k := key(ideaID, agentID)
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
		if err := t.st.AppendTranscript(ideaID, agentID, e); err != nil {
			log.Printf("app: transcript of agent %s: %v", agentID, err)
		}
	}
	t.events.publish(k)
}

// endTurn closes the transcript of a turn. If the turn was cut short, what
// the agent was writing is kept, followed by the reason.
func (t *transcripts) endTurn(ideaID, agentID string, err error, interrupted bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	k := key(ideaID, agentID)
	if p, ok := t.partial[k]; ok {
		if p.Kind != store.EntryToolUse && p.Text != "" {
			t.addLocked(ideaID, agentID, p)
		}
		delete(t.partial, k)
		t.events.publish(k)
	}
	switch {
	case err == nil:
	case interrupted:
		t.addLocked(ideaID, agentID, store.TranscriptEntry{Kind: store.EntryError, Text: "Interrupted"})
	default:
		t.addLocked(ideaID, agentID, store.TranscriptEntry{Kind: store.EntryError, Text: err.Error()})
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
	if p, ok := t.partial[key(ideaID, agentID)]; ok {
		partial = &p
	}
	return entries, partial, next, nil
}

// SubscribeTranscript returns a channel that receives a value whenever the
// agent's transcript changes, and a function that ends the subscription.
func (a *App) SubscribeTranscript(ideaID, agentID string) (<-chan struct{}, func()) {
	return a.transcripts.events.subscribe(key(ideaID, agentID))
}
