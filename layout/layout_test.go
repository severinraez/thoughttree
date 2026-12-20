package layout

import (
	"maps"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

func TestPlace(t *testing.T) {
	const (
		column = CardWidth + ColumnGap
		row    = CardHeight + RowGap
	)
	tests := []struct {
		name   string
		layout store.Layout
		parent string
		want   store.Position
	}{
		{"first memo", nil, "", store.Position{X: 0, Y: 0}},
		{"no parent goes below in column 0", store.Layout{"a": {}}, "", store.Position{X: 0, Y: row}},
		{"right of its parent", store.Layout{"a": {X: 70, Y: 90}}, "a", store.Position{X: 70 + column, Y: 90}},
		{"below its sibling", store.Layout{"a": {}, "b": {X: column}}, "a", store.Position{X: column, Y: row}},
		{"fills a gap", store.Layout{"a": {}, "b": {X: column}, "c": {X: column, Y: 2 * row}}, "a", store.Position{X: column, Y: row}},
		{"gap too small", store.Layout{"a": {}, "b": {X: column}, "c": {X: column, Y: 2*row - 1}}, "a", store.Position{X: column, Y: 3*row - 1}},
		{"avoids a card between columns", store.Layout{"a": {}, "b": {X: column + 100, Y: 50}}, "a", store.Position{X: column, Y: 50 + row}},
		{"right of a wide parent", store.Layout{"a": {W: 600}}, "a", store.Position{X: 600 + ColumnGap, Y: 0}},
		{"below a tall sibling", store.Layout{"a": {}, "b": {X: column, H: 900}}, "a", store.Position{X: column, Y: 900 + RowGap}},
		{"below a short sibling", store.Layout{"a": {}, "b": {X: column, H: 200}}, "a", store.Position{X: column, Y: 200 + RowGap}},
		{"avoids a wide card from the left", store.Layout{"a": {X: 500}, "b": {W: 1000, H: 300}}, "a", store.Position{X: 500 + column, Y: 300 + RowGap}},
		{"next to a narrow card", store.Layout{"a": {}, "b": {X: column - ColumnGap - MinWidth, W: MinWidth}}, "a", store.Position{X: column, Y: 0}},
		{"unknown parent counts as none", store.Layout{"a": {}}, "gone", store.Position{X: 0, Y: row}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Place(tt.layout, tt.parent); got != tt.want {
				t.Errorf("Place = %+v; want %+v", got, tt.want)
			}
		})
	}
}

func TestPlaceMissing(t *testing.T) {
	const (
		column = CardWidth + ColumnGap
		row    = CardHeight + RowGap
	)
	memos := []store.Memo{ // oldest first; links go both ways
		{ID: "root", Links: []store.Link{{ID: "a"}, {ID: "b"}}},
		{ID: "a", Links: []store.Link{{ID: "root"}}},
		{ID: "b", Links: []store.Link{{ID: "later"}, {ID: "root"}}},
		{ID: "later", Links: []store.Link{{ID: "b"}}},
	}
	tests := []struct {
		name   string
		layout store.Layout
		want   store.Layout
	}{
		{"all", store.Layout{}, store.Layout{
			"root": {}, "a": {X: column}, "b": {X: column, Y: row}, "later": {X: 2 * column, Y: row}}},
		{"keeps the others", store.Layout{"root": {X: 5, Y: 6}, "a": {X: 2000}, "later": {X: 3000}}, store.Layout{
			"root": {X: 5, Y: 6}, "a": {X: 2000}, "later": {X: 3000}, "b": {X: 3000 + column}}},
		{"keeps sizes", store.Layout{"root": {W: 500, H: 600}, "a": {X: 2000}, "later": {X: 3000}}, store.Layout{
			"root": {W: 500, H: 600}, "a": {X: 2000}, "later": {X: 3000}, "b": {X: 3000 + column}}},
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
