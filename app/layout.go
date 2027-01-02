package app

import (
	"maps"

	"github.com/severinraez/thoughttree/layout"
	"github.com/severinraez/thoughttree/store"
)

// Layout returns the positions and sizes of the idea's memos.
func (a *App) Layout(ideaID string) (store.Layout, error) { return a.st.Layout(ideaID) }

// MoveMemo puts a memo at p on the canvas. The canvas has no edges: it begins
// at its leftmost and its topmost memo, whose positions may be negative. memoID
// may also be the ID of a placeholder (see store.PlaceholderID).
func (a *App) MoveMemo(ideaID, memoID string, p store.Position) error {
	if in, ok := store.PlaceholderInput(memoID); ok {
		return a.movePlaceholder(ideaID, in, p)
	}
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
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
// that is not in it gets room for the highest card. columns is how many columns
// of cards fit into the window, or 0 if that is not known. Both are kept to
// place new memos with (see layout.Rings and layout.PlaceNew).
//
// With keepSizes, the memos keep their sizes, and those in a group stay left of
// or above each other as they are (see layout.KeepSizes).
//
// It returns the layout the memos had before, for SetLayout to undo the reset,
// or nil if they already lay like this.
func (a *App) ResetLayout(ideaID string, keepSizes bool, columns int, heights map[string]int) (before store.Layout, err error) {
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	memos, err := a.st.CanvasMemos(ideaID)
	if err != nil {
		return nil, err
	}
	bookmarks, err := a.st.Bookmarks(ideaID)
	if err != nil {
		return nil, err
	}
	before, err = a.st.Layout(ideaID)
	if err != nil {
		return nil, err
	}
	memos = withPlaceholders(memos, before)
	keepLive(before, memos)
	d := store.Drawn{Columns: columns, Cards: map[string]store.DrawnCard{}}
	for _, m := range memos {
		if h, ok := heights[m.ID]; ok {
			d.Cards[m.ID] = store.DrawnCard{Height: h, ContentVersion: m.ContentVersion}
		}
	}
	if err := a.st.SetDrawn(ideaID, d); err != nil {
		return nil, err
	}
	heights, columns = drawn(d, memos)
	var after store.Layout
	if keepSizes {
		after = layout.KeepSizes(before, memos, bookmarks, heights, columns)
	} else {
		after = layout.Rings(memos, bookmarks, heights, columns)
	}
	if err := a.st.SetLayout(ideaID, after); err != nil {
		return nil, err
	}
	a.events.publish(ideaID)
	if maps.Equal(before, after) {
		return nil, nil
	}
	return before, nil
}

// SetLayout puts the idea's memos where l has them, in the sizes it gives
// them, to undo ResetLayout. Memos may have come and gone since l was current:
// those that are missing from it are placed like new ones, and those that are
// archived or don't exist are left out.
func (a *App) SetLayout(ideaID string, l store.Layout) error {
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	memos, err := a.st.CanvasMemos(ideaID)
	if err != nil {
		return err
	}
	current, err := a.st.Layout(ideaID)
	if err != nil {
		return err
	}
	memos = withPlaceholders(memos, current)
	placed := store.Layout{}
	for id, f := range l {
		if f.W != 0 || f.H != 0 { // else it was never resized
			f.W, f.H = max(f.W, layout.MinWidth), max(f.H, layout.MinHeight)
		}
		placed[id] = f
	}
	keepLive(placed, memos)
	d, err := a.st.Drawn(ideaID)
	if err != nil {
		return err
	}
	heights, columns := drawn(d, memos)
	layout.PlaceMissing(placed, memos, heights, columns)
	if err := a.st.SetLayout(ideaID, placed); err != nil {
		return err
	}
	a.events.publish(ideaID)
	return nil
}

// keepLive removes from l all but the memos that are not archived.
func keepLive(l store.Layout, memos []store.Memo) {
	live := map[string]bool{}
	for _, m := range memos {
		live[m.ID] = !m.Archived()
	}
	maps.DeleteFunc(l, func(id string, _ store.Frame) bool { return !live[id] })
}

// drawn returns from d the heights of the cards of the memos whose content is
// still what it was then, and how many columns of cards the canvas has.
func drawn(d store.Drawn, memos []store.Memo) (heights map[string]int, columns int) {
	heights = map[string]int{}
	for _, m := range memos {
		if c, ok := d.Cards[m.ID]; ok && c.ContentVersion == m.ContentVersion {
			heights[m.ID] = c.Height
		}
	}
	columns = d.Columns
	if columns < 1 || columns > layout.Columns {
		columns = layout.Columns
	}
	return heights, columns
}

// canvasCards are the cards on an idea's canvas, for finding a place for
// another one.
type canvasCards struct {
	layout  store.Layout
	memos   []store.Memo // without the placeholders, which are in layout
	heights map[string]int
	columns int
}

func (a *App) cards(ideaID string) (c canvasCards, err error) {
	if c.layout, err = a.st.Layout(ideaID); err != nil {
		return c, err
	}
	if c.memos, err = a.st.CanvasMemos(ideaID); err != nil {
		return c, err
	}
	d, err := a.st.Drawn(ideaID)
	c.heights, c.columns = drawn(d, c.memos)
	return c, err
}

// placeNew puts m in the layout, see layout.PlaceNew.
func (c canvasCards) placeNew(m store.Memo, links []string) {
	layout.PlaceNew(c.layout, withPlaceholders(c.memos, c.layout), m, links, c.heights, c.columns)
}

// near returns f moved to the free place nearest to it.
func (c canvasCards) near(f store.Frame) store.Frame {
	return layout.PlaceNear(c.layout, withPlaceholders(c.memos, c.layout), f, c.heights)
}

// nearNew returns the place nearest to p with room for a new memo, which may
// grow to the height of a card.
func (c canvasCards) nearNew(p store.Position) store.Position {
	f := c.near(store.Frame{X: p.X, Y: p.Y, W: layout.CardWidth, H: layout.CardHeight})
	return store.Position{X: f.X, Y: f.Y}
}

// FreePlace returns where a new memo would go now if the user asked for it at p
// (see store.Input.At).
func (a *App) FreePlace(ideaID string, p store.Position) (store.Position, error) {
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	c, err := a.cards(ideaID)
	if err != nil {
		return store.Position{}, err
	}
	return c.nearNew(p), nil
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
// are any, stores it as the idea's layout. Groups of memos that are in their way
// move down (see layout.PlaceNew). The caller holds a.layoutMu.
func (a *App) placeMissing(ideaID string, l store.Layout) error {
	memos, err := a.st.CanvasMemos(ideaID)
	if err != nil {
		return err
	}
	d, err := a.st.Drawn(ideaID)
	if err != nil {
		return err
	}
	heights, columns := drawn(d, memos)
	before := len(l)
	layout.PlaceMissing(l, withPlaceholders(memos, l), heights, columns)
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
