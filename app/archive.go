package app

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/severinraez/thoughttree/store"
)

// ArchiveMemo archives a memo for the user: from now on it cannot be changed,
// and the agents see it only when they ask for archived memos. It is no longer
// unread. The control agent is told with its next prompt, except of a user memo.
func (a *App) ArchiveMemo(ideaID, memoID string) error {
	if ok, err := a.archiveUserMemo(ideaID, memoID, true); ok || err != nil {
		return err
	}
	if _, err := a.archive(ideaID, memoID, store.ArchivedByUser); err != nil {
		return err
	}
	a.events.publish(ideaID)
	return nil
}

// ArchiveMemos archives memos for the control agent, which asked for it at
// the user's request (the archive_memos tool). It checks all IDs before it
// archives any, so an unknown ID archives nothing. It returns the memos it
// archived and those that already were archived, in the order given. The
// control agent is not told about its own archiving in a later prompt.
func (a *App) ArchiveMemos(c Caller, ids []string) (archived, already []string, err error) {
	if err := requireControl(c); err != nil {
		return nil, nil, err
	}
	if len(ids) == 0 {
		return nil, nil, errors.New("no memos given: pass the IDs of the memos to archive")
	}
	var todo []string
	for _, id := range ids {
		if slices.Contains(todo, id) || slices.Contains(already, id) {
			continue
		}
		m, err := a.st.Memo(c.IdeaID, id)
		if err != nil {
			return nil, nil, fmt.Errorf("%w. Nothing was archived", err)
		}
		if m.Archived() {
			already = append(already, id)
		} else {
			todo = append(todo, id)
		}
	}
	for _, id := range todo {
		ok, err := a.archive(c.IdeaID, id, c.AgentID)
		if err != nil {
			if len(archived) > 0 {
				a.events.publish(c.IdeaID)
				return archived, already, fmt.Errorf("%w. These memos were archived before the error: %s", err, strings.Join(archived, ", "))
			}
			return nil, already, err
		}
		if ok {
			archived = append(archived, id)
			if m, err := a.st.Memo(c.IdeaID, id); err != nil {
				log.Printf("app: read archived memo %s: %v", id, err)
			} else {
				a.noteActivity(c, m, store.ActivityArchived, a.archivedFor(c))
			}
		} else { // archived by the user meanwhile
			already = append(already, id)
		}
	}
	if len(archived) > 0 {
		a.events.publish(c.IdeaID)
	}
	return archived, already, nil
}

// UnarchiveMemo restores an archived memo for the user: it is back on the
// canvas, placed anew as if it were new (near the memos it links to that are
// on the canvas, see layout.PlaceNew), and can be changed again. Its links to
// memos that are not archived are restored too. The control agent is told
// with its next prompt, except of a user memo. Only the user can unarchive;
// agents have no tool for it. Unarchiving a memo that is not archived does
// nothing.
func (a *App) UnarchiveMemo(ideaID, memoID string) error {
	if ok, err := a.archiveUserMemo(ideaID, memoID, false); ok || err != nil {
		return err
	}
	ok, err := a.st.UnarchiveMemo(ideaID, memoID)
	if err != nil || !ok {
		return err
	}
	if err := a.placeAnew(ideaID, memoID); err != nil {
		log.Printf("app: place unarchived memo %s: %v", memoID, err)
	}
	a.events.publish(ideaID)
	return nil
}

// archive archives a memo on behalf of by, marks it seen and removes its mark
// "have a look": the user is done with it. It reports whether the memo was archived now rather than before.
func (a *App) archive(ideaID, memoID, by string) (bool, error) {
	ok, err := a.st.ArchiveMemo(ideaID, memoID, by)
	if err != nil || !ok {
		return ok, err
	}
	if m, err := a.st.Memo(ideaID, memoID); err != nil {
		log.Printf("app: read archived memo %s: %v", memoID, err)
	} else if _, err := a.st.MarkSeen(ideaID, memoID, m.Version); err != nil {
		log.Printf("app: mark archived memo %s seen: %v", memoID, err)
	}
	if _, err := a.st.SetLook(ideaID, memoID, false); err != nil {
		log.Printf("app: remove the mark to have a look at archived memo %s: %v", memoID, err)
	}
	return true, nil
}

// errArchived refuses a change to an archived memo, in words for an agent.
func errArchived(memoID string) error {
	return fmt.Errorf("memo %s: %w, so it cannot be changed, linked to or worked on any more", memoID, store.ErrArchived)
}

// withoutArchived returns the memos that are not archived, unless archived is
// true.
func withoutArchived(memos []store.Memo, archived bool) []store.Memo {
	if archived {
		return memos
	}
	return slices.DeleteFunc(memos, store.Memo.Archived)
}

// archivedNoteLocked tells a control agent which memos the user archived or
// restored since a control agent of the idea was last told, to be put after a
// message. It is empty if there are none. It notes that they have been told.
// Memos a control agent archived are left out: it knows, and its successor has
// its summary.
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
	told := idea.ArchiveToldAt
	var archived, restored []store.Memo
	for _, m := range memos {
		switch {
		case m.Archived() && m.ArchivedAt.After(told) && m.ArchivedBy == store.ArchivedByUser:
			archived = append(archived, m)
		case !m.Archived() && m.UnarchivedAt.After(told):
			restored = append(restored, m)
		}
	}
	if len(archived) == 0 && len(restored) == 0 {
		return ""
	}
	// The latest time listed rather than now: a memo archived or restored
	// meanwhile is listed next time.
	latest := told
	for _, m := range archived {
		latest = later(latest, m.ArchivedAt)
	}
	for _, m := range restored {
		latest = later(latest, m.UnarchivedAt)
	}
	if err := a.st.SetArchiveToldAt(ideaID, latest); err != nil {
		log.Printf("app: archived memos: %v", err)
	}
	note := ""
	if len(archived) > 0 {
		slices.SortStableFunc(archived, func(x, y store.Memo) int { return x.ArchivedAt.Compare(y.ArchivedAt) })
		note += `

[note from the app: archived memos]
The user archived these memos since your last message: ` + memoNames(archived) + `. They can no longer be changed; get_idea and search_memos list them only with archived: true.`
	}
	if len(restored) > 0 {
		slices.SortStableFunc(restored, func(x, y store.Memo) int { return x.UnarchivedAt.Compare(y.UnarchivedAt) })
		note += `

[note from the app: restored memos]
The user restored these memos from the archive since your last message: ` + memoNames(restored) + `. They are on the canvas again and can be changed, linked to and worked on; their links to memos that are not archived are back.`
	}
	return note
}

// memoNames lists memos by ID and title, for a note to an agent.
func memoNames(memos []store.Memo) string {
	names := make([]string, 0, len(memos))
	for _, m := range memos {
		names = append(names, fmt.Sprintf("%s %q", m.ID, m.DisplayTitle()))
	}
	return strings.Join(names, ", ")
}

// later returns the later of two times.
func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
