package layout

import (
	"math"
	"slices"

	"github.com/severinraez/thoughttree/store"
)

// PlaceNew adds a frame to l for the memo m, which has none yet and is or will
// be linked to the memos in links. memos are all memos of the idea, m included
// or not; archived ones take up no room.
//
// Linked to memos in l, m goes near them, minding only the group of the first
// of them (see beside, and PlaceAgentMemo for an agent memo). Other groups that
// are in the way then are pushed down (see push). Without such a memo it goes
// to the first free place and nothing moves (see Place).
//
// heights has the heights of the cards that were not resized, as far as they
// are known; the others count as CardHeight high. columns is how many columns
// of cards the canvas has.
func PlaceNew(l store.Layout, memos []store.Memo, m store.Memo, links []string, heights map[string]int, columns int) {
	cards := store.Layout{} // those on the canvas, with their heights
	var others []store.Memo
	for _, o := range memos {
		f, ok := l[o.ID]
		if !ok || o.ID == m.ID || o.Archived() {
			continue
		}
		if f.H == 0 {
			f.H = cardHeight(heights, o.ID)
		}
		cards[o.ID] = f
		others = append(others, o)
	}
	links = slices.DeleteFunc(slices.Clone(links), func(id string) bool { _, ok := cards[id]; return !ok })
	if len(links) == 0 {
		if m.AgentMemo() {
			l[m.ID] = PlaceAgentMemo(cards, columns)
		} else {
			p := Place(cards, columns)
			l[m.ID] = store.Frame{X: p.X, Y: p.Y}
		}
		return
	}

	all := members(others)
	own := slices.IndexFunc(all, func(group []string) bool { return slices.Contains(group, links[0]) })
	group := store.Layout{}
	for _, id := range all[own] {
		group[id] = cards[id]
	}
	var f store.Frame
	if m.AgentMemo() {
		f = PlaceAgentMemo(group, columns, links...)
		l[m.ID] = f
	} else {
		var linked []store.Frame
		for _, id := range links {
			linked = append(linked, cards[id])
		}
		p := beside(group, linked, columns)
		f = store.Frame{X: p.X, Y: p.Y, H: cardHeight(heights, m.ID)}
		l[m.ID] = store.Frame{X: p.X, Y: p.Y}
	}
	for id, down := range push(cards, all, own, f) {
		o := l[id]
		o.Y += down
		l[id] = o
	}
}

// members returns the groups of linked memos among memos, none of which is
// archived. An agent memo belongs to the group of the first memo it links to
// that has one, as in Rings, and is a group of its own without any.
func members(memos []store.Memo) [][]string {
	all := groups(graph(slices.DeleteFunc(slices.Clone(memos), store.Memo.AgentMemo)))
	groupOf := map[string]int{}
	for i, group := range all {
		for _, id := range group {
			groupOf[id] = i
		}
	}
	eachAgentMemo(memos, func(id string) bool { _, ok := groupOf[id]; return ok }, func(m store.Memo, home string) {
		i, ok := groupOf[home]
		if !ok {
			i = len(all)
			all = append(all, nil)
		}
		all[i] = append(all[i], m.ID)
		groupOf[m.ID] = i
	})
	return all
}

// eachAgentMemo calls add for each agent memo in memos that is not archived,
// with the first memo it links to that is grouped already, or "" if there is
// none. An agent memo may link to a younger one only, so it goes on with the
// oldest that has such a memo, and takes one without only if none has.
func eachAgentMemo(memos []store.Memo, grouped func(id string) bool, add func(m store.Memo, home string)) {
	home := func(m store.Memo) string {
		links := m.LinkIDs(false)
		if i := slices.IndexFunc(links, grouped); i >= 0 {
			return links[i]
		}
		return ""
	}
	agents := slices.DeleteFunc(slices.Clone(memos), func(m store.Memo) bool { return !m.AgentMemo() || m.Archived() })
	for len(agents) > 0 {
		i := max(slices.IndexFunc(agents, func(m store.Memo) bool { return home(m) != "" }), 0)
		add(agents[i], home(agents[i]))
		agents = slices.Delete(agents, i, i+1)
	}
}

// beside returns the place nearest to the average position of linked that is
// free of the cards in group: in the columns through the first of linked, and
// level with a card of the group or right below one. It is not left of or above
// the group, and within the given columns unless a linked memo is further right.
// Of places equally near it takes the lower one, then the one further right.
func beside(group store.Layout, linked []store.Frame, columns int) store.Position {
	left := math.MaxInt
	var tops []int
	for _, f := range group {
		left = min(left, f.X)
		tops = append(tops, f.Y, f.Y+Size(f).H+RowGap)
	}
	var sumX, sumY float64
	right := (columns - 1) * column
	for _, f := range linked {
		sumX += float64(f.X)
		sumY += float64(f.Y)
		right = max(right, f.X)
	}
	x, y := sumX/float64(len(linked)), sumY/float64(len(linked))
	first := linked[0].X - (linked[0].X-left)/column*column // the leftmost column
	best, bestDist := store.Position{}, math.Inf(1)
	for _, top := range tops {
		for px := first; px <= right; px += column {
			p := store.Position{X: px, Y: top}
			if !free(group, p) {
				continue
			}
			dist := math.Hypot(float64(p.X)-x, float64(p.Y)-y)
			if dist < bestDist || dist == bestDist && (p.Y > best.Y || p.Y == best.Y && p.X > best.X) {
				best, bestDist = p, dist
			}
		}
	}
	return best
}

// push makes room for a new card f in the group all[own] by moving other groups
// down, each as a whole. It returns how far each memo of a group that moves goes
// down. cards has the cards on the canvas without f, with their heights.
//
// A group moves if its bounding box is now in that of the group with f, or of one
// that moved. The user may have put groups into each other's boxes. Those stay,
// unless their cards would be in the way.
func push(cards store.Layout, all [][]string, own int, f store.Frame) map[string]int {
	type group struct {
		cards    []store.Frame // where they were
		box      store.Frame   // where it was
		down     int
		added    []store.Frame // the new card
		addedBox store.Frame   // box with the new card
	}
	gs := make([]group, len(all))
	for i, ids := range all {
		for _, id := range ids {
			gs[i].cards = append(gs[i].cards, cards[id])
		}
		gs[i].box = bounds(gs[i].cards)
		gs[i].addedBox = gs[i].box
	}
	gs[own].added = []store.Frame{f}
	gs[own].addedBox = bounds([]store.Frame{gs[own].box, f})

	lower := func(f store.Frame, by int) store.Frame { f.Y += by; return f }
	// clash returns how much further down b must go to be clear of a.
	clash := func(a, b group) int {
		need := 0
		clear := func(a, b store.Frame) {
			if !apart(a, b, ColumnGap, RowGap) {
				need = max(need, a.Y+Size(a).H+RowGap-b.Y)
			}
		}
		if apart(a.box, b.box, ColumnGap, RowGap) {
			clear(lower(a.addedBox, a.down), lower(b.box, b.down))
			return need
		}
		for _, cb := range b.cards {
			for _, ca := range a.cards {
				if apart(ca, cb, ColumnGap, RowGap) {
					clear(lower(ca, a.down), lower(cb, b.down))
				}
			}
			for _, ca := range a.added {
				clear(ca, lower(cb, b.down))
			}
		}
		return need
	}
	var order []int
	for i := range gs {
		if i != own {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return gs[a].box.Y - gs[b].box.Y })
	down := map[string]int{}
	done := []int{own}
	for _, i := range order {
		for again := true; again; {
			again = false
			for _, j := range done {
				if need := clash(gs[j], gs[i]); need > 0 {
					gs[i].down += need
					again = true
				}
			}
		}
		done = append(done, i)
		if gs[i].down > 0 {
			for _, id := range all[i] {
				down[id] = gs[i].down
			}
		}
	}
	return down
}

// bounds returns the bounding box of cards, of which there is at least one.
func bounds(cards []store.Frame) store.Frame {
	x, y, right, bottom := math.MaxInt, math.MaxInt, math.MinInt, math.MinInt
	for _, f := range cards {
		size := Size(f)
		x, y = min(x, f.X), min(y, f.Y)
		right, bottom = max(right, f.X+size.W), max(bottom, f.Y+size.H)
	}
	return store.Frame{X: x, Y: y, W: right - x, H: bottom - y}
}
