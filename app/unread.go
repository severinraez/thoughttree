package app

import (
	"log"

	"github.com/severinraez/thoughttree/store"
)

// Unread returns the changes of the idea's memos by agents that the user has
// not seen yet.
func (a *App) Unread(ideaID string) (store.Unread, error) { return a.st.Unread(ideaID) }

// SeeMemo notes that the user has seen a memo at the given version.
func (a *App) SeeMemo(ideaID, memoID string, version int) error {
	changed, err := a.st.MarkSeen(ideaID, memoID, version)
	if err != nil {
		return err
	}
	if changed {
		a.events.publish(ideaID)
	}
	return nil
}

// markUnread marks a memo an agent created or changed. A failure is only
// logged: the memo is stored, and an agent told otherwise would try again.
func (a *App) markUnread(ideaID string, m store.Memo, isNew bool) {
	if err := a.st.MarkUnread(ideaID, m, isNew); err != nil {
		log.Printf("app: mark memo %s unread: %v", m.ID, err)
	}
}
