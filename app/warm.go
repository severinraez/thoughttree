package app

import (
	"github.com/severinraez/thoughttree/store"
)

// A warm handover: a control agent that has been idle for
// Options.WarmHandoverAfter hands over while its prompt cache is still warm.
// Resuming it once the cache has gone cold would rewrite its whole context at
// the price of a cache write; a successor starts with only the handover memo.

// warmTimer is the running timer of an idea's warm handover.
type warmTimer struct{ stop func() bool }

// armWarmLocked (re)starts the idea's timer for a warm handover of the control
// agent ag, after one of its turns. It does nothing if warm handovers are off.
func (a *App) armWarmLocked(ag *agent) {
	ideaID := ag.rec.IdeaID
	a.stopWarmLocked(ideaID)
	if a.opts.WarmHandoverAfter < 0 || a.closed {
		return
	}
	t := &warmTimer{}
	a.warm[ideaID] = t
	t.stop = a.opts.AfterFunc(a.opts.WarmHandoverAfter, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.warm[ideaID] != t {
			return // stopped or restarted meanwhile
		}
		delete(a.warm, ideaID)
		a.warmHandoverLocked(ag)
	})
}

// stopWarmLocked stops the idea's timer for a warm handover, if any.
func (a *App) stopWarmLocked(ideaID string) {
	if t := a.warm[ideaID]; t != nil {
		if t.stop != nil {
			t.stop()
		}
		delete(a.warm, ideaID)
	}
}

// warmHandoverLocked has ag hand over if it is still the idea's control agent,
// idle with nothing queued, and its context is large enough to be worth it.
func (a *App) warmHandoverLocked(ag *agent) {
	rec := &ag.rec
	if a.closed || a.resetting[rec.IdeaID] || a.control[rec.IdeaID] != ag || ag.retired || ag.finishRequested ||
		ag.active || len(rec.Queue) > 0 || rec.Status != store.StatusIdle || rec.Context < a.opts.WarmHandoverMin {
		return
	}
	ag.finishRequested = true
	a.enqueueLocked(ag, store.Message{Handover: true, FinishWork: true, Text: warmReason})
}
