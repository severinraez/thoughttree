package app

import (
	"cmp"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/store"
)

// checkEffort returns an error that lists the effort levels if level is not
// one of them.
func checkEffort(level string) error {
	if !slices.Contains(agents.EffortLevels, level) {
		return fmt.Errorf("effort %q is not allowed; choose from %s", level, strings.Join(agents.EffortLevels, ", "))
	}
	return nil
}

// IdeaEffort returns the effort levels of the idea's control agent and of its
// subagents for which none was chosen, with the app's default filled in.
func (a *App) IdeaEffort(ideaID string) (store.IdeaEffort, error) {
	idea, err := a.st.Idea(ideaID)
	if err != nil {
		return store.IdeaEffort{}, err
	}
	e := idea.Effort
	for _, level := range []*string{&e.Control, &e.Subagent} {
		// A level edited by hand that does not exist counts as none.
		if checkEffort(*level) != nil {
			*level = a.opts.Effort
		}
	}
	return e, nil
}

// SetIdeaEffort sets the effort level of the idea's control agent or of its
// subagents, depending on role, for the user. Empty means the app's default.
// It applies from each agent's next turn.
func (a *App) SetIdeaEffort(ideaID, role, level string) error {
	if level != "" {
		if err := checkEffort(level); err != nil {
			return err
		}
	}
	changed, err := a.st.SetIdeaEffort(ideaID, func(e *store.IdeaEffort) {
		if role == store.RoleControl {
			e.Control = level
		} else {
			e.Subagent = level
		}
	})
	if err != nil || !changed {
		return err
	}
	a.events.publish(ideaID)
	return nil
}

// SetAgentEffort sets the effort level of an agent, for the user; empty means
// the idea's. It applies from the agent's next turn. A control agent has no
// level of its own: this sets the idea's level for control agents.
func (a *App) SetAgentEffort(ideaID, agentID, level string) error {
	if level != "" {
		if err := checkEffort(level); err != nil {
			return err
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(ideaID, agentID)
	if err != nil {
		return err
	}
	if ag.rec.Role == store.RoleControl {
		return a.SetIdeaEffort(ideaID, store.RoleControl, level)
	}
	a.setEffortLocked(ag, level)
	return nil
}

// setEffortLocked stores the level chosen for a subagent.
func (a *App) setEffortLocked(ag *agent, level string) {
	if ag.rec.Effort != level {
		ag.rec.Effort = level
		a.saveLocked(ag)
	}
}

// useEffortLocked makes ag's next turn run at the effort level that counts
// for it now.
func (a *App) useEffortLocked(ag *agent) {
	idea, err := a.IdeaEffort(ag.rec.IdeaID)
	if err != nil {
		log.Printf("app: effort of agent %s: %v", ag.rec.ID, err)
	}
	level := cmp.Or(ag.rec.Effort, defaultEffort(idea, ag.rec.Role), a.opts.Effort)
	if ag.cfg.Effort == level {
		return
	}
	ag.cfg.Effort = level
	if ag.sess != nil {
		// The session has the settings it was opened with.
		ag.sess = a.starter.Resume(ag.cfg, ag.sess.ID())
	}
}

// defaultEffort returns the level in e for agents with the given role.
func defaultEffort(e store.IdeaEffort, role string) string {
	if role == store.RoleControl {
		return e.Control
	}
	return e.Subagent
}
