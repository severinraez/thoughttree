package web

import (
	"slices"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// runnerSelect is the runner select under a composer: the runner the user
// chooses for one message (form field "runner"). composer.ts sets it back to
// Preset once the message is sent.
type runnerSelect struct {
	// ID is the row's, which is live, so that a change of the idea's
	// runners reaches it: "runner-<memo>", or "runner-idea".
	ID string
	// Form is the form the select belongs to when it stands outside it, as
	// in the session bar; empty if it stands in its form.
	Form string
	// Options are the runners the idea allows, in the configuration's
	// order. Empty when there is nothing to choose, so the row stays empty.
	Options []runnerOption
	Preset  string
	// Note says what the preset is, for example "the memo's runner"; it is
	// shown while the preset is chosen.
	Note string
}

type runnerOption struct {
	Name string
	Dot  string // the background class of the dot before the name
}

// Dot returns the dot class of the preset runner.
func (s runnerSelect) Dot() string {
	for _, o := range s.Options {
		if o.Name == s.Preset {
			return o.Dot
		}
	}
	return ""
}

// runnerChoices are what the selects of an idea's page offer.
type runnerChoices struct {
	options []runnerOption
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
		o := runnerOption{Name: name}
		if r, ok := cfg.Get(name); ok {
			o.Dot = r.Color.Active
		}
		c.options = append(c.options, o)
	}
	return c
}

func (c runnerChoices) allows(name string) bool {
	return slices.ContainsFunc(c.options, func(o runnerOption) bool { return o.Name == name })
}

// forMemo is the select under a memo's composer, preset to the memo's
// runner, or to the idea's default if the idea no longer allows that one.
func (c runnerChoices) forMemo(memoID, memoRunner string) runnerSelect {
	s := runnerSelect{ID: "runner-" + memoID, Options: c.options}
	if r := store.RunnerOrHost(memoRunner); c.allows(r) {
		s.Preset, s.Note = r, "the memo's runner"
		return s
	}
	s.Preset = c.idea()
	if s.Preset == c.def {
		s.Note = "the idea's default"
	}
	return s
}

// forIdea is the select for the idea composer in the session bar, preset to
// the idea's default.
func (c runnerChoices) forIdea(form string) runnerSelect {
	// No note: the bar has no room for it, and the title says it.
	return runnerSelect{ID: "runner-idea", Form: form, Options: c.options, Preset: c.idea()}
}

// idea returns the runner the idea's work goes to without a choice: its
// default, or the first allowed runner if the default is not configured.
func (c runnerChoices) idea() string {
	if c.allows(c.def) || len(c.options) == 0 {
		return c.def
	}
	return c.options[0].Name
}
