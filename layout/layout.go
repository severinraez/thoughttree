// Package layout decides where memos go on an idea's canvas. It only
// computes: positions are stored by the store and drawn by the web UI.
package layout

import "github.com/severinraez/thoughttree/store"

// Size of a memo card that was not resized and the gaps between cards placed
// by Place, in pixels. CardHeight is the most such a card takes up; longer
// memos scroll.
const (
	CardWidth  = 320
	CardHeight = 440
	ColumnGap  = 80
	RowGap     = 40
)

// The least size of a memo card, in pixels: room for its header, its input
// field and a line of text.
const (
	MinWidth  = 200
	MinHeight = 120
)

// Size returns the space a memo takes up: its own size if it was resized, the
// size of a card otherwise.
func Size(f store.Frame) store.Size {
	size := store.Size{W: f.W, H: f.H}
	if size.W == 0 {
		size.W = CardWidth
	}
	if size.H == 0 {
		size.H = CardHeight
	}
	return size
}

// Place returns a free position for a new memo linked to the memos in links: one
// column to the right of its parent, the first of them that is in l, or in
// column 0 without one. It starts level with the parent and moves down until
// the memo overlaps no other card.
func Place(l store.Layout, links ...string) store.Position {
	var p store.Position
	for _, id := range links {
		if parent, ok := l[id]; ok {
			p = store.Position{X: parent.X + Size(parent).W + ColumnGap, Y: parent.Y}
			break
		}
	}
	for {
		below, blocked := p.Y, false
		for _, o := range l {
			size := Size(o)
			right, bottom := o.X+size.W+ColumnGap, o.Y+size.H+RowGap
			if p.X < right && o.X < p.X+CardWidth+ColumnGap && p.Y < bottom && o.Y < p.Y+CardHeight+RowGap {
				below, blocked = max(below, bottom), true
			}
		}
		if !blocked {
			return p
		}
		p.Y = below
	}
}

// PlaceMissing adds a position to l for each of the memos that has none, in
// the order given. The others stay where they are.
func PlaceMissing(l store.Layout, memos []store.Memo) {
	for _, m := range memos {
		if _, ok := l[m.ID]; !ok {
			p := Place(l, m.LinkIDs(false)...)
			l[m.ID] = store.Frame{X: p.X, Y: p.Y}
		}
	}
}
