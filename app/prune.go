package app

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/store"
)

// The user can prune an idea's idle agents: those that have nothing left to
// do. Their records, helpers and transcripts move to <idea>/dropped/<time>, as in a
// reset, and they leave the session bar. The control agent is told with its
// next message, as they can no longer be continued. Unlike a reset, it takes
// effect at once and the agents that are working stay.

// prunableLocked reports whether ag can be pruned: it has nothing to do and
// nothing waits for it. The idea's last control agent always stays: it is the
// current one, or a retired one whose summary the next one starts with, which
// a restart reads from its record.
func (a *App) prunableLocked(ag *agent) bool {
	rec := &ag.rec
	if ag.active || rec.Status == store.StatusRunning || rec.Status == store.StatusSuspended ||
		rec.Current != nil || len(rec.Queue) > 0 {
		return false
	}
	if rec.Role == store.RoleControl {
		return a.control[rec.IdeaID] != ag && a.lastControlLocked(rec.IdeaID) != ag
	}
	return true
}

// lastControlLocked returns the idea's control agent created last, retired or
// not; nil if there is none.
func (a *App) lastControlLocked(ideaID string) *agent {
	var last *agent
	for _, ag := range a.agents {
		if ag.rec.IdeaID != ideaID || ag.rec.Role != store.RoleControl {
			continue
		}
		if last == nil || ag.rec.Created.After(last.rec.Created) ||
			(ag.rec.Created.Equal(last.rec.Created) && ag.rec.ID > last.rec.ID) {
			last = ag
		}
	}
	return last
}

// Prunable returns the IDs of the idea's agents that PruneAgents would
// prune, and PruneAgent accepts; none during a reset.
func (a *App) Prunable(ideaID string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.resetting[ideaID] {
		return nil
	}
	var ids []string
	for _, ag := range a.agents {
		if ag.rec.IdeaID == ideaID && a.prunableLocked(ag) {
			ids = append(ids, ag.rec.ID)
		}
	}
	slices.Sort(ids)
	return ids
}

// PruneAgents prunes the idea's idle agents. It is refused during a reset,
// which drops all agents anyway. Pruning when there are none does nothing.
func (a *App) PruneAgents(ideaID string) error {
	return a.prune(ideaID, "")
}

// PruneAgent prunes one of the idea's agents, which must be idle. It is
// refused during a reset.
func (a *App) PruneAgent(ideaID, agentID string) error {
	if agentID == "" {
		return fmt.Errorf("app: prune agent: no agent: %w", store.ErrNotFound)
	}
	return a.prune(ideaID, agentID)
}

// prune prunes the idea's agent agentID, or all its idle agents if agentID
// is "".
func (a *App) prune(ideaID, agentID string) error {
	if _, err := a.st.Idea(ideaID); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return errClosed
	}
	if a.resetting[ideaID] {
		return errors.New("app: prune agents: all agents are being pruned already")
	}
	var prune []*agent
	if agentID != "" {
		ag, err := a.lookupLocked(ideaID, agentID)
		if err != nil {
			return err
		}
		if !a.prunableLocked(ag) {
			if ag.rec.Role == store.RoleControl {
				return fmt.Errorf("app: prune agent %s: the last control agent stays", agentID)
			}
			return fmt.Errorf("app: prune agent %s: it is not idle (status %s)", agentID, ag.rec.Status)
		}
		prune = []*agent{ag}
	} else {
		for _, ag := range a.agents {
			if ag.rec.IdeaID == ideaID && a.prunableLocked(ag) {
				prune = append(prune, ag)
			}
		}
	}
	if len(prune) == 0 {
		return nil
	}
	ids := make([]string, len(prune))
	for i, ag := range prune {
		ids[i] = ag.rec.ID
	}
	dir, err := a.st.PruneAgents(ideaID, ids)
	// Those moved before an error are gone from the store all the same.
	var pruned []store.PrunedAgent
	for _, ag := range prune {
		if _, serr := a.st.Agent(ideaID, ag.rec.ID); !errors.Is(serr, store.ErrNotFound) {
			continue
		}
		delete(a.tokens, ag.token)
		delete(a.agents, key(ideaID, ag.rec.ID))
		a.transcripts.forget(ideaID, ag.rec.ID)
		if ag.rec.Role == store.RoleSubagent {
			pruned = append(pruned, store.PrunedAgent{ID: ag.rec.ID, Task: ag.rec.Task})
		}
	}
	if nerr := a.st.NotePrunedAgents(ideaID, pruned); nerr != nil {
		log.Printf("app: note pruned agents of idea %s: %v", ideaID, nerr)
	}
	a.events.publish(ideaID)
	if err != nil {
		return fmt.Errorf("app: prune agents: %w", err)
	}
	log.Printf("app: pruned %d agents of idea %s; they are in %s", len(prune), ideaID, dir)
	return nil
}

// prunedNoteLocked tells a control agent which subagents the user pruned
// since a control agent of the idea was last told, to be put after a message.
// It is empty if there are none. They count as told from now on.
func (a *App) prunedNoteLocked(ideaID string) string {
	pruned, err := a.st.TakePrunedAgents(ideaID)
	if err != nil {
		log.Printf("app: pruned agents: %v", err)
		return ""
	}
	if len(pruned) == 0 {
		return ""
	}
	names := make([]string, len(pruned))
	for i, p := range pruned {
		names[i] = fmt.Sprintf("%s %q", p.ID, p.Task)
	}
	return `

[note from the app: pruned agents]
The user removed these idle subagents since your last message: ` + strings.Join(names, ", ") + `. They can no longer be continued. If a follow-up needs one of them, start a new agent with spawn_agent and give it what it needs, such as the memo it wrote.`
}
