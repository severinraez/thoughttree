package layout

import (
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
