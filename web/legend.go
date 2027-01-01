package web

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// The agent bar is colour-coded by runner (81ed729a) once runners other than
// host are configured: each agent's circle is in its runner's colour, full
// while it runs and pale otherwise. The agents are grouped by runner, and an
// entry below each group names the runner with its state. With only host, the bar looks as it
// did before runners existed.

// runnerView is a runner's entry in the agent bar.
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

// Col returns the runner's colour, grey if it is not configured.
func (r runnerView) Col() runners.Color {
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

// setLegend puts the runners into the page's legend and colours the agents
// by runner. Without runners (only host configured) it leaves the bar as it
// was.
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

// agentGroup is a section of the agent bar: the agents on a runner, or all of
// them, with a runnerView without a name, if only host is configured.
type agentGroup struct {
	runnerView
	Active   []agentView // the running ones, the latest first
	Inactive []agentView // the others, the latest first; the bar only counts them until pointed at
}

// AgentGroups returns the sections that have agents, in the legend's order.
// The control agent is not in them: it has its own place.
func (p ideaPage) AgentGroups() []agentGroup {
	var gs []agentGroup
	if len(p.Legend) == 0 && len(p.Active)+len(p.Idle) > 0 {
		return []agentGroup{{Active: p.Active, Inactive: p.Idle}}
	}
	for _, r := range p.Legend {
		g := agentGroup{r, agentsOn(p.Active, r.Name), agentsOn(p.Idle, r.Name)}
		if len(g.Active)+len(g.Inactive) > 0 {
			gs = append(gs, g)
		}
	}
	return gs
}

// UnusedRunners returns the runners without agents, in the legend's order.
func (p ideaPage) UnusedRunners() []runnerView {
	var rs []runnerView
	for _, r := range p.Legend {
		if len(agentsOn(p.Active, r.Name))+len(agentsOn(p.Idle, r.Name)) == 0 {
			rs = append(rs, r)
		}
	}
	return rs
}

func agentsOn(agents []agentView, runner string) []agentView {
	var as []agentView
	for _, a := range agents {
		if a.Runner == runner {
			as = append(as, a)
		}
	}
	return as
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

// Circle returns the classes of the agent's circle. By runner: its runner's
// colour, full while it runs and pale otherwise, or a dashed empty circle
// while it waits for its runner to start. Finished and failed agents differ
// only by the colour of their arc (81ed729a). Without runners, as before:
// sky while it runs, tinted by its status otherwise.
func (a agentView) Circle() string {
	if !a.byRunner {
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

// ArcColor returns the class of the used part of the agent's context arc,
// which shows its status: amber near the limit, the runner's colour while
// it runs, green when finished, red when failed, grey otherwise.
func (a agentView) ArcColor() string {
	switch {
	case a.Context.Near():
		return "stroke-amber-500"
	case a.Status == store.StatusRunning && a.byRunner:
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

// ByRunner reports whether the bar is colour-coded by runner, so that the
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
