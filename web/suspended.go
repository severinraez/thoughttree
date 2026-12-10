package web

import (
	"fmt"
	"slices"

	"github.com/severinraez/thoughttree/store"
)

// suspendedView is the banner that asks whether the agents that were not done
// when the app stopped continue.
type suspendedView struct {
	IdeaID    string
	Agents    []suspendedAgent // the control agent first, then the oldest first
	Control   bool             // the control agent is among them
	Resumable bool             // at least one can be resumed
}

type suspendedAgent struct {
	ID, Task string
	State    string // for example "was working, 1 message waiting"
	Blocked  string // why it cannot be resumed now; empty if it can
}

// newSuspendedView returns the banner for an idea's agents, which are oldest
// first. blocked says why an agent cannot be resumed.
func newSuspendedView(ideaID string, agents []store.AgentRecord, blocked func(ideaID, agentID string) string) suspendedView {
	v := suspendedView{IdeaID: ideaID}
	for _, a := range agents {
		if a.Status != store.StatusSuspended {
			continue
		}
		s := suspendedAgent{ID: a.ID, Task: a.Task, State: unfinished(a), Blocked: blocked(ideaID, a.ID)}
		if s.Blocked == "" {
			v.Resumable = true
		}
		if a.Role == store.RoleControl {
			s.Task = "Control agent"
			v.Control = true
			v.Agents = slices.Insert(v.Agents, 0, s)
		} else {
			v.Agents = append(v.Agents, s)
		}
	}
	return v
}

// unfinished describes what a suspended agent still had to do.
func unfinished(a store.AgentRecord) string {
	working, waiting := a.Unfinished()
	messages := fmt.Sprintf("%d messages waiting", waiting)
	if waiting == 1 {
		messages = "1 message waiting"
	}
	switch {
	case working && waiting > 0:
		return "was working, " + messages
	case waiting > 0:
		return messages
	default:
		return "was working"
	}
}
