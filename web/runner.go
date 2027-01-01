package web

import (
	"slices"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// runnerSelect is the runner select in a composer: the runner the user
// chooses for a message (form field "runner"). Under a memo, runner.ts keeps
// the choice for the next messages; in the session bar, composer.ts sets it
// back to Preset once the message is sent.
type runnerSelect struct {
	// ID is the row's, which is live, so that a change of the idea's
	// runners reaches it: "runner-<memo>", or "runner-idea".
	ID string
	// Once is whether a choice is for one message only, as in the session
	// bar, rather than kept for the next ones.
	Once bool
	// Options are the runners the idea allows, in the configuration's
	// order. Empty when there is nothing to choose, so the row stays empty.
	Options []runnerLabel
	Preset  string
}

// runnerLabel is a runner's name in its colour, which is how the page names a
// runner in the selects, the agent chips and the agents' tooltips.
type runnerLabel struct {
	Name  string
	Color runners.Color // grey if the runner is not configured
}

func newRunnerLabel(cfg *runners.Config, name string) runnerLabel {
	if r, ok := cfg.Get(name); ok {
		return runnerLabel{name, r.Color}
	}
	return runnerLabel{name, unconfigured}
}

// Text returns the text colour class of the preset runner.
func (s runnerSelect) Text() string {
	for _, o := range s.Options {
		if o.Name == s.Preset {
			return o.Color.Text
		}
	}
	return ""
}

// runnerChoices are what the selects of an idea's page offer.
type runnerChoices struct {
	options []runnerLabel
	def     string // the idea's default; empty if it is not configured
}

// newRunnerChoices offers the allowed runners, as Backend.IdeaRunners
// returns them, with their colours from cfg. With fewer than two there is
// nothing to choose.
func newRunnerChoices(cfg *runners.Config, allowed []string, def string) runnerChoices {
	c := runnerChoices{def: def}
	if len(allowed) < 2 {
		return c
	}
	for _, name := range allowed {
		c.options = append(c.options, newRunnerLabel(cfg, name))
	}
	return c
}

func (c runnerChoices) allows(name string) bool {
	return slices.ContainsFunc(c.options, func(o runnerLabel) bool { return o.Name == name })
}

// forMemo is the select in a memo's composer, preset to the memo's
// runner, or to the idea's default if the idea no longer allows that one.
func (c runnerChoices) forMemo(memoID, memoRunner string) runnerSelect {
	s := runnerSelect{ID: "runner-" + memoID, Options: c.options}
	if r := store.RunnerOrHost(memoRunner); c.allows(r) {
		s.Preset = r
		return s
	}
	s.Preset = c.idea()
	return s
}

// forIdea is the select for the idea composer in the session bar, preset to
// the idea's default.
func (c runnerChoices) forIdea() runnerSelect {
	return runnerSelect{ID: "runner-idea", Once: true, Options: c.options, Preset: c.idea()}
}

// forDraft is the select for a new memo that the user adds on the canvas.
// newmemo.ts makes its ID unique.
func (c runnerChoices) forDraft() runnerSelect {
	s := c.forIdea()
	s.ID = "runner-draft"
	return s
}

// idea returns the runner the idea's work goes to without a choice: its
// default, or the first allowed runner if the default is not configured.
func (c runnerChoices) idea() string {
	if c.allows(c.def) || len(c.options) == 0 {
		return c.def
	}
	return c.options[0].Name
}
