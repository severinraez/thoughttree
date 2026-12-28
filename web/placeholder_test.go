package web

import (
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// The placeholders are those in the layout, and take up room on the canvas.
func TestPlaceholders(t *testing.T) {
	now := time.Now()
	idea := store.Idea{ID: "i1", Inputs: []store.Input{{ID: "a", Text: "a *roof*"}, {ID: "b"}, {ID: "done"}}}
	frames := store.Layout{store.PlaceholderID("a"): {X: 1200, Y: 960}, store.PlaceholderID("b"): {X: -400}}
	progress := []store.InputProgress{{InputID: "a", Kind: store.InputSent}, {InputID: "b", Kind: store.InputSent}}
	agents := []store.AgentRecord{
		{ID: "c", Role: store.RoleControl, Status: store.StatusRunning, Current: &store.Message{Inputs: []string{"a"}}},
		{ID: "s", Role: store.RoleSubagent, Status: store.StatusSuspended, Queue: []store.Message{{Inputs: []string{"b"}}}},
	}
	p := ideaPage{Width: 800, Height: 600}
	p.setPlaceholders(idea, frames, newReplies(nil, progress, nil, agents, runners.Default(), nil, nil, now))
	if len(p.Placeholders) != 2 {
		t.Fatalf("%d placeholders, want 2", len(p.Placeholders))
	}
	a, b := p.Placeholders[0], p.Placeholders[1]
	if a.ID != "new-a" || a.X != 1240 || !a.Working || !strings.Contains(string(a.Input.Text), "<em>roof</em>") {
		t.Errorf("first placeholder: %+v", a)
	}
	if b.ID != "new-b" || b.Working {
		t.Errorf("second placeholder, whose agent is suspended: %+v", b)
	}
	if p.Width != 1240+320+80 || p.Height != 1000+440+80 || p.Left != 400 {
		t.Errorf("canvas %d×%d, %d to the left", p.Width, p.Height, p.Left)
	}
}

func TestPlaceholderOnPage(t *testing.T) {
	b := houseBackend()
	b.ideas[0].Inputs = append(b.ideas[0].Inputs, store.Input{ID: "in9", Text: "Compare roofs", Time: time.Now()})
	id := b.ideas[0].ID
	b.layouts[id][store.PlaceholderID("in9")] = store.Frame{X: 800}
	page := get(t, Handler(b), "/ideas/"+id).Body.String()
	for _, want := range []string{`id="new-in9" data-placeholder`, "Compare roofs", "New memo"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
}
