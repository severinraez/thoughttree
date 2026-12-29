package layout

import (
	"testing"

	"github.com/severinraez/thoughttree/store"
)

func TestPlaceNear(t *testing.T) {
	memos := []store.Memo{{ID: "a"}, {ID: "b"}, {ID: "unplaced"}}
	at := func(x, y int) store.Frame { return store.Frame{X: x, Y: y, W: 400, H: 360} }
	card := func(x, y int) store.Frame { return store.Frame{X: x, Y: y, W: 300, H: 200} }
	for _, tt := range []struct {
		name string
		l    store.Layout
		f    store.Frame
		want store.Frame
	}{
		{"free", store.Layout{"a": card(0, 0)}, at(1000, 0), at(1000, 0)},
		{"an empty canvas", store.Layout{}, at(-50, 20), at(-50, 20)},
		{"right of a card", store.Layout{"a": card(0, 0)}, at(290, 10), at(300+nearGap, 10)},
		{"below a card", store.Layout{"a": card(0, 0)}, at(0, 180), at(0, 200+nearGap)},
		{"clear of two", store.Layout{"a": card(0, 0), "b": card(340, 0)}, at(300, 180), at(300, 200+nearGap)},
		{"an archived memo is not in the way", store.Layout{"gone": card(0, 0)}, at(0, 0), at(0, 0)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for range 5 { // the order of a map is random
				if got := PlaceNear(tt.l, memos, tt.f, nil); got != tt.want {
					t.Fatalf("PlaceNear = %+v, want %+v", got, tt.want)
				}
			}
		})
	}
}
