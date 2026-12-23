// Package layout decides where memos go on an idea's canvas. It only
// computes: positions are stored by the store and drawn by the web UI.
package layout

import (
	"math"
	"slices"
	"time"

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

// The gaps between the groups of linked memos that Rings lays out: wider than
// those between cards, so that the groups can be told apart.
const (
	groupGapX = 2 * ColumnGap
	groupGapY = 2 * RowGap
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
// side by side.
//
// Links between cards that are not next to each other may run behind the cards
// between them, which then look linked. So a place is worse if a link would run
// behind a card there.
//
// The groups with memos in bookmarks go first, in the order of bookmarks. Such
// a group has its first bookmarked memo at its top left instead of a central
// memo in its middle, with its other bookmarked memos close to that and the
// memos linked to them around. IDs in bookmarks that are not in memos, or of
// archived or agent memos, are ignored. The other groups follow by when one of
// their memos was last updated, newest first.
//
// Agent memos neither join groups nor count for their order. Each gets its
// compact card in the group of the first memo it links to, under that memo
// (see PlaceAgentMemo). Those that are linked to
// no group, not even through other agent memos, go last.
//
// heights has the heights of the cards as the browser draws them, by memo ID:
// each row of a group is only as high as its highest card. A memo that is not
// in it counts as CardHeight high, the most a card takes up.
//
// The groups then go in rows, in this order (see pack). No card of a group,
// not even an agent memo's, is inside the bounding box of another group.
func Rings(memos []store.Memo, bookmarks []string, heights map[string]int) store.Layout {
	normal := slices.DeleteFunc(slices.Clone(memos), store.Memo.AgentMemo)
	ids, adj := graph(normal)
	all := newestFirst(groups(ids, adj), normal)
	marked := make([][]string, len(all)) // the bookmarked memos of each group
	var order []int                      // of the groups
	for _, id := range bookmarks {
		i := slices.IndexFunc(all, func(group []string) bool { return slices.Contains(group, id) })
		if i < 0 || slices.Contains(marked[i], id) {
			continue
		}
		if marked[i] == nil {
			order = append(order, i)
		}
		marked[i] = append(marked[i], id)
	}
	for i := range all {
		if marked[i] == nil {
			order = append(order, i)
		}
	}
	var blocks []store.Layout
	blockOf := map[string]store.Layout{} // by memo ID
	for _, i := range order {
		b := ring(all[i], adj, marked[i], heights)
		blocks = append(blocks, b)
		for id := range b {
			blockOf[id] = b
		}
	}
	// The block of the first memo m links to that has one yet, or nil.
	linkedBlock := func(m store.Memo) store.Layout {
		for _, id := range m.LinkIDs(false) {
			if b := blockOf[id]; b != nil {
				return b
			}
		}
		return nil
	}
	agents := slices.DeleteFunc(slices.Clone(memos), func(m store.Memo) bool { return !m.AgentMemo() || m.Archived() })
	for len(agents) > 0 {
		// An agent memo may link to a younger one only, so look again for the
		// oldest that can go with a memo it links to.
		i := slices.IndexFunc(agents, func(m store.Memo) bool { return linkedBlock(m) != nil })
		i = max(i, 0)
		m := agents[i]
		b := linkedBlock(m)
		if b == nil {
			b = store.Layout{}
			blocks = append(blocks, b)
		}
		b[m.ID] = PlaceAgentMemo(b, m.LinkIDs(false)...)
		blockOf[m.ID] = b
		agents = slices.Delete(agents, i, i+1)
	}
	l := pack(blocks)
	for _, m := range normal {
		if f, ok := l[m.ID]; ok {
			f.H = 0 // not resized: the card's height follows from its content
			l[m.ID] = f
		}
	}
	return l
}

// newestFirst sorts groups by when one of their memos was last updated, the
// latest first. Groups updated at the same time keep their order.
func newestFirst(groups [][]string, memos []store.Memo) [][]string {
	updated := map[string]time.Time{}
	for _, m := range memos {
		updated[m.ID] = m.Updated
	}
	latest := func(group []string) time.Time {
		var t time.Time
		for _, id := range group {
			if updated[id].After(t) {
				t = updated[id]
			}
		}
		return t
	}
	return slices.SortedStableFunc(slices.Values(groups), func(a, b []string) int {
		return latest(b).Compare(latest(a))
	})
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

// ring lays out one group as described at Rings, from the top left of the
// canvas. marked are its bookmarked memos. The frames have the heights of the
// cards.
func ring(group []string, adj map[string][]string, marked []string, heights map[string]int) store.Layout {
	order := map[string]int{}
	sum := 0
	for i, id := range group {
		order[id] = i
		sum += cardHeight(heights, id)
	}
	g := &grid{cells: map[string]cell{}, adj: adj, corner: len(marked) > 0, height: sum / len(group)}
	queue := slices.Clone(marked)
	if g.corner {
		for _, id := range marked {
			// Near the corner rather than near the memos it links to.
			g.place(id, func(c cell) float64 { return pixels(c, cell{}) })
		}
	} else {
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
		g.cells[centre] = cell{}
		queue = []string{centre}
	}
	for ; len(queue) > 0; queue = queue[1:] {
		next := slices.Clone(adj[queue[0]])
		slices.SortFunc(next, func(a, b string) int { return order[a] - order[b] })
		for _, id := range next {
			if _, ok := g.cells[id]; ok {
				continue
			}
			// Near the memos it links to. A hundredth of the distance to the
			// middle is taken off, so that of cells about as near it takes
			// one further out.
			g.place(id, func(c cell) float64 {
				cost := -0.01 * pixels(c, cell{})
				for _, other := range adj[id] {
					if o, ok := g.cells[other]; ok {
						cost += pixels(c, o)
					}
				}
				return cost
			})
			queue = append(queue, id)
		}
	}
	return g.layout(heights)
}

// A grid is a group being laid out: the cells of the memos placed so far.
type grid struct {
	cells  map[string]cell
	adj    map[string][]string
	corner bool // it grows only right and down from cell{}
	height int  // the average height of the group's cards
}

// hiddenCost is what a card with a link behind it adds to the cost of a cell,
// in pixels: more than going a card further.
const hiddenCost = 2 * row

// place puts a memo on the free cell with the least cost, next to or among the
// cells taken and keeping them within Columns columns. Each card that a link
// then runs behind adds hiddenCost. Of cells that cost the same it takes the
// lowest, then the leftmost: so of a memo's children the older ones go left of
// the newer ones.
func (g *grid) place(id string, cost func(cell) float64) {
	taken := map[cell]bool{}
	minX, minY, maxX, maxY := 0, 0, 0, 0
	for _, c := range g.cells {
		taken[c] = true
		minX, minY = min(minX, c.x), min(minY, c.y)
		maxX, maxY = max(maxX, c.x), max(maxY, c.y)
	}
	best, bestCost := cell{}, math.Inf(1)
	for y := maxY + 1; y >= minY-1; y-- {
		for x := minX - 1; x <= maxX+1; x++ {
			c := cell{x, y}
			if taken[c] || max(maxX, x)-min(minX, x) >= Columns || g.corner && (x < 0 || y < 0) {
				continue
			}
			if cost := cost(c) + hiddenCost*float64(g.hidden(id, c)); cost < bestCost {
				best, bestCost = c, cost
			}
		}
	}
	g.cells[id] = best
}

// hidden counts the cards that links would newly run behind with the memo id
// at c: its own links behind other cards, and links of others behind it.
func (g *grid) hidden(id string, c cell) int {
	n := 0
	for a, ca := range g.cells {
		linked := slices.Contains(g.adj[id], a)
		for b, cb := range g.cells {
			if linked && b != a && behind(c, ca, cb, g.height) {
				n++
			}
			if a < b && slices.Contains(g.adj[a], b) && behind(ca, cb, c, g.height) {
				n++
			}
		}
	}
	return n
}

// behind reports whether the link between cards in cells a and b runs behind a
// card in cell c. It follows the curve that connect in web/view.go draws, for
// cards that are all height high.
func behind(a, b, c cell, height int) bool {
	row := height + RowGap
	dx, dy := b.x-a.x, b.y-a.y
	if max(dx, -dx) <= 1 && max(dy, -dy) <= 1 {
		return false // next to each other: it stays in the gap between them
	}
	if c.x < min(a.x, b.x) || c.x > max(a.x, b.x) || c.y < min(a.y, b.y) || c.y > max(a.y, b.y) {
		return false
	}
	const titleY = 22 // links meet the sides of cards this far below their top
	gapX := max(dx, -dx)*column - CardWidth
	gapY := max(dy, -dy)*row - height
	left, top := float64(c.x*column), float64(c.y*row)
	const steps = 64
	for i := 1; i < steps; i++ {
		// Along the curve, and at right angles to it, both from 0 to 1.
		t := float64(i) / steps
		along := 1.5*t*(1-t) + t*t*t
		across := t * t * (3 - 2*t)
		var x, y float64
		if gapY > gapX {
			p, q := a, b
			if q.y < p.y {
				p, q = q, p
			}
			x = float64(p.x*column+CardWidth/2) + across*float64((q.x-p.x)*column)
			y = float64(p.y*row+height) + along*float64(gapY)
		} else {
			p, q := a, b
			if q.x < p.x {
				p, q = q, p
			}
			x = float64(p.x*column+CardWidth) + along*float64(gapX)
			y = float64(p.y*row+titleY) + across*float64((q.y-p.y)*row)
		}
		if x > left && x < left+CardWidth && y > top && y < top+float64(height) {
			return true
		}
	}
	return false
}

// pixels returns the distance between the centres of cards in cells a and b.
func pixels(a, b cell) float64 {
	return math.Hypot(float64((a.x-b.x)*column), float64((a.y-b.y)*row))
}

// layout returns where the memos in g go on the canvas, with the leftmost and
// the topmost of them at its edges. A row is as high as its highest card.
func (g *grid) layout(heights map[string]int) store.Layout {
	minX, minY, maxY := math.MaxInt, math.MaxInt, math.MinInt
	highest := map[int]int{} // by row
	for id, c := range g.cells {
		minX, minY, maxY = min(minX, c.x), min(minY, c.y), max(maxY, c.y)
		highest[c.y] = max(highest[c.y], cardHeight(heights, id))
	}
	top := map[int]int{} // of each row
	for y := minY; y < maxY; y++ {
		top[y+1] = top[y] + highest[y] + RowGap
	}
	l := store.Layout{}
	for id, c := range g.cells {
		l[id] = store.Frame{X: (c.x - minX) * column, Y: top[c.y], H: cardHeight(heights, id)}
	}
	return l
}

// cardHeight returns the height of a memo's card in heights, as described at
// Rings.
func cardHeight(heights map[string]int, id string) int {
	if h, ok := heights[id]; ok {
		return min(max(h, MinHeight), CardHeight)
	}
	return CardHeight
}

// A cell is a place on the grid, counted in columns and rows.
type cell struct{ x, y int }

// pack puts blocks, each a group laid out from the top left of the canvas, in
// rows from left to right, in order. A block that would reach beyond Columns
// columns starts a new row, below the lowest card of the row before.
func pack(blocks []store.Layout) store.Layout {
	const width = Columns*column - ColumnGap
	out := store.Layout{}
	x, y, bottom := 0, 0, 0 // the next block's place, and where the row ends
	for _, b := range blocks {
		size := extent(b)
		if x > 0 && x+size.W > width {
			x, y = 0, bottom+groupGapY
		}
		for id, f := range b {
			f.X += x
			f.Y += y
			out[id] = f
		}
		bottom = max(bottom, y+size.H)
		x += size.W + groupGapX
	}
	return out
}

// extent returns how far the cards in l reach from the top left of the canvas.
func extent(l store.Layout) store.Size {
	var e store.Size
	for _, f := range l {
		size := Size(f)
		e.W, e.H = max(e.W, f.X+size.W), max(e.H, f.Y+size.H)
	}
	return e
}
