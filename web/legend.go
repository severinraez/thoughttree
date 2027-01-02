package web

import (
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// The agent bar is colour-coded by runner (81ed729a): each agent's circle is in
// its runner's colour, full while it runs and pale otherwise. The bar groups the
// agents by runner, and names the runner, with its state, below its agents. With
// only host configured, there is one group without a name, in host's colour.

// runnerView is a runner in the agent bar.
type runnerView struct {
	runners.IdeaRunner
	IdeaID string
}

// unconfigured is the colour of a runner that runners.json no longer lists.
// The class names are written out so that Tailwind finds them.
var unconfigured = runners.Color{
	Hue: "stone", Active: "bg-stone-500 dark:bg-stone-400", Inactive: "bg-stone-200", InactiveText: "text-stone-700",
	Text: "text-stone-500", Stroke: "stroke-stone-500", Border: "border-stone-400",
}

// hostColor is the colour of host, which is always the same.
var hostColor = func() runners.Color {
	host, _ := runners.Default().Get(runners.HostName)
	return host.Color
}()

// Col returns the runner's colour, grey if it is not configured. The runner
// without a name is host (see AgentGroups).
func (r runnerView) Col() runners.Color {
	if r.Name == "" {
		return hostColor
	}
	if !r.Configured {
		return unconfigured
	}
	return r.Color
}

// StateLabel is the runner's state as the legend's popover names it.
func (r runnerView) StateLabel() string {
	switch {
	case !r.Configured:
		return "not configured"
	case r.Stopping:
		return "stopping"
	case r.Host:
		return "this machine"
	case r.Status.State == runners.StateNone:
		return "no state"
	}
	return string(r.Status.State)
}

// Title is what hovering the legend entry shows without the popover, for
// screen readers and as the entry's label: "devvm: connected, 2 running".
func (r runnerView) Title() string {
	s := r.Name + ": " + r.StateLabel()
	if r.Running > 0 {
		s += fmt.Sprintf(", %d running", r.Running)
	}
	return s
}

// StopQuestion is what the Stop button asks before it stops the runner.
func (r runnerView) StopQuestion() string {
	q := fmt.Sprintf("Stop runner %s? This runs its stop command (which may shut down its machine)", r.Name)
	switch r.Running {
	case 0:
		q += ". No agents are running on it."
	case 1:
		q += " and ends the 1 agent running on it."
	default:
		q += fmt.Sprintf(" and ends the %d agents running on it.", r.Running)
	}
	return q + " The next agent on it starts it again."
}

// agentGroup is the part of the agent bar with the agents on a runner.
type agentGroup struct {
	runnerView
	Active   []agentView // the running ones, the latest first
	Inactive []agentView // the others, the latest first
}

// AgentGroups returns the groups of the agent bar, in the legend's order. With
// only host, there is one, whose runner has no name. The control agent is in
// none of them, as it has its own place.
func (p ideaPage) AgentGroups() []agentGroup {
	rs := p.Legend
	if len(rs) == 0 {
		rs = []runnerView{{IdeaID: p.Idea.ID}}
	}
	var groups []agentGroup
	for _, r := range rs {
		if g := p.agentsOn(r); len(g.Active)+len(g.Inactive) > 0 {
			groups = append(groups, g)
		}
	}
	return groups
}

// barBadge stands for running agents at the edge of the session bar while the
// bar is out of view: for the control agent, or for those on a runner.
type barBadge struct {
	Control bool
	Runner  string // as in the agentGroup; empty for the control agent
	Color   string // the class of its background
	Count   int    // the runner's running agents; 0 for the control agent
}

// BarBadges returns the badges from top to bottom. Who has no running agents
// has none.
func (p ideaPage) BarBadges() []barBadge {
	var badges []barBadge
	if p.Control != nil && p.Control.Status == store.StatusRunning {
		badges = append(badges, barBadge{Control: true, Color: p.Control.activeColor()})
	}
	for _, g := range p.AgentGroups() {
		if len(g.Active) > 0 {
			badges = append(badges, barBadge{Runner: g.Name, Color: g.Active[0].activeColor(), Count: len(g.Active)})
		}
	}
	return badges
}

// UnusedRunners returns the runners without agents.
func (p ideaPage) UnusedRunners() []runnerView {
	return slices.DeleteFunc(slices.Clone(p.Legend), func(r runnerView) bool {
		g := p.agentsOn(r)
		return len(g.Active)+len(g.Inactive) > 0
	})
}

// agentsOn returns the group of a runner. One without a name has all agents.
func (p ideaPage) agentsOn(r runnerView) agentGroup {
	on := func(agents []agentView) (found []agentView) {
		for _, a := range agents {
			if r.Name == "" || a.Runner == r.Name {
				found = append(found, a)
			}
		}
		return found
	}
	return agentGroup{r, on(p.Active), on(p.Idle)}
}

// setLegend puts the runners into the page's legend and colours the agents
// by runner. Without runners (only host configured) the bar names none, and the
// agents keep host's colour.
func (p *ideaPage) setLegend(states []runners.IdeaRunner) {
	if len(states) == 0 {
		return
	}
	for _, st := range states {
		p.Legend = append(p.Legend, runnerView{IdeaRunner: st, IdeaID: p.Idea.ID})
	}
	if p.Control != nil {
		p.Control.colour(states)
	}
	for i := range p.Active {
		p.Active[i].colour(states)
	}
	for i := range p.Idle {
		p.Idle[i].colour(states)
	}
}

// colour gives the agent its runner's colour from the legend's runners, if
// there are any.
func (a *agentView) colour(states []runners.IdeaRunner) {
	if len(states) == 0 {
		return
	}
	a.byRunner = true
	r := runnerView{IdeaRunner: runners.IdeaRunner{Name: a.Runner}} // grey if missing, which cannot happen
	for _, st := range states {
		if st.Name == a.Runner {
			r.IdeaRunner = st
		}
	}
	a.RunnerColor = r.Col()
}

// Circle returns the classes of the agent's circle: its runner's colour, full
// while it runs and pale otherwise, or a dashed empty circle while it waits
// for its runner to start. Finished and failed agents differ only by the
// colour of their arc (81ed729a). Helpers have no runner's colour: theirs is
// sky while it runs, and tinted by its status otherwise.
func (a agentView) Circle() string {
	if a.RunnerColor.Hue == "" {
		switch a.Status {
		case store.StatusRunning:
			return "animate-breathe bg-sky-500 text-white motion-reduce:animate-none"
		case store.StatusFinished:
			return "bg-emerald-50 text-emerald-700"
		case store.StatusFailed:
			return "bg-red-50 text-red-700"
		case store.StatusSuspended:
			return "bg-amber-100 text-amber-800"
		}
		return "bg-stone-100 text-stone-500"
	}
	c := a.RunnerColor
	switch {
	case a.Waiting:
		return "border-2 border-dashed bg-surface " + c.Border + " " + c.Text
	case a.Status == store.StatusRunning:
		return "animate-breathe text-white motion-reduce:animate-none " + c.Active
	}
	return c.Inactive + " " + c.InactiveText
}

// activeColor returns the class of the background of a running agent's circle.
func (a agentView) activeColor() string { return a.RunnerColor.Active }

// ArcColor returns the class of the used part of the agent's context arc,
// which shows its status: amber near the limit, the runner's colour (sky for
// a helper) while it runs, green when finished, red when failed, grey otherwise.
func (a agentView) ArcColor() string {
	switch {
	case a.Context.Near():
		return "stroke-amber-500"
	case a.Status == store.StatusRunning && a.RunnerColor.Hue != "":
		return a.RunnerColor.Stroke
	case a.Status == store.StatusRunning:
		return "stroke-sky-500"
	case a.Status == store.StatusFinished:
		return "stroke-emerald-500"
	case a.Status == store.StatusFailed:
		return "stroke-red-400"
	}
	return "stroke-stone-400"
}

// ByRunner reports whether there are runners to tell apart, so that the
// tooltip names the agent's runner.
func (a agentView) ByRunner() bool { return a.byRunner }

// RunnerLabel is the name of its runner for the tooltip.
func (a agentView) RunnerLabel() runnerLabel { return runnerLabel{a.Runner, a.RunnerColor} }

// stopRunner stops a runner for the user, once they confirmed it: it ends
// the agents running on it and runs its stop command. Only by POST, so that
// neither a link nor a reload can stop a machine.
func (s *server) stopRunner(w http.ResponseWriter, r *http.Request) {
	id, name := r.PathValue("id"), r.PathValue("runner")
	if _, err := s.b.Idea(id); err != nil {
		s.fail(w, err)
		return
	}
	if err := s.b.StopRunner(name); err != nil {
		if errors.Is(err, runners.ErrNoSuchRunner) {
			s.fail(w, badMessage{status: http.StatusNotFound, text: fmt.Sprintf("There is no runner %q that can be stopped.", name)})
			return
		}
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, ideaURL(id), http.StatusSeeOther)
}
