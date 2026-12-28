package app

import (
	"log"
	"maps"
	"slices"
	"time"

	"github.com/severinraez/thoughttree/layout"
	"github.com/severinraez/thoughttree/store"
)

// An input on the idea nearly always leads to a new memo. Until that is there,
// the canvas shows a placeholder in the place the memo will get. Its frame is in
// the idea's layout (see store.PlaceholderID), so that it stays where it is and
// no other memo goes there. It goes once a memo is created for the input, or
// once no agent has the input any more.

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

// addPlaceholder puts a placeholder for an input on the canvas, at the first
// free place. A failure is only logged, as it must not stop the input.
func (a *App) addPlaceholder(ideaID, inputID string) {
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	err := func() error {
		l, err := a.st.Layout(ideaID)
		if err != nil {
			return err
		}
		memos, err := a.st.Memos(ideaID)
		if err != nil {
			return err
		}
		d, err := a.st.Drawn(ideaID)
		if err != nil {
			return err
		}
		heights, columns := drawn(d, memos)
		layout.PlaceNew(l, withPlaceholders(memos, l), store.Memo{ID: store.PlaceholderID(inputID)}, nil, heights, columns)
		return a.st.SetLayout(ideaID, l)
	}()
	if err != nil {
		log.Printf("app: placeholder for input %s: %v", inputID, err)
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
