package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// RunnerStopper is a RunnerExecutor that the user can stop with Stop
// runner: it ends the connection, failing the agents running on the runner,
// and runs the runner's stop command. The next spawn starts it again.
type RunnerStopper interface {
	Stop(ctx context.Context) error
}

// stopTimeout bounds StopRunner: the runner's processes are interrupted,
// then its stop command runs, which has a timeout of its own (120 s).
const stopTimeout = 150 * time.Second

// IdeaRunnerStates returns the runners an idea's agent bar lists: the ones the
// idea allows, in the order of runners.json (host first), then those that
// only the idea's agents still run on. Empty if only host is configured:
// then the bar has no legend.
func (a *App) IdeaRunnerStates(ideaID string) ([]runners.IdeaRunner, error) {
	if !a.multiRunner() {
		return nil, nil
	}
	idea, err := a.st.Idea(ideaID)
	if err != nil {
		return nil, err
	}
	recs, err := a.st.Agents(ideaID)
	if err != nil {
		return nil, err
	}
	allowed := idea.Runners.AllowedOrHost()
	def := idea.Runners.DefaultOrHost()
	var used []string // the runners of the idea's subagents
	for _, rec := range recs {
		if rec.Role != store.RoleSubagent {
			continue
		}
		if n := store.RunnerOrHost(rec.Runner); !slices.Contains(used, n) {
			used = append(used, n)
		}
	}

	var names []string
	cfg := a.runnersCfg()
	for _, r := range cfg.Runners() {
		if slices.Contains(allowed, r.Name) {
			names = append(names, r.Name)
		}
	}
	for _, n := range allowed {
		if !slices.Contains(names, n) { // allowed, but no longer configured
			names = append(names, n)
		}
	}
	for _, r := range cfg.Runners() {
		if slices.Contains(used, r.Name) && !slices.Contains(names, r.Name) {
			names = append(names, r.Name)
		}
	}
	for _, n := range used {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}

	running := a.runningByRunner()
	a.mu.Lock()
	stopping := maps.Clone(a.stopping)
	a.mu.Unlock()
	out := make([]runners.IdeaRunner, 0, len(names))
	for _, n := range names {
		v := runners.IdeaRunner{
			Name:     n,
			Allowed:  slices.Contains(allowed, n),
			Default:  n == def,
			Running:  running[n],
			Stopping: stopping[n],
		}
		if r, ok := cfg.Get(n); ok {
			v.Configured, v.Description, v.Color = true, r.Description, r.Color
			v.Host = r.Type == runners.TypeHost
		}
		if v.Configured && !v.Host {
			v.Status = a.RunnerStatus(n)
			_, v.Stoppable = a.opts.Executors[n].(RunnerStopper)
		}
		out = append(out, v)
	}
	return out, nil
}

// runningByRunner counts the running subagents of all ideas by runner.
func (a *App) runningByRunner() map[string]int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := map[string]int{}
	for _, ag := range a.agents {
		if ag.rec.Role == store.RoleSubagent && ag.rec.Status == store.StatusRunning {
			n[store.RunnerOrHost(ag.rec.Runner)]++
		}
	}
	return n
}

// StopRunner stops a runner for the user: it ends the connection, which
// fails the agents running on it, and always runs the runner's stop command,
// whether or not this app started the runner. It returns once the stop
// command is done, with its error. The next spawn on the runner starts it
// again.
func (a *App) StopRunner(name string) error {
	ex, canStop := a.opts.Executors[name].(RunnerStopper)
	if _, ok := a.runnersCfg().Get(name); !ok || !canStop {
		return fmt.Errorf("%w: %q", runners.ErrNoSuchRunner, name)
	}
	a.mu.Lock()
	if a.stopping[name] {
		a.mu.Unlock()
		return nil // already being stopped
	}
	if a.stopping == nil {
		a.stopping = map[string]bool{}
	}
	a.stopping[name] = true
	a.mu.Unlock()
	a.events.publishAll()
	defer func() {
		a.mu.Lock()
		delete(a.stopping, name)
		a.mu.Unlock()
		a.events.publishAll()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	if err := ex.Stop(ctx); err != nil {
		return fmt.Errorf("runner %s: stop: %w", name, err)
	}
	return nil
}
