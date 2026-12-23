package app

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/internal/chapter"
	"github.com/severinraez/thoughttree/store"
)

// The user sees with each of their inputs what became of it: the changes to
// memos that agents made for it, which they name with each change, and once
// no agent has the input any more, that the work on it finished or stopped.

// maxNote is how many characters of a change's note are kept. The agents are
// told to stay under 80: refusing a longer one would have them send the whole
// memo again.
const maxNote = 120

// InputProgress returns the agents' work on the idea's inputs, the oldest
// first.
func (a *App) InputProgress(ideaID string) ([]store.InputProgress, error) {
	return a.st.InputProgress(ideaID)
}

// inputProgressLocked records progress. A failure is only logged, as it
// must not stop the work.
func (a *App) inputProgressLocked(ideaID string, p store.InputProgress) {
	if err := a.st.AppendInputProgress(ideaID, p); err != nil {
		log.Printf("app: note progress of input %s: %v", p.InputID, err)
	}
}

// openInputs returns the inputs that ag has and is not done with.
func openInputs(ag *agent) []string {
	var ids []string
	if ag.rec.Current != nil {
		ids = append(ids, ag.rec.Current.Inputs...)
	}
	for _, m := range slices.Concat(ag.rec.Read, ag.rec.Queue) {
		ids = append(ids, m.Inputs...)
	}
	return ids
}

// settleLocked records that ag finished with the inputs or stopped working
// on them (outcome: store.InputFinished or store.InputStopped). It leaves
// out those that an agent still has, and those that were finished before and
// that ag got as background. One that was stopped can still finish.
func (a *App) settleLocked(ag *agent, inputs []string, outcome string) {
	if len(inputs) == 0 {
		return
	}
	ps, err := a.st.InputProgress(ag.rec.IdeaID)
	if err != nil {
		log.Printf("app: read input progress of idea %s: %v", ag.rec.IdeaID, err)
		return
	}
	task, runner := taskAndRunnerOf(ag.rec)
	last := map[string]string{}
	for _, p := range ps {
		last[p.InputID] = p.Kind
	}
	for _, id := range inputs {
		open := last[id] == store.InputSent || last[id] == store.InputStopped && outcome == store.InputFinished
		if !open || a.hasInputLocked(ag.rec.IdeaID, id) {
			continue
		}
		last[id] = outcome
		a.inputProgressLocked(ag.rec.IdeaID, store.InputProgress{InputID: id, Kind: outcome, AgentID: ag.rec.ID, Role: ag.rec.Role, Task: task, Runner: runner})
	}
}

// hasInputLocked reports whether an agent of the idea has the input and is
// not done with it.
func (a *App) hasInputLocked(ideaID, inputID string) bool {
	for _, ag := range a.agents {
		if ag.rec.IdeaID == ideaID && ag.rec.Has(inputID) {
			return true
		}
	}
	return false
}

// gaveInputs notes that ag was given the inputs of m.
func gaveInputs(ag *agent, m store.Message) {
	for _, id := range m.Inputs {
		if !slices.Contains(ag.rec.Inputs, id) {
			ag.rec.Inputs = append(slices.Clone(ag.rec.Inputs), id)
		}
	}
}

// checkChange checks what c says a change to a memo is for and about, and
// returns it as the part of an activity that holds it. content is the memo's
// content after the change, where its headings must be. For an agent memo it
// returns nothing.
func (a *App) checkChange(c Caller, r MemoReport, agentMemo bool, content string) (store.Activity, error) {
	if agentMemo {
		return store.Activity{}, nil
	}
	var act store.Activity
	inputs, err := a.checkInputs(c, r.Inputs)
	if err != nil {
		return act, err
	}
	if len(r.Changes) == 0 && !r.Minor {
		return act, errors.New("say in changes what changed, in a few words for the user, for example changes: [{\"heading\": \"Costs\", \"note\": \"Now with VAT\"}], where heading is a heading of the memo, or left out for the whole memo. Or set minor: true for a change that needs no note, such as fixing a typo. Nothing was changed")
	}
	var headings []chapter.Heading
	for _, ch := range r.Changes {
		note := []rune(oneLine(ch.Note))
		if len(note) == 0 {
			return act, errors.New("changes: a note is empty. Nothing was changed")
		}
		if len(note) > maxNote {
			note = append(note[:maxNote-1], '…')
		}
		n := store.ChangeNote{Note: string(note)}
		if strings.TrimSpace(ch.Heading) != "" {
			if headings == nil {
				headings = chapter.Of(content)
			}
			slug, ok := chapter.Find(headings, ch.Heading)
			if !ok {
				return act, unknownHeading(ch.Heading, headings)
			}
			n.Chapter = slug
		}
		act.Notes = append(act.Notes, n)
	}
	act.Inputs, act.Turn = inputs, a.turnOf(c).Turn
	return act, nil
}

func unknownHeading(heading string, headings []chapter.Heading) error {
	if len(headings) == 0 {
		return fmt.Errorf("changes: the memo has no heading %q, and no other: leave heading out. Nothing was changed", heading)
	}
	var texts []string
	for _, h := range headings {
		texts = append(texts, fmt.Sprintf("%q", h.Text))
	}
	return fmt.Errorf("changes: the memo has no heading %q after your change. Its headings are %s. Leave heading out for the whole memo. Nothing was changed", heading, strings.Join(texts, ", "))
}

// checkInputs checks the inputs that c says a change is for, and returns them
// without repeats. A subagent must name at least one of those it was given,
// unless it was given none. It may also name those of messages that still wait
// for it: it can find such an input in the memo before the message reaches it. The control agent may name any input of the idea,
// as all were sent to it or its predecessors, or none, for a change that
// follows from no input.
func (a *App) checkInputs(c Caller, ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if c.Role != store.RoleSubagent {
		if _, err := a.findInputs(c.IdeaID, out); err != nil {
			return nil, fmt.Errorf("input_ids: %w", err)
		}
		return out, nil
	}
	given, waiting := a.givenInputs(c)
	if len(given) == 0 && len(out) == 0 {
		return nil, nil
	}
	if len(given) == 0 {
		if slices.ContainsFunc(out, func(id string) bool { return !slices.Contains(waiting, id) }) {
			return nil, errors.New("input_ids: the app passed no user input on to you by its ID, so give an empty list. Nothing was changed")
		}
		return out, nil
	}
	list := strings.Join(given, ", ")
	if len(out) == 0 {
		return nil, fmt.Errorf("input_ids is empty: name the user input the change is for. You were given %s (the oldest first). Nothing was changed", list)
	}
	for _, id := range out {
		if !slices.Contains(given, id) && !slices.Contains(waiting, id) {
			return nil, fmt.Errorf("input_ids: you were not given an input %s. You were given %s (the oldest first). Nothing was changed", id, list)
		}
	}
	return out, nil
}

// givenInputs returns the inputs c was given, and those of messages that wait
// for it.
func (a *App) givenInputs(c Caller) (given, waiting []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(c.IdeaID, c.AgentID)
	if err != nil {
		return nil, nil
	}
	for _, m := range ag.rec.Queue {
		waiting = append(waiting, m.Inputs...)
	}
	return slices.Clone(ag.rec.Inputs), waiting
}

// turnOf returns when c's turn began, and all inputs c was given.
func (a *App) turnOf(c Caller) store.Activity {
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(c.IdeaID, c.AgentID)
	if err != nil {
		return store.Activity{}
	}
	return store.Activity{Inputs: slices.Clone(ag.rec.Inputs), Turn: ag.turn}
}

// archivedFor returns what an archiving by the control agent c is for: the
// input it is working on. It only archives when the user asked for it.
func (a *App) archivedFor(c Caller) store.Activity {
	a.mu.Lock()
	defer a.mu.Unlock()
	ag, err := a.lookupLocked(c.IdeaID, c.AgentID)
	if err != nil || ag.rec.Current == nil {
		return store.Activity{}
	}
	return store.Activity{Inputs: slices.Clone(ag.rec.Current.Inputs), Turn: ag.turn}
}
