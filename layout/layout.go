// Package layout decides where memos go on an idea's canvas. It only
// computes: positions are stored by the store and drawn by the web UI.
package layout

import (
	"math"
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

// AgentCardHeight is the height of an agent memo's compact card, which has
// only a header, and AgentGap the gap between such cards stacked under the
// memo they belong to.
const (
	AgentCardHeight = 44
	AgentGap        = 8
)

// Columns is how many cards wide Place and Rings fill the canvas. Nine cards
// and their gaps are 3520 pixels: with the canvas's padding they fit a 4K
// screen (3840 pixels wide) at 100% zoom.
const Columns = 9

// The pitch of the grid that Place and Rings put cards on.
const (
	column = CardWidth + ColumnGap
	row    = CardHeight + RowGap
)

// BookmarkColumns is how many bookmarked memos Rings puts side by side. Four
// cards fit a window 1920 pixels wide at 100% zoom, so that they are in view.
const BookmarkColumns = 4

// The least size of a memo card, in pixels: room for its header, its input
// field and a line of text.
const (
	MinWidth  = 200
	MinHeight = 140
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
// so that it overlaps no card in l. It aims for the average position of the
// linked memos that are in l and takes the free place nearest to it, on a grid
// of card places that runs through the first of them: so a memo linked to one
// memo goes right beside it, or above or below it, and one linked to two goes
// between them. Of places equally near it takes the lower one, then the one
// further right. It keeps to the canvas and within Columns columns, unless a
// linked memo itself is further right. Without linked memos in l it takes the
// first free place in reading order, from the top left.
func Place(l store.Layout, links ...string) store.Position {
	var linked []store.Frame
	for _, id := range links {
		if f, ok := l[id]; ok {
			linked = append(linked, f)
		}
	}
	if len(linked) > 0 {
		return near(l, linked)
	}
	for y := 0; ; y += row {
		for x := 0; x < Columns*column; x += column {
			if p := (store.Position{X: x, Y: y}); free(l, p) {
				return p
			}
		}
	}
}

// near returns the free place in l nearest to the average position of
// linked, on the grid through linked[0], as described at Place.
func near(l store.Layout, linked []store.Frame) store.Position {
	anchor := linked[0]
	var sumX, sumY float64
	maxX := (Columns - 1) * column
	for _, f := range linked {
		sumX += float64(f.X)
		sumY += float64(f.Y)
		maxX = max(maxX, f.X)
	}
	tx, ty := sumX/float64(len(linked)), sumY/float64(len(linked))
	// The grid place nearest the target, in columns and rows from the anchor.
	ci := int(math.Round((tx - float64(anchor.X)) / column))
	cj := int(math.Round((ty - float64(anchor.Y)) / row))
	dist := func(p store.Position) float64 {
		dx, dy := float64(p.X)-tx, float64(p.Y)-ty
		return dx*dx + dy*dy
	}
	better := func(p, q store.Position) bool { // p is nearer than q, or as near and lower or further right
		if dp, dq := dist(p), dist(q); dp != dq {
			return dp < dq
		}
		if p.Y != q.Y {
			return p.Y > q.Y
		}
		return p.X > q.X
	}
	// Search squares of places of growing radius r around (ci, cj). A place
	// outside the square is more than r+½ places from the target, so the best
	// in the square is the nearest of all once it is at most that far.
	for r := 0; ; r++ {
		var best store.Position
		found := false
		for j := cj - r; j <= cj+r; j++ {
			for i := ci - r; i <= ci+r; i++ {
				p := store.Position{X: anchor.X + i*column, Y: anchor.Y + j*row}
				if p.X < 0 || p.Y < 0 || p.X > maxX || !free(l, p) {
					continue
				}
				if !found || better(p, best) {
					best, found = p, true
				}
			}
		}
		if reach := (float64(r) + 0.5) * column; found && dist(best) <= reach*reach {
			return best
		}
	}
}

// free reports whether a card at p, with the gaps around it, overlaps none of
// the cards in l.
func free(l store.Layout, p store.Position) bool {
	return freeBox(l, store.Frame{X: p.X, Y: p.Y, W: CardWidth, H: CardHeight}, ColumnGap, RowGap)
}

// freeBox reports whether f, with gaps of gapX and gapY around it, overlaps
// none of the cards in l.
func freeBox(l store.Layout, f store.Frame, gapX, gapY int) bool {
	for _, o := range l {
		size := Size(o)
		if f.X < o.X+size.W+gapX && o.X < f.X+f.W+gapX &&
			f.Y < o.Y+size.H+gapY && o.Y < f.Y+f.H+gapY {
			return false
		}
	}
	return true
}

// PlaceAgentMemo returns a free frame for the compact card of a new agent
// memo linked to the memos in links: as wide as a card and AgentCardHeight
// high. It goes right under the first of the linked memos that is in l, at
// its left edge, below the agent cards already there, in steps smaller than a
// card place, so that several stack under one memo. Without a linked memo in
// l, it takes a card place as Place does.
func PlaceAgentMemo(l store.Layout, links ...string) store.Frame {
	for _, id := range links {
		parent, ok := l[id]
		if !ok {
			continue
		}
		size := Size(parent)
		f := store.Frame{X: parent.X, Y: parent.Y + size.H + AgentGap, W: CardWidth, H: AgentCardHeight}
		for range 200 {
			if freeBox(l, f, AgentGap, AgentGap) {
				return f
			}
			f.Y += AgentCardHeight + AgentGap
		}
		break
	}
	p := Place(l, links...)
	return store.Frame{X: p.X, Y: p.Y, W: CardWidth, H: AgentCardHeight}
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
		if m.AgentMemo() {
			visible[m.ID] = PlaceAgentMemo(visible, m.LinkIDs(false)...)
		} else {
			p := Place(visible, m.LinkIDs(false)...)
			visible[m.ID] = store.Frame{X: p.X, Y: p.Y}
		}
		l[m.ID] = visible[m.ID]
	}
}

// Rings lays out the memos that are not archived anew, each group of memos
// linked to each other around its most central memo, on a grid at most
// Columns cards wide. memos are oldest first.
//
// The most central memo of a group is the one with the fewest links to go to
// the one furthest from it; of those the one with the most links, then the
// oldest. It goes in the middle. The other memos are placed breadth first from
// it, those reached from the same memo oldest first. Each goes on the free
// place nearest to all the memos it links to that are placed already, and of
// those slightly preferring places further from the middle: so a memo's
// children fill the ring around it, and children linked to each other end up
// side by side. The groups are then packed side by side and below each other,
// each where its top is highest and of those leftmost, so that there are no
// large empty areas.
//
// The memos in bookmarks go first, in that order, in rows of BookmarkColumns
// from the top left. They are not part of the groups, so memos linked to each
// other only through a bookmarked one are groups of their own. The groups fill
// the room beside and below the bookmarked memos, those linked to one of them
// first. IDs in bookmarks that are not in memos, or of archived or agent memos,
// are ignored.
//
// Agent memos are left out of the rings: each then gets its compact card
// under the memo it links to, with PlaceMissing.
func Rings(memos []store.Memo, bookmarks []string) store.Layout {
	normal := slices.DeleteFunc(slices.Clone(memos), store.Memo.AgentMemo)
	ids, links := graph(normal)
	var top []string // the bookmarked memos on the canvas
	for _, id := range bookmarks {
		if slices.Contains(ids, id) && !slices.Contains(top, id) {
			top = append(top, id)
		}
	}
	ids, adj := graph(slices.DeleteFunc(normal, func(m store.Memo) bool { return slices.Contains(top, m.ID) }))
	rest := groups(ids, adj)
	// rank is the place in top of the first memo that group links to.
	rank := func(group []string) int {
		i := slices.IndexFunc(top, func(b string) bool {
			return slices.ContainsFunc(group, func(id string) bool { return slices.Contains(links[id], b) })
		})
		if i < 0 {
			return len(top)
		}
		return i
	}
	slices.SortStableFunc(rest, func(a, b []string) int { return rank(a) - rank(b) })
	var blocks []block
	for _, group := range rest {
		blocks = append(blocks, ring(group, adj))
	}
	l := store.Layout{}
	for id, c := range pack(top, blocks).cells {
		l[id] = store.Frame{X: c.x * column, Y: c.y * row}
	}
	// Under the first linked memo that has a place.
	for _, m := range memos {
		if !m.AgentMemo() || m.Archived() {
			continue
		}
		l[m.ID] = PlaceAgentMemo(l, m.LinkIDs(false)...)
	}
	return l
}

// graph returns the ids of the memos that are not archived, oldest first, and
// the links between them, both ways and each once.
func graph(memos []store.Memo) ([]string, map[string][]string) {
	var ids []string
	visible := map[string]bool{}
	for _, m := range memos {
		if !m.Archived() {
			ids = append(ids, m.ID)
			visible[m.ID] = true
		}
	}
	adj := map[string][]string{}
	add := func(a, b string) {
		if a != b && !slices.Contains(adj[a], b) {
			adj[a] = append(adj[a], b)
		}
	}
	for _, m := range memos {
		if !visible[m.ID] {
			continue
		}
		for _, other := range m.LinkIDs(false) {
			if visible[other] {
				add(m.ID, other)
				add(other, m.ID)
			}
		}
	}
	return ids, adj
}

// distances returns how many links each memo that can be reached from start
// is away from it.
func distances(start string, adj map[string][]string) map[string]int {
	d := map[string]int{start: 0}
	for queue := []string{start}; len(queue) > 0; queue = queue[1:] {
		for _, other := range adj[queue[0]] {
			if _, ok := d[other]; !ok {
				d[other] = d[queue[0]] + 1
				queue = append(queue, other)
			}
		}
	}
	return d
}

// groups splits ids into groups of memos linked to each other, directly or
// not. Groups and the ids in them keep the order of ids.
func groups(ids []string, adj map[string][]string) [][]string {
	seen := map[string]bool{}
	var out [][]string
	for _, id := range ids {
		if seen[id] {
			continue
		}
		reached := distances(id, adj)
		var group []string
		for _, m := range ids {
			if _, ok := reached[m]; ok {
				group = append(group, m)
				seen[m] = true
			}
		}
		out = append(out, group)
	}
	return out
}

// ring lays out one group as described at Rings.
func ring(group []string, adj map[string][]string) block {
	order := map[string]int{}
	for i, id := range group {
		order[id] = i
	}
	centre, centreEcc := "", 0
	for _, id := range group {
		ecc := 0
		for _, d := range distances(id, adj) {
			ecc = max(ecc, d)
		}
		if centre == "" || ecc < centreEcc || ecc == centreEcc && len(adj[id]) > len(adj[centre]) {
			centre, centreEcc = id, ecc
		}
	}
	cells := map[string]cell{centre: {}}
	for queue := []string{centre}; len(queue) > 0; queue = queue[1:] {
		next := slices.Clone(adj[queue[0]])
		slices.SortFunc(next, func(a, b string) int { return order[a] - order[b] })
		for _, id := range next {
			if _, ok := cells[id]; !ok {
				cells[id] = nearest(cells, adj[id])
				queue = append(queue, id)
			}
		}
	}
	return normalise(cells)
}

// nearest returns the free cell, next to or among cells and keeping them
// within Columns columns, with the least distance to the cells of the memos
// in links that are placed already, in pixels from centre to centre. A
// hundredth of the distance to the middle, cell{}, is taken off, so that of
// cells about as near it takes one further out. Of cells equally near it takes
// the lowest, then the leftmost: so of a memo's children the older ones go
// left of the newer ones.
func nearest(cells map[string]cell, links []string) cell {
	taken := map[cell]bool{}
	minX, minY, maxX, maxY := 0, 0, 0, 0
	for _, c := range cells {
		taken[c] = true
		minX, minY = min(minX, c.x), min(minY, c.y)
		maxX, maxY = max(maxX, c.x), max(maxY, c.y)
	}
	best, bestCost := cell{}, math.Inf(1)
	for y := maxY + 1; y >= minY-1; y-- {
		for x := minX - 1; x <= maxX+1; x++ {
			c := cell{x, y}
			if taken[c] || max(maxX, x)-min(minX, x) >= Columns {
				continue
			}
			cost := -0.01 * pixels(c, cell{})
			for _, id := range links {
				if o, ok := cells[id]; ok {
					cost += pixels(c, o)
				}
			}
			if cost < bestCost {
				best, bestCost = c, cost
			}
		}
	}
	return best
}

// pixels returns the distance between the centres of cards in cells a and b.
func pixels(a, b cell) float64 {
	return math.Hypot(float64((a.x-b.x)*column), float64((a.y-b.y)*row))
}

// normalise returns cells as a block, moved so that its top left cell is at
// column and row 0.
func normalise(cells map[string]cell) block {
	minX, minY, maxX, maxY := math.MaxInt, math.MaxInt, math.MinInt, math.MinInt
	for _, c := range cells {
		minX, minY = min(minX, c.x), min(minY, c.y)
		maxX, maxY = max(maxX, c.x), max(maxY, c.y)
	}
	return block{w: maxX - minX + 1, h: maxY - minY + 1, cells: offset(cells, -minX, -minY)}
}

// A cell is a place on the grid, counted in columns and rows.
type cell struct{ x, y int }

// A block is a group of memos laid out on the grid: w columns wide and h rows high,
// with the cell of each of its memos.
type block struct {
	w, h  int
	cells map[string]cell
}

// pack puts the memos in top in rows of BookmarkColumns from the top left, then
// blocks below each other and side by side, in order, each where its top is
// highest and of those leftmost, within Columns columns.
func pack(top []string, blocks []block) block {
	var sky [Columns]int // the first free row of each column
	out := block{cells: map[string]cell{}}
	for i, id := range top {
		c := cell{i % BookmarkColumns, i / BookmarkColumns}
		out.cells[id] = c
		sky[c.x] = c.y + 1
		out.w, out.h = max(out.w, c.x+1), max(out.h, c.y+1)
	}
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
