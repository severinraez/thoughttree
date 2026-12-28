package app

import (
	"errors"
	"fmt"
	"log"
	"slices"

	"github.com/severinraez/thoughttree/store"
)

// The user can reset the agents of an idea: start over with a new control
// agent. Agents in the middle of a turn finish it first, and the old control
// agent puts their results into memos. Once no agent of the idea is working or
// suspended any more, all its agents are archived, and the next input starts a
// new control agent with its first prompt. Until then the idea takes no input.

// ErrResetting refuses input while the idea's agents are being reset.
var ErrResetting = store.ErrResetting

// errResettingTool refuses new work to the old control agent during a reset.
var errResettingTool = errors.New("the user is resetting the agents. Results that arrive are in memos already or need putting into one, but start no new work")

// resettingNote follows each message to the control agent during a reset.
const resettingNote = `

[note from the app: the user is resetting the agents]
Handle this message, but start no new work: spawn_agent and send_to_agent are refused. You will be shut down when the remaining agents are done.`

// ResetAgents starts a reset of the idea's agents. Queued messages that no
// agent has started on are dropped, except reports to the control agent;
// turns in progress go on. Suspended agents stay suspended until the user
// resumes them or leaves them stopped. Starting a reset that is already
// running does nothing.
func (a *App) ResetAgents(ideaID string) error {
	if _, err := a.st.Idea(ideaID); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return errClosed
	}
	if a.resetting[ideaID] {
		return nil
	}
	if err := a.st.SetResetting(ideaID, true); err != nil {
		return fmt.Errorf("app: reset agents: %w", err)
	}
	a.resetting[ideaID] = true
	for _, ag := range a.agents {
		if ag.rec.IdeaID != ideaID || ag.rec.Status == store.StatusSuspended || len(ag.rec.Queue) == 0 {
			continue
		}
		rec := &ag.rec
		had := ag.rec.OpenInputs()
		defer func() { a.settleLocked(ag, had, store.InputStopped) }() // once all queues are cut
		if rec.Role == store.RoleSubagent {
			rec.Queue = nil
		} else {
			// User inputs stay on their memos; "finish work" is not needed.
			rec.Queue = slices.DeleteFunc(rec.Queue, func(m store.Message) bool { return m.FinishWork || m.Input })
			ag.finishRequested = false
		}
		if len(rec.Queue) == 0 && rec.Current == nil && rec.Status == store.StatusRunning {
			// Its mailbox had not started on the queue yet; it stops when it does.
			if rec.Role == store.RoleSubagent {
				rec.Status = store.StatusCancelled
			} else {
				rec.Status = store.StatusIdle
			}
		}
		a.saveLocked(ag)
	}
	a.finishResetLocked(ideaID)
	a.events.publish(ideaID)
	return nil
}

// Resetting reports whether the idea's agents are being reset, and how many
// agents the reset waits for: those that are working or suspended.
func (a *App) Resetting(ideaID string) (waiting int, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.resetting[ideaID] {
		return 0, false
	}
	return len(a.resetWaitingLocked(ideaID)), true
}

func (a *App) resetWaitingLocked(ideaID string) []*agent {
	var ags []*agent
	for _, ag := range a.agents {
		if ag.rec.IdeaID == ideaID && (ag.active || ag.rec.Status == store.StatusRunning || ag.rec.Status == store.StatusSuspended) {
			ags = append(ags, ag)
		}
	}
	return ags
}

// ForceCancelAgent ends an agent of the idea at once during a reset, so that
// the reset need not wait for it. Unlike CancelAgent, it works on suspended
// agents and the control agent too, and nobody is told: what the agent was
// doing is lost.
func (a *App) ForceCancelAgent(ideaID, agentID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(ideaID, agentID)
	if err != nil {
		return err
	}
	if !a.resetting[ideaID] {
		return errors.New("app: force cancel: only during a reset of the agents")
	}
	ag.rec.Changes = nil // nobody is told
	switch {
	case ag.rec.Status == store.StatusSuspended:
		had := ag.rec.OpenInputs()
		defer func() { a.settleLocked(ag, had, store.InputStopped) }()
		ag.rec.Current, ag.rec.Read, ag.rec.Queue = nil, nil, nil
		ag.rec.Status = store.StatusCancelled
		ag.finishRequested = false
		a.saveLocked(ag)
	case a.cancelLocked(ag):
		ag.finishRequested = false
	}
	a.finishResetLocked(ideaID)
	return nil
}

// finishResetLocked ends a reset of the idea if no agent of it is working or
// suspended any more: it archives all the idea's agents and forgets them, so
// that the next input starts a new control agent. It is called wherever an
// agent may have become done.
func (a *App) finishResetLocked(ideaID string) {
	if !a.resetting[ideaID] || a.closed || len(a.resetWaitingLocked(ideaID)) > 0 {
		return
	}
	has := false
	for _, ag := range a.agents {
		has = has || ag.rec.IdeaID == ideaID
	}
	if has {
		dir, err := a.st.ArchiveAgents(ideaID)
		if err != nil {
			// Stay in the reset: it is tried again after a restart.
			log.Printf("app: archive agents of idea %s: %v", ideaID, err)
			return
		}
		log.Printf("app: reset the agents of idea %s; the old ones are in %s", ideaID, dir)
	}
	for k, ag := range a.agents {
		if ag.rec.IdeaID == ideaID {
			delete(a.tokens, ag.token)
			delete(a.agents, k)
		}
	}
	delete(a.control, ideaID)
	delete(a.summaries, ideaID)
	// The next control agent starts afresh and knows none of the old agents.
	if _, err := a.st.TakePrunedAgents(ideaID); err != nil {
		log.Printf("app: end reset of idea %s: %v", ideaID, err)
	}
	if err := a.st.SetResetting(ideaID, false); err != nil {
		log.Printf("app: end reset of idea %s: %v", ideaID, err)
	}
	delete(a.resetting, ideaID)
	a.events.publish(ideaID)
}
