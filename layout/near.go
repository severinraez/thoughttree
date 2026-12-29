package layout

import (
	"math"

	"github.com/severinraez/thoughttree/store"
)

// nearGap is the least distance of a card placed by PlaceNear from others. It is
// less than between cards of the grid, so that the card stays close.
const nearGap = 24

// PlaceNear returns f moved to the free place nearest to it, for a new card of
// a set size. Nothing else moves. memos and heights are as for PlaceNew.
func PlaceNear(l store.Layout, memos []store.Memo, f store.Frame, heights map[string]int) store.Frame {
	cards := store.Layout{}
	for _, m := range memos {
		o, ok := l[m.ID]
		if !ok || m.Archived() {
			continue
		}
		if o.H == 0 {
			o.H = cardHeight(heights, m.ID)
		}
		cards[m.ID] = o
	}
	// The nearest free place is f's own, or it touches cards: one on the left or
	// right, one above or below, or both.
	xs, ys := []int{f.X}, []int{f.Y}
	for _, o := range cards {
		size := Size(o)
		xs = append(xs, o.X+size.W+nearGap, o.X-f.W-nearGap)
		ys = append(ys, o.Y+size.H+nearGap, o.Y-f.H-nearGap)
	}
	best, bestDist := f, math.Inf(1)
	for _, x := range xs {
		for _, y := range ys {
			dist := math.Hypot(float64(x-f.X), float64(y-f.Y))
			// The order of cards is random, so ties need a rule.
			if dist > bestDist || dist == bestDist && (y < best.Y || y == best.Y && x <= best.X) {
				continue
			}
			if p := (store.Frame{X: x, Y: y, W: f.W, H: f.H}); freeBox(cards, p, nearGap, nearGap) {
				best, bestDist = p, dist
			}
		}
	}
	return best
}
