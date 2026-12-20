package app

import (
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/store"
)

// ArchiveMemo archives a memo for the user: from now on it cannot be changed,
// and the agents see it only when they ask for archived memos. It is no longer
// unread. The control agent is told with its next prompt.
func (a *App) ArchiveMemo(ideaID, memoID string) error {
	if err := a.st.ArchiveMemo(ideaID, memoID); err != nil {
		return err
	}
	if m, err := a.st.Memo(ideaID, memoID); err != nil {
		log.Printf("app: read archived memo %s: %v", memoID, err)
	} else if _, err := a.st.MarkSeen(ideaID, memoID, m.Version); err != nil {
		log.Printf("app: mark archived memo %s seen: %v", memoID, err)
	}
	a.events.publish(ideaID)
	return nil
}

// errArchived refuses a change to an archived memo, in words for an agent.
func errArchived(memoID string) error {
	return fmt.Errorf("memo %s: %w: the user archived it, so it cannot be changed, linked to or worked on any more", memoID, store.ErrArchived)
}

// withoutArchived returns the memos that are not archived, unless archived is
// true.
func withoutArchived(memos []store.Memo, archived bool) []store.Memo {
	if archived {
		return memos
	}
	return slices.DeleteFunc(memos, store.Memo.Archived)
}

// archivedNoteLocked tells a control agent which memos the user archived since
// a control agent of the idea was last told, to be put after a message. It is
// empty if there are none. It notes that they have been told.
func (a *App) archivedNoteLocked(ideaID string) string {
	idea, err := a.st.Idea(ideaID)
	if err != nil {
		log.Printf("app: archived memos: %v", err)
		return ""
	}
	memos, err := a.st.Memos(ideaID)
	if err != nil {
		log.Printf("app: archived memos: %v", err)
		return ""
	}
	memos = slices.DeleteFunc(memos, func(m store.Memo) bool { return !m.ArchivedAt.After(idea.ArchiveToldAt) })
	if len(memos) == 0 {
		return ""
	}
	slices.SortStableFunc(memos, func(x, y store.Memo) int { return x.ArchivedAt.Compare(y.ArchivedAt) })
	// The latest one listed rather than now: a memo archived meanwhile is
	// listed next time.
	if err := a.st.SetArchiveToldAt(ideaID, memos[len(memos)-1].ArchivedAt); err != nil {
		log.Printf("app: archived memos: %v", err)
	}
	names := make([]string, 0, len(memos))
	for _, m := range memos {
		names = append(names, fmt.Sprintf("%s %q", m.ID, m.Title))
	}
	return `

[note from the app: archived memos]
The user archived these memos since your last message: ` + strings.Join(names, ", ") + `. They can no longer be changed; get_idea and search_memos list them only with archived: true.`
}
