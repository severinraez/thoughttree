// Package layout decides where memos go on an idea's canvas. It only
// computes: positions are stored by the store and drawn by the web UI.
package layout

import (
	"slices"

	"github.com/severinraez/thoughttree/store"
)

// Size of a memo card that was not resized and the gaps between cards placed
// by Place, in pixels. CardHeight is the most such a card takes up; longer
// memos scroll.
const (
	CardWidth  = 320
	CardHeight = 440
	ColumnGap  = 80
	RowGap     = 40
)

// Columns is how many cards wide Place and Tree fill the canvas. Nine cards
// and their gaps are 3520 pixels: with the canvas's padding they fit a 4K
// screen (3840 pixels wide) at 100% zoom.
const Columns = 9

// The pitch of the grid that Place and Tree put cards on.
const (
	column = CardWidth + ColumnGap
	row    = CardHeight + RowGap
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

// Place returns a free position for a new memo linked to the memos in links,
// so that it overlaps no card in l. With a parent, the first of links that is
// in l, it goes below the parent: in the row under it, as close to its column
// as there is room, or in the rows further down. Without one it takes the
// first free place in reading order, from the top left. Either way it keeps
// within Columns columns, unless the parent itself is further right.
func Place(l store.Layout, links ...string) store.Position {
	for _, id := range links {
		parent, ok := l[id]
		if !ok {
			continue
		}
		xs := []int{parent.X} // straight below first, then alternately right and left
		for d := column; parent.X+d < Columns*column || parent.X-d >= 0; d += column {
			if x := parent.X + d; x < Columns*column {
				xs = append(xs, x)
			}
			if x := parent.X - d; x >= 0 {
				xs = append(xs, x)
			}
		}
		for y := parent.Y + row; ; y += row {
			for _, x := range xs {
				if p := (store.Position{X: x, Y: y}); free(l, p) {
					return p
				}
			}
		}
	}
	for y := 0; ; y += row {
		for x := 0; x < Columns*column; x += column {
			if p := (store.Position{X: x, Y: y}); free(l, p) {
				return p
			}
		}
	}
}

// free reports whether a card at p, with the gaps around it, overlaps none of
// the cards in l.
func free(l store.Layout, p store.Position) bool {
	for _, o := range l {
		size := Size(o)
		if p.X < o.X+size.W+ColumnGap && o.X < p.X+CardWidth+ColumnGap &&
			p.Y < o.Y+size.H+RowGap && o.Y < p.Y+CardHeight+RowGap {
			return false
		}
	}
	return true
}

// PlaceMissing adds a position to l for each of the memos that has none, in
// the order given, with Place. The others stay where they are. Archived memos
// are left out, and the places of those in l count as free.
func PlaceMissing(l store.Layout, memos []store.Memo) {
	visible := store.Layout{}
	for _, m := range memos {
		if f, ok := l[m.ID]; ok && !m.Archived() {
			visible[m.ID] = f
		}
	}
	for _, m := range memos {
		if _, ok := l[m.ID]; ok || m.Archived() {
			continue
		}
		p := Place(visible, m.LinkIDs(false)...)
		visible[m.ID] = store.Frame{X: p.X, Y: p.Y}
		l[m.ID] = visible[m.ID]
	}
}

// Tree lays out the memos that are not archived anew, as a forest of trees
// that grow downwards, at most Columns cards wide. memos are oldest first.
//
// The oldest memo not laid out yet becomes a root. Its tree holds every memo
// it can reach through links, each one under the memo it is first reached
// from (breadth first, oldest first), so that it hangs as high up as it can.
// A memo with children is centred above them; its children's subtrees are
// packed below it, side by side and wrapping once they are Columns wide. The
// trees are packed the same way. Packing puts each subtree, in order, where
// its top is highest, and of those the leftmost: so smaller subtrees fill the
// room beside taller ones and there are no large empty areas.
func Tree(memos []store.Memo) store.Layout {
	order := map[string]int{}
	byID := map[string]store.Memo{}
	for _, m := range memos {
		if !m.Archived() {
			order[m.ID] = len(order)
			byID[m.ID] = m
		}
	}
	children := map[string][]string{}
	seen := map[string]bool{}
	var roots []string
	for _, m := range memos {
		if m.Archived() || seen[m.ID] {
			continue
		}
		roots = append(roots, m.ID)
		seen[m.ID] = true
		for queue := []string{m.ID}; len(queue) > 0; queue = queue[1:] {
			id := queue[0]
			var next []string
			for _, other := range byID[id].LinkIDs(false) {
				if _, ok := order[other]; ok && !seen[other] {
					seen[other] = true
					next = append(next, other)
				}
			}
			slices.SortFunc(next, func(a, b string) int { return order[a] - order[b] })
			children[id] = next
			queue = append(queue, next...)
		}
	}

	var subtree func(id string) block
	subtree = func(id string) block {
		if len(children[id]) == 0 {
			return block{w: 1, h: 1, cells: map[string]cell{id: {}}}
		}
		var kids []block
		for _, c := range children[id] {
			kids = append(kids, subtree(c))
		}
		b := pack(kids)
		b.cells = offset(b.cells, 0, 1)
		b.cells[id] = cell{x: (b.w - 1) / 2}
		b.h++
		return b
	}
	var trees []block
	for _, r := range roots {
		trees = append(trees, subtree(r))
	}
	l := store.Layout{}
	for id, c := range pack(trees).cells {
		l[id] = store.Frame{X: c.x * column, Y: c.y * row}
	}
	return l
}

// A cell is a place on the grid, counted in columns and rows.
type cell struct{ x, y int }

// A block is a subtree laid out on the grid: w columns wide and h rows high,
// with the cell of each of its memos.
type block struct {
	w, h  int
	cells map[string]cell
}

// pack puts blocks below each other and side by side, in order, each where
// its top is highest and of those leftmost, within Columns columns.
func pack(blocks []block) block {
	var sky [Columns]int // the first free row of each column
	out := block{cells: map[string]cell{}}
	for _, b := range blocks {
		bestX, bestY := 0, -1
		for x := 0; x+b.w <= Columns; x++ {
			y := slices.Max(sky[x : x+b.w])
			if bestY < 0 || y < bestY {
				bestX, bestY = x, y
			}
		}
		for x := bestX; x < bestX+b.w; x++ {
			sky[x] = bestY + b.h
		}
		for id, c := range offset(b.cells, bestX, bestY) {
			out.cells[id] = c
		}
		out.w = max(out.w, bestX+b.w)
		out.h = max(out.h, bestY+b.h)
	}
	return out
}

// offset returns cells moved by dx columns and dy rows.
func offset(cells map[string]cell, dx, dy int) map[string]cell {
	out := make(map[string]cell, len(cells))
	for id, c := range cells {
		out[id] = cell{c.x + dx, c.y + dy}
	}
	return out
}
