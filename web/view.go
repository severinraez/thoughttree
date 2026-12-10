package web

import (
	"bytes"
	"cmp"
	"fmt"
	"html/template"
	"log"
	"slices"
	"time"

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
	Inputs       []inputView // the idea's own inputs, newest last
	Memos        []memoView
	Links        []link
	Control      *agentView // the current control agent; nil before the first input
	Agents       []agentView
	Running      int // running subagents
	MaxSubagents int
	RotateAt     int
	Width        int // canvas size in pixels
	Height       int
	CardWidth    int // memo card size in pixels; the height is the maximum
	CardHeight   int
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
	X, Y    int // position on the canvas, in pixels
	Inputs  []inputView
	Working bool // an agent is running on this memo
	Links   []memoRef
}

// memoRef names another memo, for link chips and agents.
type memoRef struct{ ID, Title string }

type inputView struct {
	Target string // what the input is about, empty for the whole memo
	Text   string
	When   string // relative time, for example "2 min ago"
}

type agentView struct {
	ID      string
	Task    string
	Status  string
	Memo    *memoRef // nil if the agent concerns no (existing) memo
	Tokens  int
	Context int
	Result  template.HTML // the last answer, rendered
	Error   string

	Cancellable bool
}

// Done reports whether the agent has stopped working for now, so that it is
// shown dimmed.
func (a agentView) Done() bool {
	return a.Status != store.StatusRunning && a.Status != store.StatusIdle
}

// link is a curve between two memos: from (X1, Y1) to (X2, Y2) with control
// points (C1, Y1) and (C2, Y2).
type link struct{ X1, Y1, X2, Y2, C1, C2 int }

const (
	linkY = 22 // links meet cards this far below their top: at the title
	// canvasPadding keeps memos at stored position 0 off the canvas edge.
	canvasPadding = 40
)

func buildIdeaPage(ideas []store.Idea, idea store.Idea, memos []store.Memo, positions store.Layout, agents []store.AgentRecord,
	maxSubagents, rotateAt int, now time.Time) ideaPage {
	p := ideaPage{
		Ideas:        ideas,
		Idea:         idea,
		Inputs:       inputViews(idea.Inputs, now),
		MaxSubagents: maxSubagents,
		RotateAt:     rotateAt,
		Width:        800,
		Height:       600,
		CardWidth:    layout.CardWidth,
		CardHeight:   layout.CardHeight,
	}

	// at returns where a memo is drawn.
	at := func(id string) store.Position {
		pos := positions[id]
		return store.Position{X: pos.X + canvasPadding, Y: pos.Y + canvasPadding}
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
		pos := at(m.ID)
		v := memoView{
			ID: m.ID, IdeaID: idea.ID, Title: m.Title, X: pos.X, Y: pos.Y,
			Content: renderMarkdown(m.Content),
			Inputs:  inputViews(m.Inputs, now),
			Working: working[m.ID],
		}
		for _, id := range m.Links {
			other, ok := byID[id]
			if !ok {
				continue
			}
			v.Links = append(v.Links, memoRef{ID: other.ID, Title: other.Title})
			key := [2]string{min(m.ID, id), max(m.ID, id)}
			if !seen[key] {
				seen[key] = true
				p.Links = append(p.Links, connect(pos, at(id)))
			}
		}
		p.Memos = append(p.Memos, v)
		p.Width = max(p.Width, pos.X+layout.CardWidth+2*canvasPadding)
		p.Height = max(p.Height, pos.Y+layout.CardHeight+2*canvasPadding)
	}

	for _, a := range agents {
		v := agentView{
			ID: a.ID, Task: a.Task, Status: a.Status, Memo: ref(a.MemoID),
			Tokens: a.Tokens, Context: a.Context, Error: a.Error,
			Cancellable: a.Cancellable(),
		}
		if a.Role == store.RoleControl {
			// Agents are oldest first, so the last control agent is the current one.
			v.Result = renderMarkdown(a.Result)
			p.Control = &v
			continue
		}
		if a.Status == store.StatusRunning {
			p.Running++
		}
		p.Agents = append(p.Agents, v)
	}
	// Active agents first, then newest first.
	slices.Reverse(p.Agents)
	slices.SortStableFunc(p.Agents, func(a, b agentView) int {
		return cmp.Compare(statusOrder(a.Status), statusOrder(b.Status))
	})
	return p
}

func statusOrder(s string) int {
	switch s {
	case store.StatusRunning:
		return 0
	case store.StatusIdle:
		return 1
	default:
		return 2
	}
}

// Working reports whether any agent of the idea is running.
func (p ideaPage) Working() bool {
	return p.Running > 0 || (p.Control != nil && p.Control.Status == store.StatusRunning)
}

func inputViews(ins []store.Input, now time.Time) []inputView {
	var vs []inputView
	for _, in := range ins {
		vs = append(vs, inputView{Target: in.Target, Text: in.Text, When: ago(now, in.Time)})
	}
	return vs
}

// connect draws a link between memos at a and b, from the right edge of the left
// one to the left edge of the right one, at their titles. Memos in the same
// column are joined by a bow on their right.
func connect(a, b store.Position) link {
	if b.X < a.X || (b.X == a.X && b.Y < a.Y) {
		a, b = b, a
	}
	y1, y2 := a.Y+linkY, b.Y+linkY
	if b.X-a.X < layout.CardWidth {
		x1, x2 := a.X+layout.CardWidth, b.X+layout.CardWidth
		return link{X1: x1, Y1: y1, X2: x2, Y2: y2, C1: x1 + 60, C2: x2 + 60}
	}
	x1, x2 := a.X+layout.CardWidth, b.X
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
	Current string // ID of the idea shown, "new" on the new-idea page
}

// agentData is the data for the "agent" template.
type agentData struct {
	Agent  agentView
	IdeaID string
}

var funcs = template.FuncMap{
	"nav":     func(ideas []store.Idea, current string) navData { return navData{ideas, current} },
	"agentIn": func(a agentView, ideaID string) agentData { return agentData{a, ideaID} },
	// tokens formats a token count compactly, for example 112400 as "112k".
	"tokens": func(n int) string {
		switch {
		case n >= 1_000_000:
			return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
		case n >= 1000:
			return fmt.Sprintf("%dk", n/1000)
		default:
			return fmt.Sprint(n)
		}
	},
	// percent returns n as a percentage of total, capped at 100.
	"percent": func(n, total int) int {
		if total == 0 {
			return 0
		}
		return min(100, n*100/total)
	},
}
