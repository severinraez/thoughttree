package web

import (
	"slices"

	"github.com/severinraez/thoughttree/layout"
	"github.com/severinraez/thoughttree/store"
)

// placeholderView is a placeholder on the canvas for the memo that an input on
// the idea is expected to lead to.
type placeholderView struct {
	ID      string
	IdeaID  string
	InputID string // the input it is for, which the user can add to
	X, Y, W int
	Inputs  []cardInput // the first one, and those whose result goes into the same memo
	Working bool        // an agent is at work on one of them; else their agents are suspended
}

// cardInput is an input on a placeholder.
type cardInput struct {
	inputView
	Added bool // the user added it on the placeholder
	Read  bool // by a subagent
}

// setPlaceholders adds the placeholders that frames has a place for. The app
// adds and removes those.
func (p *ideaPage) setPlaceholders(idea store.Idea, frames store.Layout, r replies) {
	for _, in := range idea.Inputs {
		id := store.PlaceholderID(in.ID)
		f, ok := frames[id]
		if !ok {
			continue
		}
		size := layout.Size(f)
		v := placeholderView{ID: id, IdeaID: idea.ID, InputID: in.ID, X: f.X + canvasPadding, Y: f.Y + canvasPadding, W: size.W}
		for _, other := range idea.Inputs {
			if slices.Contains(r.shares.Chain(other.ID), in.ID) {
				for _, view := range inputViews([]store.Input{other}, r.now, r.refs) {
					v.Inputs = append(v.Inputs, cardInput{view, other.AddsTo != "", r.read(other.ID)})
				}
				v.Working = v.Working || len(r.working(other.ID)) > 0
			}
		}
		p.Placeholders = append(p.Placeholders, v)
		p.Width = max(p.Width, v.X+size.W+2*canvasPadding)
		p.Height = max(p.Height, v.Y+size.H+2*canvasPadding)
		p.Left, p.Top = max(p.Left, canvasPadding-v.X), max(p.Top, canvasPadding-v.Y)
	}
}
