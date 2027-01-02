package app

import (
	"cmp"
	"fmt"
	"log"
	"maps"
	"slices"
	"time"

	"github.com/severinraez/thoughttree/store"
)

// An input on the idea nearly always leads to a new memo. Until that is there,
// the canvas shows a placeholder in the place the memo will get. Its frame is in
// the idea's layout (see store.PlaceholderID), so that it stays where it is and
// no other memo goes there. It goes once a memo is created for the input, or
// once no agent has the input any more. When the control agent passes the input
// on, it says where the result goes, which corrects the placeholders.

// withPlaceholders returns memos and, after them, a memo for each placeholder in
// l, for the functions of package layout, which then treat them like cards.
func withPlaceholders(memos []store.Memo, l store.Layout) []store.Memo {
	all := slices.Clone(memos)
	for _, id := range slices.Sorted(maps.Keys(l)) {
		if _, ok := store.PlaceholderInput(id); ok {
			// The memo to come will be the latest.
			all = append(all, store.Memo{ID: id, Updated: time.Now()})
		}
	}
	return all
}

// addPlaceholder puts a placeholder for an input on the canvas: where the user
// dropped an earlier one or asked for the memo, or else at the first free place.
// A failure is only logged, as it must not stop the input.
func (a *App) addPlaceholder(ideaID string, in store.Input) {
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	c, err := a.cards(ideaID)
	if err == nil {
		id := store.PlaceholderID(in.ID)
		if at := cmp.Or(in.DroppedAt, in.At); at != nil {
			p := c.nearNew(*at)
			c.layout[id] = store.Frame{X: p.X, Y: p.Y}
		} else {
			c.placeNew(store.Memo{ID: id}, nil)
		}
		err = a.st.SetLayout(ideaID, c.layout)
	}
	if err != nil {
		log.Printf("app: placeholder for input %s: %v", in.ID, err)
	}
}

// dropPlaceholders removes the idea's placeholders for the inputs for which
// drop returns true. The caller may hold a.mu but not a.layoutMu.
func (a *App) dropPlaceholders(ideaID string, drop func(inputID string) bool) {
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	l, err := a.st.Layout(ideaID)
	if err != nil {
		log.Printf("app: drop placeholders of idea %s: %v", ideaID, err)
		return
	}
	before := len(l)
	maps.DeleteFunc(l, func(id string, _ store.Frame) bool {
		in, ok := store.PlaceholderInput(id)
		return ok && drop(in)
	})
	if len(l) == before {
		return
	}
	if err := a.st.SetLayout(ideaID, l); err != nil {
		log.Printf("app: drop placeholders of idea %s: %v", ideaID, err)
		return
	}
	a.events.publish(ideaID)
}

// takePlaceholders removes the placeholders for the inputs from l and returns
// the place of the first that had one.
func takePlaceholders(l store.Layout, inputs []string) (p store.Position, ok bool) {
	for _, in := range inputs {
		id := store.PlaceholderID(in)
		f, found := l[id]
		if found && !ok {
			p, ok = store.Position{X: f.X, Y: f.Y}, true
		}
		delete(l, id)
	}
	return p, ok
}

// movePlaceholder puts the placeholder that stands for the memo of an input at p,
// where the memo then appears. While the user dragged it, the memo may have been
// created, which then goes there instead, or the placeholder may be gone without
// one; then there is nothing to move.
func (a *App) movePlaceholder(ideaID, inputID string, p store.Position) error {
	memo, err := a.dropPlaceholder(ideaID, inputID, p)
	if err != nil || memo == "" {
		return err
	}
	return a.MoveMemo(ideaID, memo, p)
}

// dropPlaceholder moves a placeholder for movePlaceholder. If there is none any
// more, it returns the memo that was created in its place, if any.
func (a *App) dropPlaceholder(ideaID, inputID string, p store.Position) (memo string, err error) {
	if _, err := a.findInputs(ideaID, []string{inputID}); err != nil {
		return "", fmt.Errorf("input %s: %w", inputID, store.ErrNotFound)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	card := a.cardLocked(ideaID, inputID)
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	moved, err := a.st.DropPlaceholder(ideaID, card, p)
	if err != nil {
		return "", err
	}
	if moved {
		a.events.publish(ideaID)
		return "", nil
	}
	acts, err := a.st.Activities(ideaID)
	if err != nil {
		return "", err
	}
	for _, act := range acts {
		if act.Kind == store.ActivityCreated && (act.For(inputID) || act.For(card)) {
			memo = act.MemoID
		}
	}
	return memo, nil
}

// Where the result of a message to a subagent goes, besides the ID of a memo or
// of an input: see Spawn.ResultIn.
const (
	ResultInNew  = "new"
	ResultInNone = "none"
)

// resultLocked returns where the result of a message goes, as the message holds
// it. in is what the control agent said, see Spawn.ResultIn. An input stands for
// the memo created for it or, if that is not there yet, for the input whose
// placeholder stands for it.
func (a *App) resultLocked(ideaID, in string) (memo, of string, err error) {
	if in == "" || in == ResultInNew || in == ResultInNone {
		return "", "", nil
	}
	memos, err := a.st.Memos(ideaID)
	if err != nil {
		return "", "", err
	}
	for _, m := range memos {
		if m.ID != in {
			continue
		}
		if m.Archived() {
			return "", "", fmt.Errorf("result_in: %w", errArchived(in))
		}
		if m.AgentMemo() {
			return "", "", fmt.Errorf("result_in: memo %s is an agent memo, which takes no results for the user. Nothing was done", in)
		}
		return in, "", nil
	}
	found, err := a.findInputs(ideaID, []string{in})
	if err != nil {
		return "", "", fmt.Errorf("result_in: %q is not new, none, the ID of a memo or the ID of an input. Nothing was done", in)
	}
	in = a.cardLocked(ideaID, in)
	acts, err := a.st.Activities(ideaID)
	if err != nil {
		return "", "", err
	}
	for _, act := range acts {
		if act.Kind == store.ActivityCreated && act.For(in) {
			memo = act.MemoID
		}
	}
	if memo == "" && found[0].Memo != nil {
		memo = found[0].Memo.ID // its answer goes where it was written
	}
	if memo == "" {
		return "", in, nil
	}
	if i := slices.IndexFunc(memos, func(m store.Memo) bool { return m.ID == memo }); i < 0 || memos[i].Archived() {
		return "", "", nil // so there will be a new one
	}
	return memo, "", nil
}

// setResultLocked notes in msg, which passes inputs on, where its result goes:
// in, see Spawn.ResultIn. An input passed on together with what the user added to
// it gets one new memo with that.
func (a *App) setResultLocked(ideaID string, msg *store.Message, in string) (err error) {
	if msg.ResultMemo, msg.ResultOf, err = a.resultLocked(ideaID, in); err != nil || in != ResultInNew {
		return err
	}
	found, err := a.findInputs(ideaID, msg.Inputs)
	for _, in := range found {
		if slices.Contains(msg.Inputs, in.AddsTo) {
			msg.ResultOf = in.AddsTo
		}
	}
	return err
}

// addsTo returns where an input goes that the user wrote on the placeholder of
// another one: to the memo, if that is there by now, or else to the input whose
// placeholder shows it too. Both are empty if neither is there any more; then it
// is an input like any other.
func (a *App) addsTo(ideaID, inputID string) (memo, joins string, err error) {
	if _, err := a.findInputs(ideaID, []string{inputID}); err != nil {
		return "", "", fmt.Errorf("input %s: %w", inputID, store.ErrNotFound)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	memo, joins, err = a.resultLocked(ideaID, inputID)
	if err != nil || joins == "" {
		return memo, "", err
	}
	l, err := a.Layout(ideaID)
	if _, ok := l[store.PlaceholderID(joins)]; !ok {
		joins = ""
	}
	return "", joins, err
}

// sharesLocked returns which of the idea's inputs will share a new memo.
func (a *App) sharesLocked(ideaID string) store.Shares {
	var recs []store.AgentRecord
	for _, ag := range a.agents {
		if ag.rec.IdeaID == ideaID {
			recs = append(recs, ag.rec)
		}
	}
	return store.SharesOf(recs)
}

// cardLocked returns the input whose placeholder stands for the memo that the
// given one gets. Without a placeholder, it is the last of its chain.
func (a *App) cardLocked(ideaID, inputID string) string {
	shares := a.sharesLocked(ideaID)
	chain := shares.Chain(inputID)
	last := chain[len(chain)-1]
	l, err := a.Layout(ideaID)
	if err != nil {
		log.Printf("app: placeholders of idea %s: %v", ideaID, err)
		return last
	}
	has := func(id string) bool { _, ok := l[store.PlaceholderID(id)]; return ok }
	if i := slices.IndexFunc(chain, has); i >= 0 {
		return chain[i]
	}
	// It may have passed on to another input of the same memo
	// (passPlaceholdersOnLocked).
	for _, id := range slices.Sorted(maps.Keys(shares)) {
		if has(id) && slices.Contains(shares.Chain(id), last) {
			return id
		}
	}
	return last
}

// sharing returns the inputs, other than the given ones, that will share a new
// memo with them.
func (a *App) sharing(ideaID string, inputs []string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	shares := a.sharesLocked(ideaID)
	var others []string
	for _, in := range inputs {
		for _, id := range append(shares.Chain(in), a.cardLocked(ideaID, in)) {
			if !slices.Contains(inputs, id) && !slices.Contains(others, id) {
				others = append(others, id)
			}
		}
	}
	return others
}

// correctPlaceholdersLocked makes the placeholders fit what the control agent c
// said about the result of msg, which it passed on: in, see Spawn.ResultIn.
func (a *App) correctPlaceholdersLocked(c Caller, msg store.Message, in string) {
	if in == "" {
		return
	}
	// It may pass on earlier inputs as background. What it said is about those
	// it is working on, if any of them are among msg's.
	inputs := msg.Inputs
	if ctl, err := a.lookupLocked(c.IdeaID, c.AgentID); err == nil && ctl.rec.Current != nil {
		var now []string
		for _, id := range msg.Inputs {
			if slices.Contains(ctl.rec.Current.Inputs, id) {
				now = append(now, id)
			}
		}
		if len(now) > 0 {
			inputs = now
		}
	}
	switch {
	case msg.ResultMemo != "" || in == ResultInNone:
	case msg.ResultOf != "":
		if slices.Contains(msg.Inputs, msg.ResultOf) {
			a.restorePlaceholders(c.IdeaID, []string{msg.ResultOf})
		}
		l, err := a.Layout(c.IdeaID)
		if _, ok := l[store.PlaceholderID(msg.ResultOf)]; err != nil || !ok {
			return // nothing to join
		}
	default:
		a.restorePlaceholders(c.IdeaID, inputs)
		return
	}
	a.dropPlaceholders(c.IdeaID, func(id string) bool { return id != msg.ResultOf && slices.Contains(inputs, id) })
}

// restorePlaceholders adds placeholders for those of the inputs that lack one
// but wait for a new memo: the control agent may have ended its turn before it
// passed the input on, for example because too many agents were running.
func (a *App) restorePlaceholders(ideaID string, inputs []string) {
	l, err := a.Layout(ideaID)
	if err != nil {
		log.Printf("app: placeholders of idea %s: %v", ideaID, err)
		return
	}
	var missing []string
	for _, id := range inputs {
		if _, ok := l[store.PlaceholderID(id)]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return
	}
	found, err := a.findInputs(ideaID, missing)
	if err != nil {
		log.Printf("app: placeholders of idea %s: %v", ideaID, err)
		return
	}
	acts, err := a.st.Activities(ideaID)
	if err != nil {
		log.Printf("app: placeholders of idea %s: %v", ideaID, err)
		return
	}
	progress, err := a.st.InputProgress(ideaID)
	if err != nil {
		log.Printf("app: placeholders of idea %s: %v", ideaID, err)
		return
	}
	last := map[string]store.InputProgress{}
	for _, p := range progress {
		last[p.InputID] = p
	}
	for _, in := range found {
		p := last[in.ID]
		open := p.Kind == store.InputSent || p.Kind == store.InputFinished && p.Role == store.RoleControl
		if in.Memo != nil || !open || slices.ContainsFunc(acts, func(act store.Activity) bool { return act.For(in.ID) }) {
			continue
		}
		a.addPlaceholder(ideaID, in.Input)
		a.events.publish(ideaID)
	}
}

// passPlaceholdersOnLocked gives the placeholders of those of the inputs that no
// agent has any more to an input that was to share their memo and is still
// being worked on, if there is one.
func (a *App) passPlaceholdersOnLocked(ideaID string, inputs []string) {
	next := map[string]string{} // by the input whose placeholder it takes
	shares := a.sharesLocked(ideaID)
	for _, id := range slices.Sorted(maps.Keys(shares)) {
		if !a.hasInputLocked(ideaID, id) {
			continue
		}
		for _, of := range shares.Chain(id)[1:] {
			if slices.Contains(inputs, of) && !a.hasInputLocked(ideaID, of) {
				next[of] = id
			}
		}
	}
	if len(next) == 0 {
		return
	}
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	l, err := a.st.Layout(ideaID)
	if err != nil {
		log.Printf("app: placeholders of idea %s: %v", ideaID, err)
		return
	}
	for first, id := range next {
		if f, ok := l[store.PlaceholderID(first)]; ok {
			delete(l, store.PlaceholderID(first))
			l[store.PlaceholderID(id)] = f
		}
	}
	if err := a.st.SetLayout(ideaID, l); err != nil {
		log.Printf("app: placeholders of idea %s: %v", ideaID, err)
	}
}
