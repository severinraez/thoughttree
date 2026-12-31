package layout

import (
	"cmp"
	"maps"
	"slices"

	"github.com/severinraez/thoughttree/store"
)

// alignWithin is how much the heights or widths of two neighbours may differ,
// in pixels, for KeepSizes to make them the same.
const alignWithin = 30

// KeepSizes lays out the memos that are not archived anew like Rings, but keeps
// the sizes they have in l and how those linked to each other lie to one
// another: a card left of another one of its group stays left of it, and one
// above it stays above.
//
// Neighbours in a group whose sizes are nearly the same are given the same (see
// alignSizes). Then each group is closed up (see squeeze). The groups come in
// the same order as in Rings and are moved together in the same way, but a
// bookmarked memo stays at its place in its group, and a group may be wider
// than the given columns.
//
// Agent memos are stacked under the memo they belong to, which gets room for
// them. heights and columns are as in Rings.
func KeepSizes(l store.Layout, memos []store.Memo, bookmarks []string, heights map[string]int, columns int) store.Layout {
	all, _, _ := inOrder(memos, bookmarks)
	stacks := agentCards(memos)
	auto := map[string]bool{} // never resized: the height follows from the content
	var blocks []store.Layout
	for _, group := range all {
		old := store.Layout{}
		for _, id := range group {
			f := l[id]
			if f.H == 0 {
				auto[id] = true
				f.H = cardHeight(heights, id)
			}
			size := Size(f)
			old[id] = store.Frame{X: f.X, Y: f.Y, W: size.W, H: size.H}
		}
		sized := alignSizes(old, auto)
		room := map[string]store.Size{}
		for id, f := range sized {
			r := store.Size{W: f.W, H: f.H}
			if n := stacks[id]; n > 0 {
				r = store.Size{W: max(f.W, CardWidth), H: f.H + n*(AgentGap+AgentCardHeight)}
			}
			room[id] = r
		}
		block := squeeze(old, room)
		for id, p := range block {
			block[id] = store.Frame{X: p.X, Y: p.Y, W: sized[id].W, H: sized[id].H}
		}
		blocks = append(blocks, block)
	}
	out := pack(addAgentMemos(blocks, memos, columns), all, columns)
	for id := range auto {
		f := out[id]
		f.W, f.H = l[id].W, 0
		out[id] = f
	}
	return out
}

// agentCards returns how many agent memos are stacked under each memo, also by
// way of other agent memos.
func agentCards(memos []store.Memo) map[string]int {
	top := map[string]string{} // the memo at the top of the stack a memo is in
	for _, m := range memos {
		if !m.AgentMemo() && !m.Archived() {
			top[m.ID] = m.ID
		}
	}
	n := map[string]int{}
	eachAgentMemo(memos, func(id string) bool { return top[id] != "" }, func(m store.Memo, home string) {
		if home == "" {
			top[m.ID] = m.ID
			return
		}
		top[m.ID] = top[home]
		n[top[home]]++
	})
	return n
}

// relation says how a lies to b: x is -1 if a is left of b, 1 if it is right of
// b and 0 if neither; y is the same for above and below. Cards that lie
// diagonally have both. Of cards that overlap, the direction counts in which
// they overlap less. So x or y is never 0 for both.
//
// A card is only ever left of or above one whose centre is further right or
// down. So the relations of any number of cards can all be kept.
func relation(a, b store.Frame, aID, bID string) (x, y int) {
	x = cmp.Or(cmp.Compare(2*a.X+a.W, 2*b.X+b.W), cmp.Compare(aID, bID))
	y = cmp.Or(cmp.Compare(2*a.Y+a.H, 2*b.Y+b.H), cmp.Compare(aID, bID))
	overlapX, overlapY := overlap(a, b)
	switch {
	case overlapX <= 0 && overlapY <= 0:
		return x, y
	case overlapX <= overlapY:
		return x, 0
	default:
		return 0, y
	}
}

// overlap returns by how much a and b overlap in each direction; it is negative
// if there is a gap between them.
func overlap(a, b store.Frame) (x, y int) {
	return min(a.X+a.W, b.X+b.W) - max(a.X, b.X), min(a.Y+a.H, b.Y+b.H) - max(a.Y, b.Y)
}

// alignSizes returns the cards of a group, l, with the sizes of neighbours made
// the same: the heights of cards side by side and the widths of cards above each
// other, if they differ by at most alignWithin. They get the largest of them, so
// that nothing is cut off, and no card grows by more than alignWithin. Neighbours
// are cards that have no other card of the group between them.
//
// The cards in auto were never resized and stay as they are. Their width, the
// one of all such cards, counts for their neighbours; their height does not, as
// it changes with their content.
func alignSizes(l store.Layout, auto map[string]bool) store.Layout {
	ids := slices.Sorted(maps.Keys(l))
	neighbours := func(a, b string) bool {
		box := bounds([]store.Frame{l[a], l[b]})
		return !slices.ContainsFunc(ids, func(id string) bool { return id != a && id != b && !apart(l[id], box, 0, 0) })
	}
	// align gives cards next to each other the size of the largest. It returns
	// the new sizes.
	align := func(ids []string, size func(store.Frame) int, inLine func(a, b string) bool) map[string]int {
		ids = slices.SortedStableFunc(slices.Values(ids), func(a, b string) int { return cmp.Compare(size(l[b]), size(l[a])) })
		sizes := map[string]int{}
		for _, largest := range ids {
			if _, ok := sizes[largest]; ok {
				continue
			}
			sizes[largest] = size(l[largest])
			for queue := []string{largest}; len(queue) > 0; queue = queue[1:] {
				for _, id := range ids {
					less := size(l[largest]) - size(l[id])
					if _, ok := sizes[id]; ok || less > alignWithin || less > 0 && auto[id] {
						continue
					}
					if inLine(queue[0], id) && neighbours(queue[0], id) {
						sizes[id] = size(l[largest])
						queue = append(queue, id)
					}
				}
			}
		}
		return sizes
	}
	resized := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return auto[id] })
	heights := align(resized, func(f store.Frame) int { return f.H }, func(a, b string) bool {
		x, _ := relation(l[a], l[b], a, b)
		_, over := overlap(l[a], l[b])
		return x != 0 && over > 0
	})
	widths := align(ids, func(f store.Frame) int { return f.W }, func(a, b string) bool {
		_, y := relation(l[a], l[b], a, b)
		over, _ := overlap(l[a], l[b])
		return y != 0 && over > 0
	})
	out := maps.Clone(l)
	for _, id := range resized {
		f := out[id]
		f.W, f.H = widths[id], heights[id]
		out[id] = f
	}
	return out
}

// squeeze returns where the cards of a group go that lie as in l and take up
// room: as far left and up as they can with the relations they have in l and the
// usual gaps between them.
func squeeze(l store.Layout, room map[string]store.Size) store.Layout {
	out := store.Layout{}
	// By their centres, a card comes after all those left of it or above it.
	order := func(centre func(store.Frame) int) []string {
		return slices.SortedFunc(maps.Keys(l), func(a, b string) int {
			return cmp.Or(cmp.Compare(centre(l[a]), centre(l[b])), cmp.Compare(a, b))
		})
	}
	byX := order(func(f store.Frame) int { return 2*f.X + f.W })
	for i, id := range byX {
		f := out[id]
		for _, o := range byX[:i] {
			if x, _ := relation(l[o], l[id], o, id); x < 0 {
				f.X = max(f.X, out[o].X+room[o].W+ColumnGap)
			}
		}
		out[id] = f
	}
	byY := order(func(f store.Frame) int { return 2*f.Y + f.H })
	for i, id := range byY {
		f := out[id]
		for _, o := range byY[:i] {
			if _, y := relation(l[o], l[id], o, id); y < 0 {
				f.Y = max(f.Y, out[o].Y+room[o].H+RowGap)
			}
		}
		out[id] = f
	}
	return out
}
