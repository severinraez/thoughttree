package app

import (
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// An idea starts empty, without an agent, and gets its title from its first
// input, be it for the control agent or for a new memo.
func TestNewIdeaTitle(t *testing.T) {
	for name, o := range map[string]InputOptions{"message": {}, "new memo": {At: &store.Position{X: 10, Y: 20}}} {
		t.Run(name, func(t *testing.T) {
			a, f := newApp(t, Options{})
			idea, err := a.NewIdea()
			if err != nil {
				t.Fatal(err)
			}
			if recs, err := a.Agents(idea.ID); err != nil || len(recs) != 0 {
				t.Errorf("agents of an empty idea: %v, %v", recs, err)
			}
			for _, text := range []string{"Plan a *garden*", "And a pond"} {
				if err := a.InputWith(idea.ID, "", "", text, nil, o); err != nil {
					t.Fatal(err)
				}
				f.next(t).answer("ok")
			}
			if got, _ := a.Idea(idea.ID); got.Title != "Plan a garden" || got.Untitled {
				t.Errorf("idea = %+v", got)
			}
			if next, err := a.NewIdea(); err != nil || next.ID == idea.ID {
				t.Errorf("the next new idea is %s again, %v", next.ID, err)
			}
		})
	}
}
