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

func TestPlace(t *testing.T) {
	tests := []struct {
		name    string
		layout  store.Layout
		columns int
		want    store.Position
	}{
		{"first memo", nil, Columns, store.Position{X: 0, Y: 0}},
		{"goes right", store.Layout{"a": {}}, Columns, store.Position{X: column, Y: 0}},
		{"fills a hole at the top", store.Layout{"a": {}, "c": {X: 2 * column}}, Columns, store.Position{X: column, Y: 0}},
		{"starts a new row at the last column", store.Layout{"a": {}, "b": {X: column}}, 2, store.Position{X: 0, Y: row}},
		{"not above a memo dragged up a little", store.Layout{"a": {Y: -50}}, Columns, store.Position{X: column, Y: 0}},
		{"not left of a memo dragged left a little", store.Layout{"a": {X: -50}}, Columns, store.Position{X: column, Y: 0}},
		{"in the columns left of 0 that memos are in", store.Layout{"a": {X: -column - 50, Y: row}}, 2, store.Position{X: -column, Y: 0}},
		{"in the rows above 0 that memos are in", store.Layout{"a": {Y: -row - 50}, "b": {X: column}}, Columns, store.Position{X: column, Y: -row}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Place(tt.layout, tt.columns); got != tt.want {
				t.Errorf("Place = %+v; want %+v", got, tt.want)
			}
		})
	}
}

func TestFit(t *testing.T) {
	for width, want := range map[int]int{0: 1, 320: 1, 719: 1, 720: 2, 1840: 4, 3520: 9, 9000: Columns} {
		if got := Fit(width); got != want {
			t.Errorf("Fit(%d) = %d; want %d", width, got, want)
		}
	}
}

func TestPlaceMissing(t *testing.T) {
	memos := []store.Memo{ // oldest first; links go both ways
		{ID: "root", Links: []store.Link{{ID: "a"}, {ID: "b"}}},
		{ID: "a", Links: []store.Link{{ID: "root"}}},
		{ID: "b", Links: []store.Link{{ID: "later"}, {ID: "root"}}},
		{ID: "gone", ArchivedAt: time.Now(), ArchivedBy: "user"},
		{ID: "later", Links: []store.Link{{ID: "b"}}},
	}
	tests := []struct {
		name   string
		layout store.Layout
		want   store.Layout
	}{
		{"all", store.Layout{}, store.Layout{
			"root": {}, "a": {X: column}, "b": {Y: row}, "later": {X: column, Y: row}}},
		{"keeps the others", store.Layout{"root": {X: 5, Y: 6}, "a": {X: 2000}, "later": {X: 3000}}, store.Layout{
			"root": {X: 5, Y: 6}, "a": {X: 2000}, "later": {X: 3000}, "b": {X: 3000, Y: row}}},
		{"keeps sizes", store.Layout{"root": {W: 500, H: 600}, "a": {X: 2000}, "later": {X: 3000}}, store.Layout{
			"root": {W: 500, H: 600}, "a": {X: 2000}, "later": {X: 3000}, "b": {X: 3000, Y: row}}},
		{"archived take no room", store.Layout{"gone": {Y: row}, "root": {}}, store.Layout{
			"gone": {Y: row}, "root": {}, "a": {X: column}, "b": {Y: row}, "later": {X: column, Y: row}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			PlaceMissing(tt.layout, memos, nil, Columns)
			if !maps.Equal(tt.layout, tt.want) {
				t.Errorf("layout = %v; want %v", tt.layout, tt.want)
			}
		})
	}
}

func TestRings(t *testing.T) {
	at := func(x, y int) store.Frame { return store.Frame{X: x * column, Y: y * row} }
	tests := []struct {
		name  string
		memos []store.Memo
		want  store.Layout
	}{
		{"none", nil, store.Layout{}},
		{"unlinked side by side", []store.Memo{{ID: "a"}, {ID: "b"}, {ID: "c"}},
			store.Layout{"a": at(0, 0), "b": at(1, 0), "c": at(2, 0)}},
		{"children around their parent, beside it first", []store.Memo{
			{ID: "p", Links: link("a", "b", "c")}, {ID: "a", Links: link("p")}, {ID: "b", Links: link("p")}, {ID: "c", Links: link("p")}},
			store.Layout{"a": at(0, 0), "p": at(1, 0), "b": at(2, 0), "c": at(1, 1)}},
		{"linked children next to each other", []store.Memo{
			{ID: "p", Links: link("a", "b", "c", "d")}, {ID: "a", Links: link("p", "c")}, {ID: "b", Links: link("p")},
			{ID: "c", Links: link("p", "a")}, {ID: "d", Links: link("p")}},
			store.Layout{"a": at(0, 0), "p": at(1, 0), "b": at(2, 0), "c": at(0, 1), "d": at(1, 1)}},
		{"the most central memo in the middle, not the oldest", []store.Memo{
			{ID: "a", Links: link("b")}, {ID: "b", Links: link("a", "c")}, {ID: "c", Links: link("b", "d")},
			{ID: "d", Links: link("c", "e")}, {ID: "e", Links: link("d")}},
			store.Layout{"a": at(0, 0), "b": at(1, 0), "c": at(2, 0), "d": at(3, 0), "e": at(4, 0)}},
		{"groups packed side by side", []store.Memo{
			{ID: "p", Links: link("a", "b", "c")}, {ID: "a", Links: link("p")}, {ID: "b", Links: link("p")}, {ID: "c", Links: link("p")}, {ID: "x"}},
			store.Layout{"a": at(0, 0), "p": at(1, 0), "b": at(2, 0), "c": at(1, 1), "x": at(3, 0)}},
		{"archived left out", []store.Memo{
			{ID: "p", Links: link("a", "b")}, {ID: "a", Links: link("p"), ArchivedAt: time.Now(), ArchivedBy: "user"}, {ID: "b", Links: link("p")}},
			store.Layout{"b": at(0, 0), "p": at(1, 0)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Rings(tt.memos, nil, nil, Columns); !maps.Equal(got, tt.want) {
				t.Errorf("Rings = %v; want %v", got, tt.want)
			}
		})
	}
}

// A hub with more children than fit around it fills the ring around it first,
// stays within Columns columns and puts no two memos in one place.
func TestRingsHub(t *testing.T) {
	memos := []store.Memo{{ID: "p"}}
	for i := range 2 * Columns {
		id := fmt.Sprint(i)
		memos[0].Links = append(memos[0].Links, store.Link{ID: id})
		memos = append(memos, store.Memo{ID: id, Links: link("p")})
	}
	l := Rings(memos, nil, nil, Columns)
	taken := map[store.Frame]bool{}
	for id, f := range l {
		if taken[f] {
			t.Errorf("%s at %v, which is taken", id, f)
		}
		taken[f] = true
		if f.X < 0 || f.Y < 0 || f.X >= Columns*column {
			t.Errorf("%s at %v, off the canvas or beyond the columns", id, f)
		}
	}
	p := l["p"]
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if f := (store.Frame{X: p.X + dx*column, Y: p.Y + dy*row}); !taken[f] {
				t.Errorf("%v next to the hub at %v is empty", f, p)
			}
		}
	}
}

func TestRingsBookmarks(t *testing.T) {
	at := func(x, y int) store.Frame { return store.Frame{X: x * column, Y: y * row} }
	hub := []store.Memo{{ID: "x"}, {ID: "p", Links: link("a", "b")}, {ID: "a", Links: link("p")}, {ID: "b", Links: link("p")}}
	many := []store.Memo{{ID: "0"}, {ID: "1"}, {ID: "2"}, {ID: "3"}, {ID: "4"}, {ID: "x"}, {ID: "y"}}
	tests := []struct {
		name      string
		memos     []store.Memo
		bookmarks []string
		want      store.Layout
	}{
		{"its group first, itself at the top left", hub, []string{"p"},
			store.Layout{"p": at(0, 0), "a": at(1, 0), "b": at(0, 1), "x": at(2, 0)}},
		{"groups in the order bookmarked", hub, []string{"b", "x"},
			store.Layout{"b": at(0, 0), "p": at(1, 0), "a": at(2, 0), "x": at(3, 0)}},
		{"two in a group", hub, []string{"a", "b"},
			store.Layout{"a": at(0, 0), "b": at(1, 0), "p": at(1, 1), "x": at(2, 0)}},
		{"unlinked side by side", many, []string{"4", "1"},
			store.Layout{"4": at(0, 0), "1": at(1, 0), "0": at(2, 0), "2": at(3, 0), "3": at(4, 0), "x": at(5, 0), "y": at(6, 0)}},
		{"archived, agent and missing memos ignored", []store.Memo{
			{ID: "gone", ArchivedAt: time.Now(), ArchivedBy: "user"}, {ID: "a"}, {ID: "b"}, {ID: "n", Kind: store.KindNotes, Links: link("b")}},
			[]string{"gone", "n", "nope", "b"},
			store.Layout{"b": at(0, 0), "a": at(1, 0), "n": {Y: CardHeight + AgentGap, W: CardWidth, H: AgentCardHeight}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Rings(tt.memos, tt.bookmarks, nil, Columns); !maps.Equal(got, tt.want) {
				t.Errorf("Rings = %v; want %v", got, tt.want)
			}
		})
	}
}

func TestBehind(t *testing.T) {
	tests := []struct {
		a, b, c cell
		want    bool
	}{
		{cell{0, 0}, cell{2, 0}, cell{1, 0}, true},
		{cell{2, 0}, cell{0, 0}, cell{1, 0}, true},
		{cell{0, 0}, cell{2, 0}, cell{1, 1}, false},
		{cell{0, 0}, cell{2, 0}, cell{3, 0}, false},
		{cell{0, 0}, cell{0, 2}, cell{0, 1}, true},
		{cell{0, 0}, cell{1, 1}, cell{1, 0}, false},
		{cell{0, 0}, cell{2, 1}, cell{1, 0}, true},
	}
	for _, tt := range tests {
		if got := behind(tt.a, tt.b, tt.c, CardHeight); got != tt.want {
			t.Errorf("behind(%v, %v, %v) = %v; want %v", tt.a, tt.b, tt.c, got, tt.want)
		}
	}
}

// The groups the user bookmarked memos of when links ran behind unrelated
// memos: whichever memo is bookmarked, no link does so.
func TestRingsBookmarksHideNoLinks(t *testing.T) {
	memos := []store.Memo{
		{ID: "sqlite", Links: link("blobs", "cleanup")}, {ID: "blobs", Links: link("cleanup")}, {ID: "cleanup"},
		{ID: "hole", Links: link("ideas", "vm", "pod")}, {ID: "ideas", Links: link("pod")}, {ID: "vm", Links: link("pod")}, {ID: "pod"},
		{ID: "howto", Links: link("runner", "remote")}, {ID: "runner"}, {ID: "remote", Links: link("cli")}, {ID: "cli"},
		{ID: "zed"}, {ID: "deps"},
	}
	marks := [][]string{nil, {"pod", "zed", "howto", "deps", "blobs"}}
	for _, a := range memos {
		marks = append(marks, []string{a.ID})
		for _, b := range memos {
			marks = append(marks, []string{a.ID, b.ID})
		}
	}
	for _, bookmarks := range marks {
		cells := map[string]cell{}
		for id, f := range Rings(memos, bookmarks, nil, Columns) {
			cells[id] = cell{f.X / column, f.Y / row}
		}
		if len(bookmarks) > 0 && cells[bookmarks[0]] != (cell{}) {
			t.Errorf("bookmarks %v: the first is at %v", bookmarks, cells[bookmarks[0]])
		}
		for _, m := range memos {
			for _, other := range m.LinkIDs(false) {
				for id, c := range cells {
					if id != m.ID && id != other && behind(cells[m.ID], cells[other], c, CardHeight) {
						t.Errorf("bookmarks %v: the link %s to %s runs behind %s", bookmarks, m.ID, other, id)
					}
				}
			}
		}
	}
}

func link(ids ...string) []store.Link {
	var l []store.Link
	for _, id := range ids {
		l = append(l, store.Link{ID: id})
	}
	return l
}

func TestPlaceAgentMemoStacks(t *testing.T) {
	l := store.Layout{"p": {X: 400, Y: 0}}
	first := PlaceAgentMemo(l, Columns, "p")
	if first != (store.Frame{X: 400, Y: CardHeight + AgentGap, W: CardWidth, H: AgentCardHeight}) {
		t.Errorf("first = %+v", first)
	}
	l["a1"] = first
	second := PlaceAgentMemo(l, Columns, "p")
	if second.X != 400 || second.Y != first.Y+AgentCardHeight+AgentGap {
		t.Errorf("second = %+v", second)
	}
	if f := PlaceAgentMemo(l, Columns); f.H != AgentCardHeight || !freeBox(store.Layout{"p": l["p"], "a1": first}, f, 0, 0) {
		t.Errorf("unlinked = %+v", f)
	}
}

func TestRingsPutsAgentMemosUnderTheirMemo(t *testing.T) {
	memos := []store.Memo{
		{ID: "m1", Links: []store.Link{{ID: "n1"}}},
		{ID: "n1", Kind: store.KindNotes, Links: []store.Link{{ID: "m1"}}},
	}
	l := Rings(memos, nil, nil, Columns)
	if l["n1"].H != AgentCardHeight || l["n1"].X != l["m1"].X || l["n1"].Y <= l["m1"].Y {
		t.Errorf("layout = %+v", l)
	}
}

// The groups go by their memo updated last, after those with bookmarks. Agent
// memos do not count.
func TestRingsNewestFirst(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	memos := []store.Memo{
		{ID: "a", Updated: day(1), Links: link("b")}, {ID: "b", Updated: day(5), Links: link("a")},
		{ID: "c", Updated: day(4)},
		{ID: "d", Updated: day(6)},
		{ID: "e", Updated: day(2)},
		{ID: "n", Kind: store.KindNotes, Updated: day(9), Links: link("e")},
		{ID: "lone", Kind: store.KindNotes, Updated: day(9)},
	}
	for _, tt := range []struct{ bookmarks, want []string }{
		{nil, []string{"d", "a", "c", "e", "lone"}},
		{[]string{"e", "c"}, []string{"e", "c", "d", "a", "lone"}},
	} {
		l := Rings(memos, tt.bookmarks, nil, Columns)
		got := slices.SortedFunc(slices.Values([]string{"a", "c", "d", "e", "lone"}), func(a, b string) int { return l[a].X - l[b].X })
		if !slices.Equal(got, tt.want) {
			t.Errorf("bookmarks %v: groups in the order %v; want %v", tt.bookmarks, got, tt.want)
		}
		for id, f := range l {
			if id != "n" && f.Y != 0 {
				t.Errorf("bookmarks %v: %s at %v; want it in the first row", tt.bookmarks, id, f)
			}
		}
	}
}

// Whatever the groups, their bounding boxes, agent memos included, are apart,
// within the columns, and none is higher than the one before it. Those of several
// memos are not side by side.
func TestRingsKeepsGroupsApart(t *testing.T) {
	for seed := range int64(200) {
		r := rand.New(rand.NewSource(seed))
		var memos []store.Memo
		var ids [][]string // of each group, the one updated last first
		var marks []string
		for g := range 12 {
			var group []string
			add := func(kind string, links []store.Link) {
				id := fmt.Sprintf("%d-%d", g, len(group))
				memos = append(memos, store.Memo{ID: id, Kind: kind, Links: links, Updated: time.Unix(int64(1000-g), 0)})
				group = append(group, id)
			}
			add("", nil)
			for range r.Intn(3) * r.Intn(6) {
				add("", link(group[r.Intn(len(group))]))
			}
			for range r.Intn(4) {
				add(store.KindNotes, link(group[r.Intn(len(group))]))
			}
			ids = append(ids, group)
		}
		if seed%2 == 1 {
			marks = []string{ids[0][0], ids[1][0]}
		}
		r.Shuffle(len(memos), func(i, j int) { memos[i], memos[j] = memos[j], memos[i] })
		heights := map[string]int{}
		for _, m := range memos {
			if !m.AgentMemo() {
				heights[m.ID] = MinHeight + r.Intn(CardHeight-MinHeight+1)
			}
		}
		columns := 3 + r.Intn(Columns-2)
		l := Rings(memos, marks, heights, columns)
		for id, h := range heights {
			f := l[id]
			f.H = h
			l[id] = f
		}
		if len(l) != len(memos) {
			t.Fatalf("seed %d: %d of %d memos placed", seed, len(l), len(memos))
		}
		var boxes []store.Frame
		for _, group := range ids {
			box := l[group[0]]
			right, bottom := 0, 0
			for _, id := range group {
				f, size := l[id], Size(l[id])
				for other, o := range l {
					if other != id && !freeBox(store.Layout{other: o}, store.Frame{X: f.X, Y: f.Y, W: size.W, H: size.H}, 0, 0) {
						t.Errorf("seed %d: %s overlaps %s", seed, id, other)
					}
				}
				box.X, box.Y = min(box.X, f.X), min(box.Y, f.Y)
				right, bottom = max(right, f.X+size.W), max(bottom, f.Y+size.H)
			}
			box.W, box.H = right-box.X, bottom-box.Y
			if box.X < 0 || box.Y < 0 || right > columns*column-ColumnGap {
				t.Errorf("seed %d: group %s at %+v, beyond the canvas or the columns", seed, group[0], box)
			}
			for i, o := range boxes {
				if !freeBox(store.Layout{"o": o}, box, ColumnGap, RowGap) {
					t.Errorf("seed %d: group %s at %+v is too close to group %s at %+v", seed, group[0], box, ids[i][0], o)
				}
			}
			if len(boxes) > 0 {
				if prev := boxes[len(boxes)-1]; box.Y < prev.Y {
					t.Errorf("seed %d: group %s at %+v is higher than an updated later one at %+v", seed, group[0], box, prev)
				}
			}
			boxes = append(boxes, box)
		}
		checkNotSideBySide(t, fmt.Sprint("seed ", seed), l, memos)
	}
}

// checkNotSideBySide reports groups of several memos in l that are not above each
// other. The frames in l have the heights of the cards.
func checkNotSideBySide(t *testing.T, what string, l store.Layout, memos []store.Memo) {
	t.Helper()
	normal := map[string]bool{}
	for _, m := range memos {
		normal[m.ID] = !m.AgentMemo()
	}
	var boxes []store.Frame
	for _, ids := range members(memos) {
		var cards []store.Frame
		several := 0
		for _, id := range ids {
			cards = append(cards, l[id])
			if normal[id] {
				several++
			}
		}
		if several < 2 {
			continue
		}
		box := bounds(cards)
		for _, o := range boxes {
			if box.Y < o.Y+o.H+RowGap && o.Y < box.Y+box.H+RowGap {
				t.Errorf("%s: the group of %s at %v is beside one at %v", what, ids[0], box, o)
			}
		}
		boxes = append(boxes, box)
	}
}

// A row is as high as its highest card. Heights that are missing or beyond
// what a card can have are those of the highest or the lowest card.
func TestRingsHeights(t *testing.T) {
	memos := []store.Memo{ // l, p and r side by side, d below p
		{ID: "p", Links: link("l", "r", "d")}, {ID: "l"}, {ID: "r"}, {ID: "d"},
		{ID: "n", Kind: store.KindNotes, Links: link("d")},
	}
	for _, tt := range []struct {
		heights    map[string]int
		top, notes int // of d and of its agent memo
	}{
		{nil, CardHeight + RowGap, 2*CardHeight + RowGap + AgentGap},
		{map[string]int{"l": 170, "p": 200, "r": 180, "d": 150}, 200 + RowGap, 200 + RowGap + 150 + AgentGap},
		{map[string]int{"l": 170, "p": 200, "d": 150}, CardHeight + RowGap, CardHeight + RowGap + 150 + AgentGap},
		{map[string]int{"l": 1, "p": 1, "r": 1, "d": 9999}, MinHeight + RowGap, MinHeight + RowGap + CardHeight + AgentGap},
	} {
		l := Rings(memos, nil, tt.heights, Columns)
		if l["d"].Y != tt.top || l["n"].Y != tt.notes {
			t.Errorf("heights %v: d at %d, its agent memo at %d; want %d and %d", tt.heights, l["d"].Y, l["n"].Y, tt.top, tt.notes)
		}
		if l["d"].H != 0 {
			t.Errorf("heights %v: d has a set height of %d", tt.heights, l["d"].H)
		}
	}
}

// Groups come in from the right: a small one fills the room beside a large one,
// but does not go above the one before it. Those of several memos, here all that
// are larger than a card, are never side by side.
func TestPack(t *testing.T) {
	box := func(w, h int) store.Layout { return store.Layout{"": {W: w*column - ColumnGap, H: h*row - RowGap}} }
	tests := []struct {
		name    string
		blocks  []store.Layout
		columns int
		want    []cell
	}{
		{"single ones side by side", []store.Layout{box(1, 1), box(1, 1), box(1, 1)}, 4, []cell{{0, 0}, {1, 0}, {2, 0}}},
		{"large ones below each other", []store.Layout{box(2, 1), box(1, 2), box(2, 2)}, 9, []cell{{0, 0}, {0, 1}, {0, 3}}},
		{"below a large one further up", []store.Layout{box(2, 3), box(1, 1), box(2, 1), box(1, 1)}, 9, []cell{{0, 0}, {2, 0}, {0, 3}, {2, 3}}},
		{"a single one before large ones", []store.Layout{box(1, 1), box(2, 1), box(1, 2)}, 4, []cell{{0, 0}, {1, 0}, {0, 1}}},
		{"a new row", []store.Layout{box(2, 1), box(2, 1)}, 3, []cell{{0, 0}, {0, 1}}},
		{"beside a large one", []store.Layout{box(2, 2), box(1, 1), box(1, 1), box(1, 1)}, 3, []cell{{0, 0}, {2, 0}, {2, 1}, {0, 2}}},
		{"not above the one before", []store.Layout{box(2, 1), box(3, 1), box(1, 1)}, 3, []cell{{0, 0}, {0, 1}, {0, 2}}},
		{"up into the gap below a short one", []store.Layout{box(2, 2), box(1, 1), box(2, 1), box(1, 1)}, 3, []cell{{0, 0}, {2, 0}, {0, 2}, {2, 2}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var blocks []store.Layout
			var groups [][]string
			for i, b := range tt.blocks {
				blocks = append(blocks, store.Layout{fmt.Sprint(i): b[""]})
				group := []string{fmt.Sprint(i)}
				if f := b[""]; f.W > CardWidth || f.H > CardHeight {
					group = append(group, "another")
				}
				groups = append(groups, group)
			}
			l := pack(blocks, groups, tt.columns)
			for i, c := range tt.want {
				if f := l[fmt.Sprint(i)]; f.X != c.x*column || f.Y != c.y*row {
					t.Errorf("block %d at %d,%d; want %v", i, f.X, f.Y, c)
				}
			}
		})
	}
}
