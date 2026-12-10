package app

import (
	"slices"
	"sync"
	"time"

	"github.com/severinraez/thoughttree/agents"
)

// callsMaxAge is how long finished model calls are remembered. The graph of
// the token rate (web/rate.go) shows as much.
const callsMaxAge = time.Hour

// calls holds the latest model calls of each idea, of all its agents. They are
// not stored, so they are gone after a restart.
type calls struct {
	mu     sync.Mutex
	byIdea map[string][]agents.Call
}

// old reports whether a call is no longer remembered.
func old(c agents.Call) bool { return time.Since(c.End) > callsMaxAge }

// Calls returns the model calls that the idea's agents finished in the last
// hour, including those of turns that were cancelled later.
func (a *App) Calls(ideaID string) []agents.Call {
	a.calls.mu.Lock()
	defer a.calls.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(a.calls.byIdea[ideaID]), old)
}

// addCall notes a model call that an agent of the idea finished.
func (a *App) addCall(ideaID string, c agents.Call) {
	a.calls.mu.Lock()
	if a.calls.byIdea == nil {
		a.calls.byIdea = make(map[string][]agents.Call)
	}
	a.calls.byIdea[ideaID] = append(slices.DeleteFunc(a.calls.byIdea[ideaID], old), c)
	a.calls.mu.Unlock()
	a.events.publish(ideaID)
}
