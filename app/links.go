package app

import (
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
)

// Link links two memos for the user, who dragged one onto the other. The
// control agent is told with its next prompt, unless one is a user memo. Linking
// memos that are already linked does nothing.
func (a *App) Link(ideaID, x, y string) error {
	if x == y {
		return errors.New("cannot link a memo to itself")
	}
	if ok, err := a.linkUserMemo(ideaID, x, y, true); ok || err != nil {
		return err
	}
	mx, err := a.st.Memo(ideaID, x)
	if err != nil {
		return err
	}
	if slices.Contains(mx.LinkIDs(true), y) {
		return nil
	}
	if err := a.st.LinkMemos(ideaID, x, y); err != nil {
		return err
	}
	if err := a.st.NoteLinkChange(ideaID, x, y, true); err != nil {
		log.Printf("app: note link %s-%s: %v", x, y, err)
	}
	a.events.publish(ideaID)
	return nil
}

// Unlink removes the link between two memos for the user. The control agent
// is told with its next prompt, unless one is a user memo. Unlinking memos that
// are not linked does nothing.
func (a *App) Unlink(ideaID, x, y string) error {
	if ok, err := a.linkUserMemo(ideaID, x, y, false); ok || err != nil {
		return err
	}
	ok, err := a.st.UnlinkMemos(ideaID, x, y)
	if err != nil || !ok {
		return err
	}
	if err := a.st.NoteLinkChange(ideaID, x, y, false); err != nil {
		log.Printf("app: note unlink %s-%s: %v", x, y, err)
	}
	a.events.publish(ideaID)
	return nil
}

// linksNoteLocked tells a control agent which links the user made or removed
// since a control agent of the idea was last told, to be put after a message.
// It is empty if there are none. They count as told from now on.
func (a *App) linksNoteLocked(ideaID string) string {
	changes, err := a.st.TakeLinkChanges(ideaID)
	if err != nil {
		log.Printf("app: link changes: %v", err)
		return ""
	}
	if len(changes) == 0 {
		return ""
	}
	name := func(id string) string {
		if m, err := a.st.Memo(ideaID, id); err == nil {
			return fmt.Sprintf("%s %q", id, m.DisplayTitle())
		}
		return id
	}
	var linked, unlinked []string
	for _, c := range changes {
		pair := name(c.A) + " and " + name(c.B)
		if c.Linked {
			linked = append(linked, pair)
		} else {
			unlinked = append(unlinked, pair)
		}
	}
	note := "\n\n[note from the app: links]"
	if len(linked) > 0 {
		note += "\nThe user linked these memos since your last message: " + strings.Join(linked, "; ") + "."
	}
	if len(unlinked) > 0 {
		note += "\nThe user removed the links between these memos since your last message: " + strings.Join(unlinked, "; ") + "."
	}
	return note
}
