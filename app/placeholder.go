package app

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/store"
)

// A placeholder is a memo that is still empty (store.Memo.Placeholder). It
// stands where the user wants the result of an input. The app creates it, and
// only the app: at once where the user asks for a new memo on the canvas
// (startMemo), and for other inputs once the control agent passes them on for a
// new memo (giveResultLocked). The app tells the subagent to fill it in, and the
// store makes it an ordinary memo with the first content. Until then, no agent
// can create another memo for the input instead (checkPlaceholder). If the work
// ends without a result, it stays, and the user can write on it again or archive
// it.

// startMemo creates a placeholder for an input with the given text, where the
// user asked for it: at, or the free place nearest to that. from is the memo that
// the user drew a link from to there, if any. That it can't be linked is only
// logged: it may be a user memo, of which agents must not hear.
func (a *App) startMemo(ideaID, text string, at store.Position, from string) (store.Memo, error) {
	m := store.Memo{Title: title(text), Placeholder: true}
	if _, def, err := a.IdeaRunners(ideaID); err == nil {
		m.Runner = storedRunner(def)
	}
	if from != "" {
		if f, err := a.st.Memo(ideaID, from); err == nil && !f.Archived() {
			m.StartedFrom = from
		}
	}
	m, err := a.createMemo(ideaID, m, nil, &at)
	if err != nil || from == "" {
		return m, err
	}
	if m.StartedFrom != "" {
		err = a.st.LinkMemos(ideaID, m.ID, from)
	} else {
		_, err = a.st.LinkUserMemo(ideaID, m.ID, from, true)
	}
	if err != nil {
		log.Printf("app: link the new memo %s: %v", m.ID, err)
	}
	return a.st.Memo(ideaID, m.ID)
}

// Where the result of a message to a subagent goes, besides the ID of a memo:
// see Spawn.ResultIn.
const (
	ResultInNew  = "new"
	ResultInNone = "none"
)

// result is where the result of a message to a subagent goes: into memo, into a
// new one for the inputs, or, if both are empty, into none that is known.
type result struct {
	memo   string
	inputs []placedInput
}

// resultLocked returns where the result of a message goes that passes on the
// given inputs: in is what the control agent c said, see Spawn.ResultIn. It is
// about a message to agent, which is empty for a new one. For a new memo, a
// placeholder that an input has already is taken, unless another agent is to
// fill it in.
func (a *App) resultLocked(c Caller, agent string, inputs []string, in string) (result, error) {
	switch in {
	case "", ResultInNone:
		return result{}, nil
	case ResultInNew:
	default:
		m, err := a.st.Memo(c.IdeaID, in)
		switch {
		case errors.Is(err, store.ErrNotFound):
			return result{}, fmt.Errorf("result_in: %q is not new, none or the ID of a memo. Nothing was done", in)
		case err != nil:
			return result{}, err
		case m.Archived():
			return result{}, fmt.Errorf("result_in: %w", errArchived(in))
		case m.AgentMemo():
			return result{}, fmt.Errorf("result_in: memo %s is an agent memo, which takes no results for the user. Nothing was done", in)
		}
		return result{memo: in}, nil
	}
	found, err := a.findInputs(c.IdeaID, inputs)
	if err != nil {
		return result{}, err
	}
	// It may pass on earlier inputs as background. The memo is for those it is
	// working on, if any of them are among the inputs.
	if ctl, err := a.lookupLocked(c.IdeaID, c.AgentID); err == nil && ctl.rec.Current != nil {
		now := slices.DeleteFunc(slices.Clone(found), func(in placedInput) bool { return !slices.Contains(ctl.rec.Current.Inputs, in.ID) })
		if len(now) > 0 {
			found = now
		}
	}
	memos, err := a.st.Memos(c.IdeaID)
	if err != nil {
		return result{}, err
	}
	for _, in := range found {
		for _, m := range memos {
			if openPlaceholderFor(m, in.ID) && !a.givenToOtherLocked(c.IdeaID, agent, m.ID) {
				return result{memo: m.ID}, nil
			}
		}
	}
	return result{inputs: found}, nil
}

// openPlaceholderFor reports whether m is a placeholder for the input, which
// takes its result.
func openPlaceholderFor(m store.Memo, inputID string) bool {
	return m.Placeholder && !m.Archived() &&
		(slices.Contains(m.For, inputID) || slices.ContainsFunc(m.Inputs, func(in store.Input) bool { return in.ID == inputID }))
}

// givenToOtherLocked reports whether an agent other than the given one still has
// to write a result into the memo.
func (a *App) givenToOtherLocked(ideaID, agentID, memoID string) bool {
	for _, ag := range a.agents {
		if ag.rec.IdeaID == ideaID && ag.rec.ID != agentID && slices.Contains(resultsOf(ag.rec), memoID) {
			return true
		}
	}
	return false
}

// resultsOf returns the memos into which the agent is to write the results of
// the messages that it is not done with.
func resultsOf(rec store.AgentRecord) []string {
	var ids []string
	for _, m := range rec.OpenMessages() {
		if m.ResultMemo != "" {
			ids = append(ids, m.ResultMemo)
		}
	}
	return ids
}

// giveResultLocked notes in msg, which passes inputs on, where its result goes,
// for which it may create a placeholder. If the result goes into a placeholder,
// the message tells the agent so. about is the memo that its task concerns, if
// any, and runner the one the agent runs on, as stored.
func (a *App) giveResultLocked(ideaID string, msg *store.Message, r result, about, runner string) error {
	if r.memo == "" && len(r.inputs) > 0 {
		m := store.Memo{Title: title(r.inputs[0].Text), Placeholder: true, Runner: runner}
		for _, in := range r.inputs {
			m.For = append(m.For, in.ID)
			if in.Memo != nil && !in.Memo.Archived() {
				about = cmp.Or(about, in.Memo.ID)
			}
		}
		var links []string
		if about != "" {
			links = []string{about}
		}
		m, err := a.createMemo(ideaID, m, links, nil)
		if err != nil {
			return err
		}
		r.memo = m.ID
		a.events.publish(ideaID)
	}
	msg.ResultMemo = r.memo
	if r.memo == "" {
		return nil
	}
	m, err := a.st.Memo(ideaID, r.memo)
	if err != nil {
		return err
	}
	if m.Placeholder {
		msg.Text += "\n\n" + a.fillNote(ideaID, m)
	}
	return nil
}

// fillNote tells a subagent to fill in the placeholder m. web/prompt.go knows it
// by its header as one from the app.
func (a *App) fillNote(ideaID string, m store.Memo) string {
	var b strings.Builder
	fmt.Fprintf(&b, `[note from the app: fill in the placeholder]
Memo %s is a placeholder: it is empty, and the user waits for your result there.
- Write the result into it with update_memo, with a title and the content. Don't create another memo for it.
- It becomes an ordinary memo with your first content, and can't become a placeholder again.`, m.ID)
	for _, id := range m.LinkIDs(false) { // user memos are not among them
		from, err := a.st.Memo(ideaID, id)
		switch {
		case err != nil:
			log.Printf("app: memo %s, which placeholder %s links to: %v", id, m.ID, err)
		case id == m.StartedFrom:
			fmt.Fprintf(&b, "\n- The user started it from memo %s %q, and the two are linked already. Read that memo first: the input is likely about it.", id, from.DisplayTitle())
		default:
			fmt.Fprintf(&b, "\n- It is linked to memo %s %q already.", id, from.DisplayTitle())
		}
	}
	return b.String()
}

// placeholderFor returns the placeholder that c should fill in instead of
// creating a memo for the inputs, if there is one. A subagent that was told
// where its results go is only held to that: an input can have several memos.
func (a *App) placeholderFor(c Caller, inputs []string) (store.Memo, bool, error) {
	memos, err := a.st.Memos(c.IdeaID)
	if err != nil {
		return store.Memo{}, false, err
	}
	a.mu.Lock()
	var given []string
	if ag, err := a.lookupLocked(c.IdeaID, c.AgentID); err == nil {
		given = resultsOf(ag.rec)
	}
	a.mu.Unlock()
	for _, m := range memos {
		if len(given) > 0 && !slices.Contains(given, m.ID) {
			continue
		}
		if slices.ContainsFunc(inputs, func(id string) bool { return openPlaceholderFor(m, id) }) {
			return m, true, nil
		}
	}
	return store.Memo{}, false, nil
}

// checkPlaceholder refuses to create a memo for inputs whose placeholder is
// still empty.
func (a *App) checkPlaceholder(c Caller, inputs []string) error {
	m, ok, err := a.placeholderFor(c, inputs)
	if err != nil || !ok {
		return err
	}
	return fmt.Errorf("memo %s is the placeholder for this input: it is still empty, and the user waits for the result there. Write it into that memo with update_memo (it is at version %d), with a title and the content, instead of creating another one. Once it has content, you can create further memos. Nothing was created", m.ID, m.Version)
}
