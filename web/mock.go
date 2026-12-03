package web

import "html/template"

// The types in this file are view models for the mock-up. They will be
// replaced by the app's real ideas, memos and agent records.

type page struct {
	Ideas   []string
	Idea    string
	Memos   []memo
	Links   []link
	Control agent
	Agents  []agent
	Width   int // canvas size in pixels
	Height  int
}

type memo struct {
	ID      string
	Title   string
	Content template.HTML
	X, Y    int // position on the canvas, in pixels
	Inputs  []input
	Working []string // IDs of agents working on this memo
	Links   []string // titles of linked memos
}

type input struct {
	Target string // what the input is about, empty for the whole memo
	Text   string
	When   string
}

type agent struct {
	ID      string
	Role    string // "control" or "subagent"
	Task    string
	Status  string // "running", "idle" or "finished"
	Memo    string
	Tokens  int // total tokens used by the session
	Context int // current context size
}

// link is a curve between two memos. C1 and C2 are the x coordinates of its
// control points.
type link struct{ X1, Y1, X2, Y2, C1, C2 int }

// memoWidth is the width of a memo card in pixels (w-80 in the templates).
const memoWidth = 320

func mockPage() page {
	memos := []memo{
		{
			ID: "m1", Title: "What does a house need?", X: 40, Y: 48,
			Content: `<ul><li>Door</li><li>Window</li><li>Balcony</li><li>Roof</li></ul>`,
			Inputs:  []input{{Target: "Balcony", Text: "research alternatives", When: "2 min ago"}},
			Links:   []string{"Balcony alternatives", "Windows"},
		},
		{
			ID: "m2", Title: "Balcony alternatives", X: 440, Y: 24,
			Content: `<p>Ways to get outdoor space without a classic balcony:</p>
<ul><li><strong>French balcony:</strong> a railing in front of a full-height window. Cheap, no floor area.</li>
<li><strong>Loggia:</strong> recessed into the building, sheltered from wind and rain.</li>
<li><strong>Roof terrace:</strong> needs a flat roof and access from the stairwell.</li></ul>`,
			Working: []string{"a3"},
			Links:   []string{"What does a house need?"},
		},
		{
			ID: "m3", Title: "Windows", X: 440, Y: 480,
			Content: `<p>Triple glazing is standard for new builds in Switzerland. Wood-aluminium frames last longest; PVC is cheapest.</p>`,
			Inputs:  []input{{Text: "compare costs for 12 windows", When: "just now"}},
			Working: []string{"a4"},
			Links:   []string{"What does a house need?"},
		},
		{
			ID: "m4", Title: "Roof terrace: requirements", X: 840, Y: 80,
			Content: `<ol><li>Load-bearing flat roof (≥ 4 kN/m²)</li><li>Waterproofing with root barrier</li><li>Railing ≥ 1 m</li><li>Building permit</li></ol>`,
			Links:   []string{"Balcony alternatives"},
		},
	}
	links := []link{
		connect(memos[0], memos[1]),
		connect(memos[0], memos[2]),
		connect(memos[1], memos[3]),
	}

	return page{
		Ideas: []string{"Building a house", "Garden layout", "Trip to Japan"},
		Idea:  "Building a house",
		Memos: memos,
		Links: links,
		Control: agent{
			ID: "a1", Role: "control", Status: "idle",
			Task: "Control agent", Tokens: 412_000, Context: 118_400,
		},
		Agents: []agent{
			{ID: "a3", Role: "subagent", Status: "running", Memo: "Balcony alternatives",
				Task: "Research balcony alternatives and their trade-offs", Tokens: 38_200, Context: 31_000},
			{ID: "a4", Role: "subagent", Status: "running", Memo: "Windows",
				Task: "Estimate costs for 12 triple-glazed windows", Tokens: 9_800, Context: 9_800},
			{ID: "a2", Role: "subagent", Status: "finished", Memo: "What does a house need?",
				Task: "List what a house needs", Tokens: 14_500, Context: 14_500},
			{ID: "a5", Role: "subagent", Status: "idle", Memo: "Roof terrace: requirements",
				Task: "Summarise roof terrace requirements", Tokens: 22_100, Context: 22_100},
		},
		Width:  1240,
		Height: 800,
	}
}

// connect draws a link from the right edge of a to the left edge of b, near
// their tops (card heights are not known on the server).
func connect(a, b memo) link {
	x1, x2 := a.X+memoWidth, b.X
	bend := (x2 - x1) / 2
	return link{X1: x1, Y1: a.Y + 28, X2: x2, Y2: b.Y + 28, C1: x1 + bend, C2: x2 - bend}
}
