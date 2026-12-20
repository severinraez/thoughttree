package layout

import (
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
		parent string
		want   store.Position
	}{
		{"first memo", nil, "", store.Position{X: 0, Y: 0}},
		{"no parent goes right", store.Layout{"a": {}}, "", store.Position{X: column, Y: 0}},
		{"no parent fills a hole at the top", store.Layout{"a": {}, "c": {X: 2 * column}}, "", store.Position{X: column, Y: 0}},
		{"no parent wraps", row9(), "", store.Position{X: 0, Y: row}},
		{"below its parent", store.Layout{"a": {X: 70, Y: 90}}, "a", store.Position{X: 70, Y: 90 + row}},
		{"right of its sibling", store.Layout{"a": {}, "b": {Y: row}}, "a", store.Position{X: column, Y: row}},
		{"left of its parent if right is taken", store.Layout{"a": {X: column}, "b": {X: column, Y: row}, "c": {X: 2 * column, Y: row}}, "a", store.Position{X: 0, Y: row}},
		{"next row when the row is full", fullBelow(), "a", store.Position{X: 0, Y: 2 * row}},
		{"below a tall parent", store.Layout{"a": {H: 900}}, "a", store.Position{X: column, Y: row}},
		{"parent beyond the columns", store.Layout{"a": {X: last + 2*column}}, "a", store.Position{X: last + 2*column, Y: row}},
		{"unknown parent counts as none", store.Layout{"a": {}}, "gone", store.Position{X: column, Y: 0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Place(tt.layout, tt.parent); got != tt.want {
				t.Errorf("Place = %+v; want %+v", got, tt.want)
			}
		})
	}
}

// row9 returns a layout with the first row full.
func row9() store.Layout {
	l := store.Layout{}
	for i := range Columns {
		l[string(rune('a'+i))] = store.Frame{X: i * column}
	}
	return l
}

// fullBelow returns a layout with memo a at the top left and the row below
// it full.
func fullBelow() store.Layout {
	l := store.Layout{"a": {}}
	for i := range Columns {
		l[string(rune('b'+i))] = store.Frame{X: i * column, Y: row}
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
			"root": {}, "a": {Y: row}, "b": {X: column, Y: row}, "later": {X: column, Y: 2 * row}}},
		{"keeps the others", store.Layout{"root": {X: 5, Y: 6}, "a": {X: 2000}, "later": {X: 3000}}, store.Layout{
			"root": {X: 5, Y: 6}, "a": {X: 2000}, "later": {X: 3000}, "b": {X: 3000, Y: row}}},
		{"keeps sizes", store.Layout{"root": {W: 500, H: 600}, "a": {X: 2000}, "later": {X: 3000}}, store.Layout{
			"root": {W: 500, H: 600}, "a": {X: 2000}, "later": {X: 3000}, "b": {X: 3000, Y: row}}},
		{"archived take no room", store.Layout{"gone": {Y: row}, "root": {}}, store.Layout{
			"gone": {Y: row}, "root": {}, "a": {Y: row}, "b": {X: column, Y: row}, "later": {X: column, Y: 2 * row}}},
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

func TestTree(t *testing.T) {
	link := func(ids ...string) []store.Link {
		var l []store.Link
		for _, id := range ids {
			l = append(l, store.Link{ID: id})
		}
		return l
	}
	at := func(x, y int) store.Frame { return store.Frame{X: x * column, Y: y * row} }
	tests := []struct {
		name  string
		memos []store.Memo
		want  store.Layout
	}{
		{"none", nil, store.Layout{}},
		{"unlinked side by side", []store.Memo{{ID: "a"}, {ID: "b"}, {ID: "c"}},
			store.Layout{"a": at(0, 0), "b": at(1, 0), "c": at(2, 0)}},
		{"parent centred above its children", []store.Memo{
			{ID: "p", Links: link("a", "b", "c")}, {ID: "a", Links: link("p")}, {ID: "b", Links: link("p")}, {ID: "c", Links: link("p")}},
			store.Layout{"p": at(1, 0), "a": at(0, 1), "b": at(1, 1), "c": at(2, 1)}},
		{"children in order of age, not of links", []store.Memo{
			{ID: "p", Links: link("b", "a")}, {ID: "a", Links: link("p")}, {ID: "b", Links: link("p")}},
			store.Layout{"p": at(0, 0), "a": at(0, 1), "b": at(1, 1)}},
		{"a small tree fills the room beside a tall one", []store.Memo{
			{ID: "p", Links: link("c")}, {ID: "c", Links: link("p", "g")}, {ID: "g", Links: link("c")}, {ID: "x"}},
			store.Layout{"p": at(0, 0), "c": at(0, 1), "g": at(0, 2), "x": at(1, 0)}},
		{"reached by the shortest path", []store.Memo{ // d links to a and to the root: it hangs under the root
			{ID: "r", Links: link("a", "d")}, {ID: "a", Links: link("r", "d")}, {ID: "d", Links: link("a", "r")}},
			store.Layout{"r": at(0, 0), "a": at(0, 1), "d": at(1, 1)}},
		{"archived left out", []store.Memo{
			{ID: "p", Links: link("a", "b")}, {ID: "a", Links: link("p"), ArchivedAt: time.Now(), ArchivedBy: "user"}, {ID: "b", Links: link("p")}},
			store.Layout{"p": at(0, 0), "b": at(0, 1)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Tree(tt.memos); !maps.Equal(got, tt.want) {
				t.Errorf("Tree = %v; want %v", got, tt.want)
			}
		})
	}
}

func TestTreeWraps(t *testing.T) {
	memos := []store.Memo{{ID: "p"}}
	for i := range Columns + 2 {
		id := string(rune('a' + i))
		memos[0].Links = append(memos[0].Links, store.Link{ID: id})
		memos = append(memos, store.Memo{ID: id, Links: []store.Link{{ID: "p"}}})
	}
	l := Tree(memos)
	if got, want := l["p"], (store.Frame{X: (Columns - 1) / 2 * column}); got != want {
		t.Errorf("parent at %v; want %v", got, want)
	}
	for i := range Columns + 2 {
		id := string(rune('a' + i))
		want := store.Frame{X: i % Columns * column, Y: (1 + i/Columns) * row}
		if l[id] != want {
			t.Errorf("child %s at %v; want %v", id, l[id], want)
		}
	}
}
