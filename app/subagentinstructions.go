package app

import (
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/store"
)

// subagentInstructionsHead starts the user's instructions in a subagent's
// system prompt.
const subagentInstructionsHead = "## The user's instructions for subagents\n\nThe user gave these for all tasks in this idea. Where the user's input in your task says otherwise, the input counts."

// SetSubagentInstructions sets a text of the user's for an idea's subagents:
// in replaces the one with its ID, or is added if it has none. It must have a
// text, and be for all runners or name at least one. A runner must be
// configured, unless the text was for it already. Subagents are told with
// their next prompt. Errors about the runners wrap ErrRunnerNotAllowed.
func (a *App) SetSubagentInstructions(ideaID string, in store.SubagentInstructions) error {
	idea, err := a.st.Idea(ideaID)
	if err != nil {
		return err
	}
	in.Text = strings.TrimSpace(in.Text)
	if in.Text == "" {
		return store.ErrNoInstructions
	}
	var before []string
	for _, old := range idea.SubagentInstructions {
		if old.ID == in.ID {
			before = old.Runners
		}
	}
	if in.Runners, err = a.cleanInstructionRunners(before, in); err != nil {
		return err
	}
	changed, err := a.st.SetSubagentInstructions(ideaID, in)
	if err != nil || !changed {
		return err
	}
	a.events.publish(ideaID)
	return nil
}

// cleanInstructionRunners checks the runners of in by the rules of
// SetSubagentInstructions, where before are those the text was for so far, and
// returns them as stored: without duplicates, and none for all runners.
func (a *App) cleanInstructionRunners(before []string, in store.SubagentInstructions) ([]string, error) {
	if in.All {
		return nil, nil
	}
	var clean []string
	for _, n := range in.Runners {
		if slices.Contains(clean, n) {
			continue
		}
		if _, ok := a.runnersCfg().Get(n); !ok && !slices.Contains(before, n) {
			return nil, fmt.Errorf("%w: runner %q is not configured", ErrRunnerNotAllowed, n)
		}
		clean = append(clean, n)
	}
	if len(clean) == 0 {
		return nil, fmt.Errorf("%w: choose at least one runner", ErrRunnerNotAllowed)
	}
	return clean, nil
}

// DeleteSubagentInstructions removes a text of the user's for an idea's
// subagents. It is no error if there is none with that ID.
func (a *App) DeleteSubagentInstructions(ideaID, id string) error {
	changed, err := a.st.DeleteSubagentInstructions(ideaID, id)
	if err != nil || !changed {
		return err
	}
	a.events.publish(ideaID)
	return nil
}

// subagentInstructions returns what a subagent of idea on runner is told of
// the user's instructions; "" if there are none for it.
func subagentInstructions(idea store.Idea, runner string) string {
	parts := []string{subagentInstructionsHead}
	for _, in := range idea.SortedSubagentInstructions() {
		if in.For(runner) {
			parts = append(parts, in.Text)
		}
	}
	if len(parts) == 1 {
		return ""
	}
	return strings.Join(parts, "\n\n")
}

// useInstructionsLocked puts the user's current instructions into the system
// prompt of ag's next turn. A session that goes on uses that prompt only after
// it was compacted; until then giveInstructionsLocked tells ag of changes.
func (a *App) useInstructionsLocked(ag *agent) {
	if ag.rec.Role != store.RoleSubagent {
		return
	}
	idea, err := a.st.Idea(ag.rec.IdeaID)
	if err != nil {
		log.Printf("app: instructions of agent %s: %v", ag.rec.ID, err)
		return
	}
	user := subagentInstructions(idea, ag.rec.Runner)
	if ag.user == user {
		return
	}
	ag.user = user
	ag.cfg.AppendSystemPrompt = ag.prompt
	if user != "" {
		ag.cfg.AppendSystemPrompt += "\n\n" + user
	}
	if ag.sess != nil {
		// The session has the settings it was opened with.
		ag.sess = a.starter.Resume(ag.cfg, ag.sess.ID())
	}
}
