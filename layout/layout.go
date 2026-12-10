// Package layout decides where memos go on an idea's canvas. It only
// computes: positions are stored by the store and drawn by the web UI.
package layout

import "github.com/severinraez/thoughttree/store"

// Size of a memo card and the gaps between cards placed by Place, in pixels.
// CardHeight is the most a card takes up; longer memos scroll.
const (
	CardWidth  = 320
	CardHeight = 440
	ColumnGap  = 80
	RowGap     = 40
)

// Place returns a free position for a new memo: one column to the right of
// its parent, or in column 0 if the parent is "" or not in l. It starts level
// with the parent and moves down until the memo overlaps no other card.
func Place(l store.Layout, parentID string) store.Position {
	var p store.Position
	if parent, ok := l[parentID]; ok {
		p = store.Position{X: parent.X + CardWidth + ColumnGap, Y: parent.Y}
	}
	for {
		below, blocked := p.Y, false
		for _, o := range l {
			if abs(o.X-p.X) < CardWidth+ColumnGap && abs(o.Y-p.Y) < CardHeight+RowGap {
				below, blocked = max(below, o.Y+CardHeight+RowGap), true
			}
		}
		if !blocked {
			return p
		}
		p.Y = below
	}
}

func abs(n int) int { return max(n, -n) }
