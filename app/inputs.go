package app

import (
	"errors"
	"fmt"
	"strings"

	"github.com/severinraez/thoughttree/store"
)

// inputHeader is the header that introduces a user input, in messages to the
// control agent and in the prompts the app writes for subagents. It names the
// input's ID, by which the control agent passes the input on. m is the memo
// the input was written on, nil for the idea. in is as forAgents returns it.
func inputHeader(in store.Input, m *store.Memo) string {
	h := fmt.Sprintf("[input %s on the idea", in.ID)
	if m != nil {
		h = fmt.Sprintf("[input %s on memo %s %q", in.ID, m.ID, m.DisplayTitle())
	}
	if in.Target != "" {
		h += fmt.Sprintf(", about %q", in.Target)
	}
	switch {
	case in.AddsTo != "":
		h += ", adds to input " + in.AddsTo
	case in.At != nil:
		h += ", for a new memo"
		if in.LinkTo != "" {
			h += " linked to memo " + in.LinkTo
		}
	}
	if in.Runner != "" {
		h += ", runner " + in.Runner
	}
	return h + "]"
}

// forAgents returns an input as agents may see it: without LinkTo if that is a
// user memo, or archived.
func (a *App) forAgents(ideaID string, in store.Input) store.Input {
	if in.LinkTo != "" {
		if m, err := a.st.Memo(ideaID, in.LinkTo); err != nil || m.Archived() {
			in.LinkTo = ""
		}
	}
	return in
}

// handoverFirstNote follows the header of an input on a memo that the user
// sent with "Hand over first".
const handoverFirstNote = `[the user ticked "Hand over first": the subagent you pass this input on to hands over first, so set handover: true on send_to_agent. A new agent needs no handover.]`

// noteHeader introduces the control agent's own text in a prompt that
// passes on user inputs. web/prompt.go takes such prompts apart again for
// the transcript, by this and the other headers.
const noteHeader = "[note from the control agent]"

// placedInput is a user input and the memo it was written on, nil for the
// idea.
type placedInput struct {
	store.Input
	Memo *store.Memo
}

// findInputs returns the idea's inputs with the given IDs, in that order and
// without repeats. Inputs on archived memos count too: they may hold earlier
// decisions.
func (a *App) findInputs(ideaID string, ids []string) ([]placedInput, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	idea, err := a.st.Idea(ideaID)
	if err != nil {
		return nil, err
	}
	memos, err := a.st.Memos(ideaID)
	if err != nil {
		return nil, err
	}
	all := map[string]placedInput{}
	for _, in := range idea.Inputs {
		all[in.ID] = placedInput{Input: in}
	}
	for i := range memos {
		for _, in := range memos[i].Inputs {
			all[in.ID] = placedInput{Input: in, Memo: &memos[i]}
		}
	}
	var out []placedInput
	var unknown []string
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if seen[id] {
			continue
		}
		seen[id] = true
		in, ok := all[id]
		if !ok {
			unknown = append(unknown, id)
			continue
		}
		out = append(out, in)
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("unknown input IDs: %s. Nothing was done. Input IDs are in the headers of the user's inputs, for example [input 3f9a0c12 on memo …], and in the inputs that get_memo and get_idea return",
			strings.Join(unknown, ", "))
	}
	return out, nil
}

// delegation writes a subagent's prompt from the user inputs with the given
// IDs, each verbatim under its header, and the control agent's note. The
// message names the inputs.
func (a *App) delegation(ideaID string, inputIDs []string, note string) (store.Message, error) {
	note = strings.TrimSpace(note)
	ins, err := a.findInputs(ideaID, inputIDs)
	if err != nil {
		return store.Message{}, err
	}
	if len(ins) == 0 {
		if note == "" {
			return store.Message{}, errors.New("give inputs, a note, or both")
		}
		return store.Message{Text: note}, nil
	}
	var parts, given []string
	for _, in := range ins {
		given = append(given, in.ID)
		parts = append(parts, inputHeader(a.forAgents(ideaID, in.Input), in.Memo)+"\n"+in.Text)
	}
	if note != "" {
		parts = append(parts, noteHeader+"\n"+note)
	}
	return store.Message{Text: strings.Join(parts, "\n\n"), Inputs: given}, nil
}
