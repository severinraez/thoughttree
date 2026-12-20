package web

import (
	"bytes"
	"fmt"
	"html/template"
	"log"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"

	"github.com/severinraez/thoughttree/layout"
	"github.com/severinraez/thoughttree/store"
)

// The types in this file are view models: what the templates show, built
// from the store's types.

// ideaPage is the data for the "idea" template.
type ideaPage struct {
	Ideas        []store.Idea // for the navigation
	Idea         store.Idea
	Memos        []memoView
	Links        []link
	Control      *agentView  // the current control agent; nil before the first input
	Active       []agentView // the other running agents, the latest first
	Idle         []agentView // the agents not running, the latest first
	Limits       limitsView
	Rate         rateView
	Suspended    suspendedView
	Updates      updatesView
	Resetting    bool // the agents are being reset
	ResetWaiting int  // agents the reset waits for
	Width        int  // canvas size in pixels
	Height       int
	CardHeight   int // the most a memo that was not resized takes up
	MinWidth     int // the least size of a memo
	MinHeight    int
	Padding      int // the least distance of a memo from the canvas's top and left edge
	LinkY        int // where links meet cards, below their top
}

// newPage is the data for the "new" template.
type newPage struct {
	Ideas []store.Idea
}

type memoView struct {
	ID      string
	IdeaID  string
	Title   string
	Content template.HTML
	// Status is the memo's status, one of store.MemoStatuses, and Questions
	// its questions for the user; both are shown above the content, and are
	// empty if there are none.
	Status    string
	Questions template.HTML
	X, Y      int // position on the canvas, in pixels
	W         int // width in pixels
	H         int // height in pixels; 0 if it follows from the content
	Inputs    []inputView
	Working   bool        // an agent is running on this memo
	Unread    *unreadView // nil if the user has seen the memo
	Links     []memoRef
}

// unreadView marks a memo an agent created or changed since the user saw it.
type unreadView struct {
	Version int    // the memo's version after the change
	Label   string // for example "updated 2 min ago"
}

func newUnreadView(c store.Change, now time.Time) *unreadView {
	v := &unreadView{Version: c.Version, Label: "new"}
	if !c.New {
		v.Label = "updated " + ago(now, c.Time)
	}
	return v
}

// memoRef names another memo, for link chips and agents. Archived is set on
// a link chip to an archived memo.
type memoRef struct {
	ID, Title string
	Archived  bool
}

type inputView struct {
	Target string // what the input is about, empty for the whole memo
	Text   template.HTML
	When   string // relative time, for example "2 min ago"
}

type agentView struct {
	ID      string
	Control bool // a control agent, perhaps a former one
	Task    string
	Status  string
	Memo    *memoRef // nil if the agent concerns no (existing) memo
	Context gauge
	Error   string

	Cancellable      bool
	ForceCancellable bool // the agents are being reset, and this one keeps the reset waiting
}

// gauge shows how much of an agent's context budget is used, in tokens.
type gauge struct{ Used, Budget int }

// gaugeArc is the length of the whole gauge around an agent's circle, in
// degrees. The template draws it from the lower left to the lower right.
const gaugeArc = 270

// Arc returns the length of the whole gauge in degrees.
func (g gauge) Arc() int { return gaugeArc }

// Fill returns the length of the used part in degrees.
func (g gauge) Fill() int {
	if g.Budget <= 0 {
		return 0
	}
	return min(gaugeArc, g.Used*gaugeArc/g.Budget)
}

// Near reports whether at least 80% of the budget is used.
func (g gauge) Near() bool { return g.Budget > 0 && g.Used*5 >= g.Budget*4 }

// newAgentView returns the view of an agent that concerns memo (nil if none)
// and has a context budget of so many tokens.
func newAgentView(a store.AgentRecord, memo *memoRef, budget int) agentView {
	v := agentView{
		ID: a.ID, Control: a.Role == store.RoleControl, Task: a.Task, Status: a.Status, Memo: memo,
		Context: gauge{Used: a.Context, Budget: budget}, Error: a.Error,
		Cancellable: a.Cancellable(),
	}
	if v.Control {
		v.Task = "Control agent"
	}
	return v
}

// Initial returns the first letter or digit of the agent's task, which marks
// the agent in the session bar.
func (a agentView) Initial() string {
	for _, r := range a.Task {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return string(unicode.ToUpper(r))
		}
	}
	return "·"
}

// link is a curve between the memos with the IDs From and To, which runs from
// (X1, Y1) to (X2, Y2) with control points (C1, Y1) and (C2, Y2).
type link struct {
	From, To               string
	X1, Y1, X2, Y2, C1, C2 int
}

const (
	linkY = 22 // links meet cards this far below their top: at the title
	// canvasPadding keeps memos at stored position 0 off the canvas edge.
	canvasPadding = 40
)

func buildIdeaPage(ideas []store.Idea, idea store.Idea, memos []store.Memo, frames store.Layout, unread store.Unread, agents []store.AgentRecord, budget func(role string) int, now time.Time) ideaPage {
	p := ideaPage{
		Ideas:      ideas,
		Idea:       idea,
		Width:      800,
		Height:     600,
		CardHeight: layout.CardHeight,
		MinWidth:   layout.MinWidth,
		MinHeight:  layout.MinHeight,
		Padding:    canvasPadding,
		LinkY:      linkY,
	}

	// at returns where a memo is drawn.
	at := func(id string) store.Frame {
		f := frames[id]
		f.X += canvasPadding
		f.Y += canvasPadding
		return f
	}

	byID := make(map[string]store.Memo, len(memos))
	for _, m := range memos {
		byID[m.ID] = m
	}
	ref := func(id string) *memoRef {
		m, ok := byID[id]
		if !ok {
			return nil
		}
		return &memoRef{ID: m.ID, Title: m.Title}
	}

	working := map[string]bool{}
	for _, a := range agents {
		if a.Status == store.StatusRunning && a.MemoID != "" {
			working[a.MemoID] = true
		}
	}

	seen := map[[2]string]bool{}
	for _, m := range memos {
		if m.Archived() {
			continue // neither its card nor its links are drawn
		}
		f, size := at(m.ID), layout.Size(frames[m.ID])
		v := memoView{
			ID: m.ID, IdeaID: idea.ID, Title: m.Title, X: f.X, Y: f.Y, W: size.W, H: f.H,
			Content: renderMarkdown(m.Content),
			Status:  m.Status,
			Inputs:  inputViews(m.Inputs, now),
			Working: working[m.ID],
		}
		if m.Questions != "" {
			v.Questions = renderMarkdown(m.Questions)
		}
		if c, ok := unread[m.ID]; ok {
			v.Unread = newUnreadView(c, now)
		}
		// Links to archived memos are listed too, marked, but not drawn.
		for _, id := range m.LinkIDs(true) {
			other, ok := byID[id]
			if !ok {
				continue
			}
			if other.Archived() {
				v.Links = append(v.Links, memoRef{ID: other.ID, Title: other.Title, Archived: true})
				continue
			}
			v.Links = append(v.Links, memoRef{ID: other.ID, Title: other.Title})
			key := [2]string{min(m.ID, id), max(m.ID, id)}
			if !seen[key] {
				seen[key] = true
				l := connect(f, at(id))
				l.From, l.To = m.ID, id
				p.Links = append(p.Links, l)
			}
		}
		p.Memos = append(p.Memos, v)
		p.Width = max(p.Width, f.X+size.W+2*canvasPadding)
		p.Height = max(p.Height, f.Y+size.H+2*canvasPadding)
	}

	// Agents are oldest first, so the last control agent is the current one.
	// It has its own place; the others go by when they last changed.
	current := -1
	for i, a := range agents {
		if a.Role == store.RoleControl {
			current = i
		}
	}
	if current >= 0 {
		v := newAgentView(agents[current], ref(agents[current].MemoID), budget(agents[current].Role))
		p.Control = &v
		agents = slices.Delete(slices.Clone(agents), current, current+1)
	}
	agents = slices.SortedStableFunc(slices.Values(agents), func(a, b store.AgentRecord) int {
		return b.Updated.Compare(a.Updated)
	})
	for _, a := range agents {
		v := newAgentView(a, ref(a.MemoID), budget(a.Role))
		if a.Status == store.StatusRunning {
			p.Active = append(p.Active, v)
		} else {
			p.Idle = append(p.Idle, v)
		}
	}
	return p
}

// Working reports whether any agent of the idea is running.
func (p ideaPage) Working() bool {
	return len(p.Active) > 0 || (p.Control != nil && p.Control.Status == store.StatusRunning)
}

func inputViews(ins []store.Input, now time.Time) []inputView {
	var vs []inputView
	for _, in := range ins {
		vs = append(vs, inputView{Target: in.Target, Text: renderMarkdown(in.Text), When: ago(now, in.Time)})
	}
	return vs
}

// connect draws a link between memos at a and b, from the right edge of the left
// one to the left edge of the right one, at their titles. Memos in the same
// column are joined by a bow to the right of both. live.ts does the same for a
// memo that is being dragged or resized.
func connect(a, b store.Frame) link {
	if b.X < a.X || (b.X == a.X && b.Y < a.Y) {
		a, b = b, a
	}
	y1, y2 := a.Y+linkY, b.Y+linkY
	x1, x2 := a.X+layout.Size(a).W, b.X
	if x2 < x1 {
		x2 += layout.Size(b).W
		bow := max(x1, x2) + 60
		return link{X1: x1, Y1: y1, X2: x2, Y2: y2, C1: bow, C2: bow}
	}
	bend := (x2 - x1) / 2
	return link{X1: x1, Y1: y1, X2: x2, Y2: y2, C1: x1 + bend, C2: x2 - bend}
}

// ago formats t relative to now, for example "2 min ago".
func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d/time.Hour))
	case now.Year() == t.Year():
		return t.Format("Jan 2")
	default:
		return t.Format("Jan 2, 2006")
	}
}

var (
	markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))
	// sanitizer is safe for concurrent use once set up.
	sanitizer = bluemonday.UGCPolicy()
)

// renderMarkdown turns Markdown into sanitized HTML.
func renderMarkdown(src string) template.HTML {
	if src == "" {
		return ""
	}
	var buf bytes.Buffer
	if err := markdown.Convert([]byte(src), &buf); err != nil {
		log.Printf("web: render markdown: %v", err)
		return template.HTML(template.HTMLEscapeString(src))
	}
	return template.HTML(sanitizer.SanitizeBytes(buf.Bytes()))
}

// navData is the data for the "header" template.
type navData struct {
	Ideas   []store.Idea
	Current string       // ID of the idea shown, "new" on the new-idea page
	Updates *updatesView // on an idea's page, for the button of the updates sidebar
}

var funcs = template.FuncMap{
	// What a message may have as images, for composer.ts.
	"imageTypes":   func() string { return strings.Join(store.ImageTypes(), ",") },
	"maxImages":    func() int { return maxImages },
	"maxImageSize": func() int { return store.MaxImageSize },

	"sessionIn": func(a agentView, ideaID string) sessionHead { return sessionHead{Agent: a, IdeaID: ideaID} },
	"nav":       func(ideas []store.Idea, current string) navData { return navData{Ideas: ideas, Current: current} },
	"navUpdates": func(ideas []store.Idea, current string, u updatesView) navData {
		return navData{Ideas: ideas, Current: current, Updates: &u}
	},
	"tokens": formatTokens,
	"rate":   formatRate,

	// The instance's label (see WithLabel); Handler replaces this one.
	"label": func() string { return "" },
}

// formatTokens formats a token count compactly, for example 112400 as "112k".
func formatTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1000:
		return fmt.Sprintf("%dk", n/1000)
	default:
		return fmt.Sprint(n)
	}
}
