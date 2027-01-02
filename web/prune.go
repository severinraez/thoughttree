package web

import (
	"fmt"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// pruneListMax is how many agents each part of a pruneList names, so that the
// list fits into the window.
const pruneListMax = 12

// pruneList says what a prune button would remove. It shows beside the session
// bar while the user points at the button.
type pruneList struct {
	Waits  pruneNames // the agents that are waited for first
	Goes   pruneNames // those that have nothing to do
	Footer string
}

// pruneNames is a part of a pruneList. In the title, the hourglass comes between
// Title and Rest.
type pruneNames struct {
	Title, Rest string
	Agents      []agentView // at most pruneListMax
	More        int         // how many it leaves out
}

func newPruneNames(title, rest string, agents []agentView) pruneNames {
	n := min(len(agents), pruneListMax)
	return pruneNames{title, rest, agents[:n], len(agents) - n}
}

// setPrunable marks the agents that "Prune idle" would remove.
func (p *ideaPage) setPrunable(ids []string) {
	for i := range p.Idle {
		p.Idle[i].Prunable = slices.Contains(ids, p.Idle[i].ID)
	}
}

// Prunable returns how many agents "Prune idle" would remove.
func (p ideaPage) Prunable() int { return prunable(p.Idle) }

// Agents returns how many agents there are, which is what "Prune all" removes.
func (p ideaPage) Agents() int {
	n := len(p.Active) + len(p.Idle)
	if p.Control != nil {
		n++
	}
	return n
}

// Prunable returns how many of the group's agents "Prune idle" would remove.
func (g agentGroup) Prunable() int { return prunable(g.Inactive) }

func prunable(agents []agentView) (n int) {
	for _, a := range agents {
		if a.Prunable {
			n++
		}
	}
	return n
}

// KeepsWaiting reports whether "Prune all" waits for the agent.
func (v agentView) KeepsWaiting() bool {
	return v.Status == store.StatusRunning || v.Status == store.StatusSuspended
}

// PruneIdle returns the list for "Prune idle".
func (p ideaPage) PruneIdle() pruneList {
	var goes []agentView
	running, suspended := 0, 0
	for _, a := range p.others() {
		switch {
		case a.Prunable:
			goes = append(goes, a)
		case a.Status == store.StatusRunning:
			running++
		case a.Status == store.StatusSuspended:
			suspended++
		}
	}
	var stay []string
	if running > 0 {
		stay = append(stay, "the "+theAgents(running, "running"))
	}
	if suspended > 0 {
		stay = append(stay, "the "+theAgents(suspended, "suspended"))
	}
	if p.Control != nil {
		stay = append(stay, "the control agent")
	}
	l := pruneList{Goes: newPruneNames("Removes "+countAgents(len(goes), "idle"), "", goes)}
	switch n := len(stay); {
	case n == 1 && running+suspended < 2:
		l.Footer = stay[0] + " stays."
	case n == 1:
		l.Footer = stay[0] + " stay."
	case n > 1:
		l.Footer = strings.Join(stay[:n-1], ", ") + " and " + stay[n-1] + " stay."
	}
	if l.Footer != "" {
		l.Footer = "T" + l.Footer[1:] // each starts with "the"
	}
	return l
}

// PruneAll returns the list for "Prune all".
func (p ideaPage) PruneAll() pruneList {
	all := p.others()
	if p.Control != nil {
		all = slices.Insert(all, 0, *p.Control)
	}
	var waits, goes []agentView
	running := 0
	for _, a := range all {
		if !a.KeepsWaiting() {
			goes = append(goes, a)
			continue
		}
		waits = append(waits, a)
		if a.Status == store.StatusRunning {
			running++
		}
	}
	l := pruneList{Footer: "Your next input starts a new control agent."}
	if len(waits) == 0 {
		l.Goes = newPruneNames("Removes "+countAgents(len(goes), ""), "", goes)
		return l
	}
	suspended := len(waits) - running
	title, rest := fmt.Sprintf("Waits for %d running", running), plural(running, "agent")
	if running == 0 {
		title, rest = fmt.Sprintf("Waits for %d suspended", suspended), plural(suspended, "agent")
	} else if suspended > 0 {
		rest = "and " + countAgents(suspended, "suspended")
	}
	l.Waits = newPruneNames(title, rest, waits)
	then := "Then removes them"
	if len(waits) == 1 {
		then = "Then removes it"
	}
	if len(goes) > 0 {
		then += fmt.Sprintf(" and %d %s", len(goes), plural(len(goes), "other"))
	}
	l.Goes = newPruneNames(then, "", goes)
	return l
}

// others returns the agents but the current control agent, in the order of the bar.
func (p ideaPage) others() (agents []agentView) {
	for _, g := range p.AgentGroups() {
		agents = append(append(agents, g.Active...), g.Inactive...)
	}
	return agents
}

// countAgents returns for example "1 idle agent". kind may be empty.
func countAgents(n int, kind string) string {
	if kind != "" {
		kind += " "
	}
	return fmt.Sprintf("%d %s%s", n, kind, plural(n, "agent"))
}

// theAgents is what follows "the": "running agent" or "4 running agents".
func theAgents(n int, kind string) string {
	if n == 1 {
		return kind + " agent"
	}
	return countAgents(n, kind)
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// PruneName is the agent's name in a pruneList.
func (v agentView) PruneName() string {
	if v.Control && v.Prunable {
		return "Former control agent"
	}
	return v.Task
}

// Dot returns the class of the agent's dot in a pruneList, as its circle has it.
func (v agentView) Dot() string {
	c := v.RunnerColor
	if !v.byRunner {
		c = runners.Color{Active: "bg-sky-500", Inactive: "bg-stone-300"}
	}
	if v.Status == store.StatusRunning {
		return c.Active
	}
	return c.Inactive
}
