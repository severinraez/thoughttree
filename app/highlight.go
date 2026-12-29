package app

import "github.com/severinraez/thoughttree/store"

// Highlights returns what the user highlighted in the idea's memos. Only the
// web UI asks for it: agents are neither shown nor told of highlights.
func (a *App) Highlights(ideaID string) (store.Highlights, error) { return a.st.Highlights(ideaID) }

// ChangeHighlights removes highlights from a memo, by their IDs, and adds one
// unless add is nil.
func (a *App) ChangeHighlights(ideaID, memoID string, add *store.Highlight, remove []string) error {
	changed, err := a.st.ChangeHighlights(ideaID, memoID, add, remove)
	if err != nil {
		return err
	}
	if changed {
		a.events.publish(ideaID)
	}
	return nil
}
