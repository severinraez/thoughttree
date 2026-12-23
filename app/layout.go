package app

import (
	"github.com/severinraez/thoughttree/layout"
	"github.com/severinraez/thoughttree/store"
)

// Layout returns the positions and sizes of the idea's memos.
func (a *App) Layout(ideaID string) (store.Layout, error) { return a.st.Layout(ideaID) }

// MoveMemo puts a memo at p on the canvas. The canvas has no negative
// positions: a memo moved past its top or left edge goes to that edge.
func (a *App) MoveMemo(ideaID, memoID string, p store.Position) error {
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	p = store.Position{X: max(p.X, 0), Y: max(p.Y, 0)}
	if err := a.st.SetPosition(ideaID, memoID, p); err != nil {
		return err
	}
	a.events.publish(ideaID)
	return nil
}

// ResizeMemo gives a memo a size on the canvas. One below the least size of a
// card is raised to it.
func (a *App) ResizeMemo(ideaID, memoID string, size store.Size) error {
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	size = store.Size{W: max(size.W, layout.MinWidth), H: max(size.H, layout.MinHeight)}
	if err := a.st.SetSize(ideaID, memoID, size); err != nil {
		return err
	}
	a.events.publish(ideaID)
	return nil
}

// Bookmarks returns the IDs of the idea's bookmarked memos, in the order they
// were bookmarked.
func (a *App) Bookmarks(ideaID string) ([]string, error) { return a.st.Bookmarks(ideaID) }

// BookmarkMemo sets or removes a memo's bookmark. The memo stays where it is
// until the layout is reset.
func (a *App) BookmarkMemo(ideaID, memoID string, on bool) error {
	changed, err := a.st.SetBookmark(ideaID, memoID, on)
	if err != nil {
		return err
	}
	if changed {
		a.events.publish(ideaID)
	}
	return nil
}

// ResetLayout forgets where the idea's memos are and how large, and lays out
// those that are not archived anew, in groups of linked memos: first those with
// bookmarked memos, then the others, last updated first. heights has the
// heights the cards have in the browser without a set size, by memo ID; a memo
// that is not in it gets room for the highest card (see layout.Rings).
func (a *App) ResetLayout(ideaID string, heights map[string]int) error {
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	memos, err := a.st.Memos(ideaID)
	if err != nil {
		return err
	}
	bookmarks, err := a.st.Bookmarks(ideaID)
	if err != nil {
		return err
	}
	if err := a.st.SetLayout(ideaID, layout.Rings(memos, bookmarks, heights)); err != nil {
		return err
	}
	a.events.publish(ideaID)
	return nil
}

// restoreLayout places the idea's memos that have no position.
func (a *App) restoreLayout(ideaID string) error {
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	l, err := a.st.Layout(ideaID)
	if err != nil {
		return err
	}
	return a.placeMissing(ideaID, l)
}

// placeMissing adds the idea's memos that are not in l to it and, if there
// are any, stores it as the idea's layout. The caller holds a.layoutMu.
func (a *App) placeMissing(ideaID string, l store.Layout) error {
	memos, err := a.st.Memos(ideaID)
	if err != nil {
		return err
	}
	before := len(l)
	layout.PlaceMissing(l, memos)
	if len(l) == before {
		return nil
	}
	return a.st.SetLayout(ideaID, l)
}

// placeAnew forgets where a memo is and how large, and places it like a new
// memo, for example one that is back from the archive.
func (a *App) placeAnew(ideaID, memoID string) error {
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	l, err := a.st.Layout(ideaID)
	if err != nil {
		return err
	}
	delete(l, memoID)
	return a.placeMissing(ideaID, l)
}
