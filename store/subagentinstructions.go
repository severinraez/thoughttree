package store

import (
	"fmt"
	"slices"
)

// SubagentInstructions is a text of the user's for the subagents on some
// runners of an idea.
type SubagentInstructions struct {
	ID string `json:"id"`
	// All says that they are for every runner, whichever there are. Runners
	// is then empty.
	All bool `json:"all,omitempty"`
	// Runners names the runners they are for.
	Runners []string `json:"runners,omitempty"`
	Text    string   `json:"text"` // Markdown
}

// For reports whether the instructions are for subagents on runner.
func (in SubagentInstructions) For(runner string) bool {
	return in.All || slices.Contains(in.Runners, RunnerOrHost(runner))
}

// SortedSubagentInstructions returns the idea's instructions for subagents:
// first those for all runners, then the others, each in the order they were
// added.
func (i Idea) SortedSubagentInstructions() []SubagentInstructions {
	var all, some []SubagentInstructions
	for _, in := range i.SubagentInstructions {
		if in.All {
			all = append(all, in)
		} else {
			some = append(some, in)
		}
	}
	return append(all, some...)
}

// SetSubagentInstructions stores in with an idea, unchecked: in the place of
// those with its ID, or as new ones if it has none. It reports whether
// anything changed.
func (s *Store) SetSubagentInstructions(ideaID string, in SubagentInstructions) (bool, error) {
	in.Runners = slices.Clone(in.Runners)
	add := in.ID == ""
	if add {
		id, err := newID()
		if err != nil {
			return false, err
		}
		in.ID = id
	}
	found := add
	changed, err := s.changeIdea(ideaID, func(idea *Idea) bool {
		if add {
			idea.SubagentInstructions = append(idea.SubagentInstructions, in)
			return true
		}
		i := slices.IndexFunc(idea.SubagentInstructions, func(o SubagentInstructions) bool { return o.ID == in.ID })
		if i < 0 {
			return false
		}
		found = true
		old := idea.SubagentInstructions[i]
		if old.All == in.All && old.Text == in.Text && slices.Equal(old.Runners, in.Runners) {
			return false
		}
		idea.SubagentInstructions[i] = in
		return true
	})
	if err == nil && !found {
		err = fmt.Errorf("subagent instructions %s: %w", in.ID, ErrNotFound)
	}
	return changed, err
}

// DeleteSubagentInstructions removes instructions for subagents from an idea.
// It reports whether there were any with that ID.
func (s *Store) DeleteSubagentInstructions(ideaID, id string) (bool, error) {
	return s.changeIdea(ideaID, func(idea *Idea) bool {
		before := len(idea.SubagentInstructions)
		idea.SubagentInstructions = slices.DeleteFunc(idea.SubagentInstructions, func(in SubagentInstructions) bool { return in.ID == id })
		return len(idea.SubagentInstructions) != before
	})
}
