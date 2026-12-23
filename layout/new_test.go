package layout

import (
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func TestPlaceNew(t *testing.T) {
	// a and b are linked, x and y are on their own.
	memos := []store.Memo{{ID: "a", Links: link("b")}, {ID: "b", Links: link("a")}, {ID: "x"}, {ID: "y"}}
	short := map[string]int{"a": 200, "b": 200, "x": 200, "y": 200}
	at := func(x, y int) store.Frame { return store.Frame{X: x, Y: y} }
	tests := []struct {
		name    string
		layout  store.Layout
		links   []string
		kind    string
		heights map[string]int
		columns int
		want    store.Layout // of the new memo and those that moved
	}{
		{"beside", store.Layout{"a": at(70, 90)}, []string{"a"}, "", nil, 9, store.Layout{"new": at(70+column, 90)}},
		{"below at the last column", store.Layout{"a": {}}, []string{"a"}, "", nil, 1, store.Layout{"new": at(0, row)}},
		{"below a short card", store.Layout{"a": {}}, []string{"a"}, "", short, 9, store.Layout{"new": at(0, 240)}},
		{"below a resized card", store.Layout{"a": {W: 320, H: 150}}, []string{"a"}, "", nil, 9, store.Layout{"new": at(0, 190)}},
		{"a linked memo beyond the columns", store.Layout{"a": at(2000, 0)}, []string{"a"}, "", nil, 2, store.Layout{"new": at(2000, row)}},
		{"between two", store.Layout{"a": {}, "b": at(2*column, 0)}, []string{"a", "b"}, "", nil, 9, store.Layout{"new": at(column, 0)}},
		{"no link: the first free place, nothing moves", store.Layout{"a": {}, "x": at(column, 0)}, nil, "", nil, 2, store.Layout{"new": at(0, row)}},
		{"an unknown link counts as none", store.Layout{"a": {}}, []string{"gone"}, "", nil, 9, store.Layout{"new": at(column, 0)}},
		{"pushes the group below, and that the next", store.Layout{"a": {}, "x": at(0, 240), "y": at(0, 480)}, []string{"a"}, "", short, 9,
			store.Layout{"new": at(0, 240), "x": at(0, 720), "y": at(0, 960)}},
		{"leaves groups that are not in the way", store.Layout{"a": {}, "x": at(0, 240), "y": at(column, 0)}, []string{"a"}, "", short, 9,
			store.Layout{"new": at(0, 240), "x": at(0, 720)}},
		{"an agent memo pushes too", store.Layout{"a": {}, "x": at(0, 240)}, []string{"a"}, store.KindNotes, short, 9,
			store.Layout{"new": {Y: 208, W: CardWidth, H: AgentCardHeight}, "x": at(0, 292)}},
		// The user dragged x between a and b.
		{"leaves a group inside its box", store.Layout{"a": {}, "x": at(2*column, 0), "b": at(4*column, 0)}, []string{"a"}, "", nil, 9,
			store.Layout{"new": at(column, 0)}},
		{"but not where the card goes", store.Layout{"a": {}, "x": at(column, 0), "b": at(4*column, 0)}, []string{"a"}, "", nil, 9,
			store.Layout{"new": at(column, 0), "x": at(column, row)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := maps.Clone(tt.layout)
			maps.Copy(want, tt.want)
			got := maps.Clone(tt.layout)
			PlaceNew(got, memos, store.Memo{ID: "new", Kind: tt.kind}, tt.links, tt.heights, tt.columns)
			if !maps.Equal(got, want) {
				t.Errorf("layout = %v; want %v", got, want)
			}
		})
	}
}

func TestPlaceNewIgnoresArchived(t *testing.T) {
	memos := []store.Memo{{ID: "a"}, {ID: "gone", ArchivedAt: time.Now(), ArchivedBy: "user"}}
	l := store.Layout{"a": {}, "gone": {X: column}}
	PlaceNew(l, memos, store.Memo{ID: "new"}, []string{"a"}, nil, Columns)
	if want := (store.Layout{"a": {}, "gone": {X: column}, "new": {X: column}}); !maps.Equal(l, want) {
		t.Errorf("layout = %v; want %v", l, want)
	}
}

// After a reset, new memos keep the groups' boxes apart and within the columns,
// and other memos only move down.
func TestPlaceNewKeepsGroupsApart(t *testing.T) {
	for seed := range int64(200) {
		r := rand.New(rand.NewSource(seed))
		columns := 3 + r.Intn(Columns-2)
		heights := map[string]int{}
		var memos []store.Memo
		add := func(kind string, links []store.Link) store.Memo {
			m := store.Memo{ID: fmt.Sprint(len(memos)), Kind: kind, Links: links, Updated: time.Unix(int64(r.Intn(1000)), 0)}
			if kind == "" {
				heights[m.ID] = MinHeight + r.Intn(CardHeight-MinHeight+1)
			}
			memos = append(memos, m)
			return m
		}
		for range 10 {
			first := add("", nil).ID
			for range r.Intn(3) * r.Intn(5) {
				add("", link(first))
			}
			if r.Intn(3) == 0 {
				add(store.KindNotes, link(first))
			}
		}
		l := Rings(memos, nil, heights, columns)
		for range 8 {
			before := maps.Clone(l)
			parent := memos[r.Intn(len(memos))]
			for parent.AgentMemo() {
				parent = memos[r.Intn(len(memos))]
			}
			kind := ""
			if r.Intn(3) == 0 {
				kind = store.KindNotes
			}
			m := add(kind, link(parent.ID))
			PlaceNew(l, memos, m, []string{parent.ID}, heights, columns)
			for id, f := range before {
				if l[id].X != f.X || l[id].Y < f.Y {
					t.Fatalf("seed %d: %s moved from %v to %v", seed, id, f, l[id])
				}
			}
			cards := store.Layout{}
			for id, f := range l {
				if f.H == 0 {
					f.H = heights[id]
				}
				cards[id] = f
				rest := maps.Clone(cards)
				delete(rest, id)
				if !freeBox(rest, f, 0, 0) || f.X+Size(f).W > columns*column-ColumnGap {
					t.Fatalf("seed %d: %s at %v overlaps another card or is beyond %d columns", seed, id, f, columns)
				}
			}
			all := members(memos)
			var boxes []store.Frame
			for _, ids := range all {
				var fs []store.Frame
				for _, id := range ids {
					fs = append(fs, cards[id])
				}
				b := bounds(fs)
				if slices.ContainsFunc(boxes, func(o store.Frame) bool { return !apart(o, b, ColumnGap, RowGap) }) {
					t.Fatalf("seed %d: the group of %s at %v is in the box of another", seed, ids[0], b)
				}
				boxes = append(boxes, b)
			}
		}
	}
}
