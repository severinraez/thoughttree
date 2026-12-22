package app

import (
	"cmp"
	"slices"
	"sync"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/store"
)

// Doing is what a running agent is doing, so that the control agent can tell
// one that waits for a long command from one that is stuck.
type Doing struct {
	// TurnStarted is when its turn began.
	TurnStarted time.Time
	// LastActivity is when claude last reported anything: text, thinking, a
	// tool call or its result, or a command that started or ended in the
	// background.
	LastActivity time.Time
	// Running are the tool calls under way and the background commands, the
	// oldest first.
	Running []RunningCall
}

// RunningCall is a tool call that has not returned yet, or a command in the
// background.
type RunningCall struct {
	Tool       string // empty for a background command
	Action     string // the command, the file or the like in one line; of a background command its description
	Since      time.Time
	Background bool
	Helper     bool // a helper in the background, not a command
}

// doing follows the events of an agent's running turn. It has a lock of its
// own, as events come with every piece of text.
type doing struct {
	mu         sync.Mutex
	last       time.Time
	calls      map[string]RunningCall // by tool use ID
	background []RunningCall
	waiting    bool // it has answered and only waits for the background
}

// start begins a turn.
func (d *doing) start(now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.last, d.calls, d.background, d.waiting = now, make(map[string]RunningCall), nil, false
}

// event notes an event of the turn.
func (d *doing) event(e agents.Event, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.last = now
	if e.Helper != "" {
		return // the agent's own call of the Agent tool is listed
	}
	switch e.Kind {
	case agents.EventToolUse:
		if !e.Partial && d.calls != nil {
			d.calls[e.ToolID] = RunningCall{Tool: e.Tool, Action: actionLine(e.Input), Since: now}
		}
	case agents.EventToolResult:
		delete(d.calls, e.ToolID)
	case agents.EventWaiting:
		d.waiting = e.Waiting
	case agents.EventTasks:
		d.background = nil
		for _, t := range e.Tasks {
			since := t.Start
			if since.IsZero() {
				since = now
			}
			d.background = append(d.background, RunningCall{Action: cut(oneLine(t.Description), 500), Since: since, Background: true, Helper: t.Helper})
		}
	}
}

// waits reports whether the agent has answered and only waits for what it has
// running in the background.
func (d *doing) waits() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.waiting
}

func (d *doing) snapshot() (last time.Time, running []RunningCall) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.calls {
		running = append(running, c)
	}
	running = append(running, d.background...)
	slices.SortFunc(running, func(x, y RunningCall) int {
		return cmp.Or(x.Since.Compare(y.Since), cmp.Compare(x.Action, y.Action))
	})
	return d.last, running
}

// Doing returns what the running agents of the caller's idea are doing, by
// agent ID. An agent without a turn under way is not in it.
func (a *App) Doing(c Caller) map[string]Doing {
	a.mu.Lock()
	defer a.mu.Unlock()
	m := make(map[string]Doing)
	for _, ag := range a.agents {
		if ag.rec.IdeaID != c.IdeaID || ag.rec.Current == nil || ag.rec.Status != store.StatusRunning {
			continue
		}
		last, running := ag.doing.snapshot()
		m[ag.rec.ID] = Doing{TurnStarted: ag.turn, LastActivity: last, Running: running}
	}
	return m
}

// BackgroundCommands returns the commands that an agent has running in the
// background, the oldest first. Its helpers are left out: Helpers has them.
func (a *App) BackgroundCommands(ideaID, agentID string) ([]agents.Task, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(ideaID, agentID)
	if err != nil {
		return nil, err
	}
	if ag.rec.Current == nil || ag.rec.Status != store.StatusRunning {
		return nil, nil
	}
	_, running := ag.doing.snapshot()
	var tasks []agents.Task
	for _, c := range running {
		if c.Background && !c.Helper {
			tasks = append(tasks, agents.Task{Description: c.Action, Start: c.Since})
		}
	}
	return tasks, nil
}
