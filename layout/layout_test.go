package layout

import (
	"fmt"
	"maps"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func TestPlace(t *testing.T) {
	last := (Columns - 1) * column
	tests := []struct {
		name   string
		layout store.Layout
		links  []string
		want   store.Position
	}{
		{"first memo", nil, nil, store.Position{X: 0, Y: 0}},
		{"no link goes right", store.Layout{"a": {}}, nil, store.Position{X: column, Y: 0}},
		{"no link fills a hole at the top", store.Layout{"a": {}, "c": {X: 2 * column}}, nil, store.Position{X: column, Y: 0}},
		{"no link wraps", row9(), nil, store.Position{X: 0, Y: row}},
		{"beside the linked memo", store.Layout{"a": {X: 70, Y: 90}}, []string{"a"}, store.Position{X: 70 + column, Y: 90}},
		{"left if right is taken", store.Layout{"a": {X: column}, "b": {X: 2 * column}}, []string{"a"}, store.Position{X: 0, Y: 0}},
		{"below if both sides are taken", store.Layout{"a": {X: column}, "b": {}, "c": {X: 2 * column}}, []string{"a"}, store.Position{X: column, Y: row}},
		{"below rather than above", store.Layout{"a": {X: column, Y: row}, "b": {Y: row}, "c": {X: 2 * column, Y: row}}, []string{"a"}, store.Position{X: column, Y: 2 * row}},
		{"between two linked memos", store.Layout{"a": {}, "b": {X: 2 * column}}, []string{"a", "b"}, store.Position{X: column, Y: 0}},
		{"near all linked memos, not just the first", store.Layout{"a": {}, "b": {X: 4 * column}, "c": {X: 4 * column, Y: 2 * row}}, []string{"a", "b", "c"}, store.Position{X: 3 * column, Y: row}},
		{"beside a tall memo", store.Layout{"a": {H: 900}}, []string{"a"}, store.Position{X: column, Y: 0}},
		{"below a wide memo", store.Layout{"a": {W: 700}}, []string{"a"}, store.Position{X: 0, Y: row}},
		{"further out when all around is taken", rows(2), []string{"a"}, store.Position{X: 0, Y: 2 * row}},
		{"not right of the columns", store.Layout{"a": {X: last}}, []string{"a"}, store.Position{X: last - column, Y: 0}},
		{"linked memo beyond the columns", store.Layout{"a": {X: last + 2*column}}, []string{"a"}, store.Position{X: last + column, Y: 0}},
		{"only linked memos in the layout count", store.Layout{"a": {}}, []string{"gone", "a"}, store.Position{X: column, Y: 0}},
		{"unknown link counts as none", store.Layout{"a": {}}, []string{"gone"}, store.Position{X: column, Y: 0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Place(tt.layout, tt.links...); got != tt.want {
				t.Errorf("Place = %+v; want %+v", got, tt.want)
			}
		})
	}
}

// rows returns a layout with the first n rows full, memo a at the top left.
func rows(n int) store.Layout {
	l := store.Layout{}
	for i := range n * Columns {
		id := "a"
		if i > 0 {
			id = fmt.Sprint(i)
		}
		l[id] = store.Frame{X: i % Columns * column, Y: i / Columns * row}
	}
	return l
}

// row9 returns a layout with the first row full.
func row9() store.Layout {
	l := store.Layout{}
	for i := range Columns {
		l[string(rune('a'+i))] = store.Frame{X: i * column}
	}
	return l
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
			"root": {X: 5, Y: 6}, "a": {X: 2000}, "later": {X: 3000}, "b": {X: 3000 - 4*column}}},
		{"keeps sizes", store.Layout{"root": {W: 500, H: 600}, "a": {X: 2000}, "later": {X: 3000}}, store.Layout{
			"root": {W: 500, H: 600}, "a": {X: 2000}, "later": {X: 3000}, "b": {X: 3000 - 4*column}}},
		{"archived take no room", store.Layout{"gone": {Y: row}, "root": {}}, store.Layout{
			"gone": {Y: row}, "root": {}, "a": {X: column}, "b": {Y: row}, "later": {X: column, Y: row}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			PlaceMissing(tt.layout, memos)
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
			if got := Rings(tt.memos, nil); !maps.Equal(got, tt.want) {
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
	l := Rings(memos, nil)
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
			if got := Rings(tt.memos, tt.bookmarks); !maps.Equal(got, tt.want) {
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
		if got := behind(tt.a, tt.b, tt.c); got != tt.want {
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
		for id, f := range Rings(memos, bookmarks) {
			cells[id] = cell{f.X / column, f.Y / row}
		}
		if len(bookmarks) > 0 && cells[bookmarks[0]] != (cell{}) {
			t.Errorf("bookmarks %v: the first is at %v", bookmarks, cells[bookmarks[0]])
		}
		for _, m := range memos {
			for _, other := range m.LinkIDs(false) {
				for id, c := range cells {
					if id != m.ID && id != other && behind(cells[m.ID], cells[other], c) {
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
	first := PlaceAgentMemo(l, "p")
	if first != (store.Frame{X: 400, Y: CardHeight + AgentGap, W: CardWidth, H: AgentCardHeight}) {
		t.Errorf("first = %+v", first)
	}
	l["a1"] = first
	second := PlaceAgentMemo(l, "p")
	if second.X != 400 || second.Y != first.Y+AgentCardHeight+AgentGap {
		t.Errorf("second = %+v", second)
	}
	if f := PlaceAgentMemo(l); f.H != AgentCardHeight || !freeBox(store.Layout{"p": l["p"], "a1": first}, f, 0, 0) {
		t.Errorf("unlinked = %+v", f)
	}
}

func TestRingsPutsAgentMemosUnderTheirMemo(t *testing.T) {
	memos := []store.Memo{
		{ID: "m1", Links: []store.Link{{ID: "n1"}}},
		{ID: "n1", Kind: store.KindNotes, Links: []store.Link{{ID: "m1"}}},
	}
	l := Rings(memos, nil)
	if l["n1"].H != AgentCardHeight || l["n1"].X != l["m1"].X || l["n1"].Y <= l["m1"].Y {
		t.Errorf("layout = %+v", l)
	}
}
