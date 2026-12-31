package layout

import (
	"fmt"
	"maps"
	"math/rand"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func TestKeepSizes(t *testing.T) {
	link := func(id string, to ...string) store.Memo {
		m := store.Memo{ID: id, Updated: time.Unix(int64(id[0]), 0)} // later letters are newer
		for _, o := range to {
			m.Links = append(m.Links, store.Link{ID: o})
		}
		return m
	}
	note := func(id string, to ...string) store.Memo {
		m := link(id, to...)
		m.Kind = "notes"
		return m
	}
	gone := link("z")
	gone.ArchivedAt, gone.ArchivedBy = time.Now(), "user"
	for _, tt := range []struct {
		name      string
		memos     []store.Memo
		bookmarks []string
		l, want   store.Layout
	}{
		{"keeps the order, aligns heights of neighbours",
			[]store.Memo{link("a", "b"), link("b", "c"), link("c")}, nil,
			store.Layout{"a": {X: 20, Y: 40, W: 560, H: 1215}, "b": {X: 630, Y: 20, W: 880, H: 1240}, "c": {X: 1550, Y: 0, W: 1340, H: 1200}},
			store.Layout{"a": {W: 560, H: 1240}, "b": {X: 640, W: 880, H: 1240}, "c": {X: 1600, W: 1340, H: 1200}}},
		{"aligns widths of cards above each other",
			[]store.Memo{link("a", "b"), link("b")}, nil,
			store.Layout{"a": {X: 10, Y: 500, W: 480, H: 200}, "b": {X: -30, Y: -100, W: 500, H: 300}},
			store.Layout{"b": {W: 500, H: 300}, "a": {Y: 340, W: 500, H: 200}}},
		{"does not align what is not linked",
			[]store.Memo{link("a"), link("b")}, nil,
			store.Layout{"a": {X: 600, W: 500, H: 300}, "b": {W: 500, H: 310}},
			store.Layout{"b": {W: 500, H: 310}, "a": {X: 580, W: 500, H: 300}}},
		{"cards never resized stay so, others take their width",
			[]store.Memo{link("a", "b"), link("b", "c"), link("c")}, nil,
			store.Layout{"a": {W: 300, H: 200}, "b": {Y: 300}, "c": {Y: 900, W: 340, H: 200}},
			store.Layout{"a": {W: 320, H: 200}, "b": {Y: 240}, "c": {Y: 720, W: 340, H: 200}}},
		{"parts overlapping cards the short way",
			[]store.Memo{link("a", "b"), link("b")}, nil,
			store.Layout{"a": {W: 400, H: 400}, "b": {X: 350, Y: 100, W: 600, H: 600}},
			store.Layout{"a": {W: 400, H: 400}, "b": {X: 480, W: 600, H: 600}}},
		{"diagonal cards keep both relations",
			[]store.Memo{link("a", "b"), link("b")}, nil,
			store.Layout{"a": {W: 400, H: 400}, "b": {X: 900, Y: 900, W: 600, H: 600}},
			store.Layout{"a": {W: 400, H: 400}, "b": {X: 480, Y: 440, W: 600, H: 600}}},
		{"bookmarked groups first, bookmarked memos where they are",
			[]store.Memo{link("a", "b"), link("b"), link("c")}, []string{"b"},
			store.Layout{"a": {W: 300, H: 200}, "b": {X: 500, W: 600, H: 600}, "c": {X: 5000, W: 200, H: 200}},
			store.Layout{"a": {W: 300, H: 200}, "b": {X: 380, W: 600, H: 600}, "c": {Y: 640, W: 200, H: 200}}},
		{"agent memos under their memo, which has room for them",
			[]store.Memo{link("a", "b"), link("b"), note("n", "a"), note("o", "n"), note("p")}, nil,
			store.Layout{"a": {W: 200, H: 200}, "b": {Y: 300, W: 600, H: 600}, "n": {X: 900}, "o": {X: 900}, "p": {X: 900}},
			store.Layout{"a": {W: 200, H: 200}, "n": {Y: 208, W: CardWidth, H: AgentCardHeight}, "o": {Y: 260, W: CardWidth, H: AgentCardHeight},
				"b": {Y: 344, W: 600, H: 600}, "p": {Y: 984, W: CardWidth, H: AgentCardHeight}}},
		{"leaves out archived memos",
			[]store.Memo{link("a", "z"), gone}, nil,
			store.Layout{"a": {X: 700, W: 300, H: 200}, "z": {W: 300, H: 210}},
			store.Layout{"a": {W: 300, H: 200}}},
	} {
		if got := KeepSizes(tt.l, tt.memos, tt.bookmarks, nil, Columns); !maps.Equal(got, tt.want) {
			t.Errorf("%s:\ngot  %v\nwant %v", tt.name, got, tt.want)
		}
	}
}

// However the cards lie, none overlap afterwards, all relations within groups
// are kept, and sizes grow by at most alignWithin. Groups of several memos have
// none beside them.
func TestKeepSizesRandom(t *testing.T) {
	for seed := range int64(1000) {
		r := rand.New(rand.NewSource(seed))
		var memos []store.Memo
		l := store.Layout{}
		for i := range 2 + r.Intn(20) {
			m := store.Memo{ID: fmt.Sprintf("m%02d", i), Updated: time.Unix(int64(r.Intn(1000)), 0)}
			if i > 0 && r.Intn(3) > 0 {
				m.Links = []store.Link{{ID: fmt.Sprintf("m%02d", r.Intn(i))}}
			}
			f := store.Frame{X: r.Intn(4000) - 1000, Y: r.Intn(3000) - 1000}
			if r.Intn(5) == 0 {
				m.Kind = "notes"
				f.W, f.H = CardWidth, AgentCardHeight
			} else if r.Intn(3) > 0 {
				f.W, f.H = MinWidth+r.Intn(700), MinHeight+r.Intn(700)
			}
			memos = append(memos, m)
			l[m.ID] = f
		}
		out := KeepSizes(l, memos, nil, nil, 6)
		if len(out) != len(l) {
			t.Fatalf("seed %d: %d of %d memos placed", seed, len(out), len(l))
		}
		full := func(l store.Layout, id string) store.Frame {
			f := l[id]
			size := Size(f)
			f.W, f.H = size.W, size.H
			return f
		}
		for i, a := range memos {
			fa := full(out, a.ID)
			if dw, dh := out[a.ID].W-l[a.ID].W, out[a.ID].H-l[a.ID].H; dw < 0 || dw > alignWithin || dh < 0 || dh > alignWithin {
				t.Fatalf("seed %d: %s went from %v to %v", seed, a.ID, l[a.ID], out[a.ID])
			}
			for _, b := range memos[:i] {
				if !apart(fa, full(out, b.ID), AgentGap, AgentGap) || !a.AgentMemo() && !b.AgentMemo() && !apart(fa, full(out, b.ID), ColumnGap, RowGap) {
					t.Fatalf("seed %d: %s %v and %s %v are too close", seed, a.ID, fa, b.ID, full(out, b.ID))
				}
			}
		}
		checkNotSideBySide(t, fmt.Sprint("seed ", seed), out, memos)
		groups, _, _ := inOrder(memos, nil)
		for _, group := range groups {
			for i, a := range group {
				for _, b := range group[:i] {
					x, y := relation(full(l, a), full(l, b), a, b)
					fa, fb := full(out, a), full(out, b)
					if x < 0 && fa.X+fa.W > fb.X || x > 0 && fb.X+fb.W > fa.X || y < 0 && fa.Y+fa.H > fb.Y || y > 0 && fb.Y+fb.H > fa.Y {
						t.Fatalf("seed %d: %s and %s changed sides", seed, a, b)
					}
				}
			}
		}
	}
}
