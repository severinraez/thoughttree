package web

import (
	"bytes"
	"fmt"
	"html/template"
	"log"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"

	"github.com/severinraez/thoughttree/layout"
	"github.com/severinraez/thoughttree/runners"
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
	Legend       []runnerView // the agent bar's legend; empty if only host is configured
	Control      *agentView   // the current control agent; nil before the first input
	Active       []agentView  // the other running agents, the latest first
	Idle         []agentView  // the agents not running, the latest first
	CLI          []cliView    // the user's own CLI sessions, those connected first
	ClosedCLI    int          // how many of them are closed
	Limits       limitsView
	Rate         rateView
	Suspended    suspendedView
	Updates      updatesView
	Archive      archiveView
	Settings     settingsView
	Wallpapers   store.Wallpapers
	Resetting    bool // the agents are being reset
	ResetWaiting int  // agents the reset waits for
	Width        int  // canvas size in pixels, without Left and Top
	Height       int
	Left         int // how far the canvas reaches left beyond position 0
	Top          int // how far it reaches up
	CardWidth    int // of a memo that was not resized
	CardHeight   int // the most a memo that was not resized takes up
	MinWidth     int // the least size of a memo
	MinHeight    int
	Padding      int              // the least distance of a memo from the canvas's top edge
	PaddingLeft  int              // and from its left edge
	LinkY        int              // where links meet cards, below their top
	Runner       runnerSelect     // the runner select of the idea composer
	Highlights   store.Highlights // what the user highlighted in the memos on the page
	FilePlaces   []filePlace      // where the files that memos link to can be opened; empty if only on this machine
}

// setRunners gives the idea composer and every memo's composer its runner
// select.
func (p *ideaPage) setRunners(c runnerChoices) {
	p.Runner = c.forIdea()
	for i := range p.Memos {
		p.Memos[i].RunnerSelect = c.forMemo(p.Memos[i].ID, p.Memos[i].Runner)
	}
}

// setQuickReplies gives every memo's composer and the settings the quick replies.
func (p *ideaPage) setQuickReplies(replies []string) {
	p.Settings.QuickReplies = replies
	for i := range p.Memos {
		p.Memos[i].QuickReplies = replies
	}
}

// setBookmarks marks the memos with the given IDs as bookmarked.
func (p *ideaPage) setBookmarks(ids []string) {
	for i := range p.Memos {
		p.Memos[i].Bookmarked = slices.Contains(ids, p.Memos[i].ID)
	}
}

// setLooks marks the memos with the given IDs as "have a look".
func (p *ideaPage) setLooks(ids []string) {
	for i := range p.Memos {
		p.Memos[i].Look = slices.Contains(ids, p.Memos[i].ID)
	}
}

// newPage is the data for the "new" template.
type newPage struct {
	Ideas   []store.Idea
	Runners []newIdeaRunner // to allow for the new idea; empty if only host is configured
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
	Questions []template.HTML
	X, Y      int // position on the canvas, in pixels
	W         int // width in pixels
	H         int // height in pixels; 0 if it follows from the content
	// Starters are the inputs that made an agent create it, and Inputs those
	// the user wrote on it.
	Starters  []starterView
	Inputs    []inputView
	LastInput *lastInputView // the last of Inputs, as a pill; nil if there is none
	Earlier   int            // how many of Starters and Inputs are hidden behind "Show all"
	Working   bool           // an agent is at work on this memo, see setWorking
	// Placeholder is set while the memo is still empty (store.Memo), and Paused
	// if the agents with its inputs are suspended.
	Placeholder, Paused bool
	Unread              *unreadView // nil if the user has seen the memo
	Links               []memoRef
	Bookmarked          bool            // "Reset layout" puts it at the top left
	Look                bool            // the user marked it as "have a look"
	Files               []template.HTML // the chips of the files that the text links to

	User   bool   // a user memo, which agents don't see
	Edited string // when the user last changed it, for example "5 min ago"

	// Agent memos, the agents' working notes, have a Kind and are shown as a
	// compact card with only a header.
	Kind    string   // store.KindHandover or store.KindNotes; empty for a normal memo
	Version int      // the memo's version
	Updated string   // how long ago it last changed, for example "5 min"
	UsedBy  []string // the agents whose records list it
	Editing string   // the agent writing its handover into it now; empty if none

	Runner       string       // of the agent that wrote it, as stored: empty for host
	RunnerSelect runnerSelect // under its composer
	QuickReplies []string     // in the menu of its composer
}

// KindLabel names an agent memo's kind, for example "Handover".
func (m memoView) KindLabel() string {
	if m.Kind == store.KindHandover {
		return "Handover"
	}
	return "Notes"
}

// Hover is what an agent memo's card says when hovered, for example
// "Handover · used by doors, windows · v3 · updated 5 min ago".
func (m memoView) Hover() string {
	parts := []string{m.KindLabel()}
	if len(m.UsedBy) > 0 {
		parts = append(parts, "used by "+strings.Join(m.UsedBy, ", "))
	}
	parts = append(parts, fmt.Sprintf("v%d", m.Version), "updated "+m.Updated+" ago")
	if m.Updated == "just now" {
		parts[len(parts)-1] = "updated just now"
	}
	return strings.Join(parts, " · ")
}

// unreadView marks a memo an agent created or changed since the user saw it.
type unreadView struct {
	Version int    // the memo's version after the change
	Label   string // for example "new 2 min ago" or "updated 2 min ago"
}

// newUnreadView makes the mark for the unseen change c of a memo created at
// created. A new memo shows its age, also if it was changed since.
func newUnreadView(c store.Change, created, now time.Time) *unreadView {
	v := &unreadView{Version: c.Version, Label: "updated " + ago(now, c.Time)}
	if c.New {
		v.Label = "new " + ago(now, created)
	}
	return v
}

// memoRef names a memo that something links to. memoChip shows it.
type memoRef struct {
	ID, Title string
	Archived  bool
	Kind      string // of an agent memo, for example store.KindHandover; "" for a normal one
	Started   bool   // it is the memo that the agent whose tooltip shows it was started for
	Chapter   string // slug of the chapter that is linked to; empty for the whole memo

	chapters *memoChapters // nil if unknown
}

type inputView struct {
	ID     string
	Target string // what the input is about, empty for the whole memo
	Text   template.HTML
	When   string // relative time, for example "2 min ago"
	Time   string // the same, in full
	Reply  replyView
	Read   string // on a placeholder that is worked on: whether the agent has read it

	Earlier bool // it is hidden behind "Show all"
}

// starterView is an input that a memo was created for.
type starterView struct {
	inputView          // without a reply: that is shown where the input is
	On        *memoRef // the memo it was written on; nil for the idea
}

type agentView struct {
	ID      string
	Control bool // a control agent, perhaps a former one
	Task    string
	Status  string
	Context gauge
	Error   string

	Cancellable      bool
	ForceCancellable bool // the agents are being reset, and this one keeps the reset waiting
	Prunable         bool // it is idle and can be pruned
	HandOver         bool // the user can ask it for a handover

	Helpers int // how many of its helpers are running

	// Model is the model it is set to use, such as "opus", and UsedModel the
	// ID of the one that answered last, empty before its first answer.
	Model, UsedModel string

	// Effort is the effort level of its next turn, and OwnEffort is set if it
	// was chosen for the agent. EffortMenu is set if the user can change it.
	// DefaultEffort is the idea's level.
	Effort        effortView
	OwnEffort     bool
	EffortMenu    bool
	DefaultEffort string

	// Runner is the runner it runs on, and Waiting is set while its turn
	// waits for the runner to start. RunnerColor is the runner's colour; a
	// helper has none. byRunner is set if runners besides host are
	// configured, so that the page names the agent's (see colour).
	Runner  string
	Waiting bool
	// WaitsForBackground: it is running, but only waits for the background.
	WaitsForBackground bool
	Blocked            []store.BlockedAction // in its last turn
	RunnerColor        runners.Color
	byRunner           bool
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

// StatusLabel is the status as the page names it.
func (v agentView) StatusLabel() string {
	if v.WaitsForBackground {
		return "waiting for background"
	}
	return v.Status
}

// newAgentView returns the view of an agent that concerns memo (nil if none)
// and has a context budget of so many tokens.
func newAgentView(a store.AgentRecord, budget int) agentView {
	v := agentView{
		ID: a.ID, Control: a.Role == store.RoleControl, Task: a.Task, Status: a.Status,
		Context: gauge{Used: a.Context, Budget: budget}, Error: a.Error,
		Cancellable: a.Cancellable(),
		HandOver:    canHandOver(a),
		Runner:      store.RunnerOrHost(a.Runner),
		RunnerColor: hostColor, // until colour sets another
		Waiting:     a.Waiting,
		Blocked:     a.Blocked,
		Model:       a.Model,
		UsedModel:   a.UsedModel,

		Effort:        newEffortView("effort", a.EffortLevel()),
		OwnEffort:     a.Effort != "",
		DefaultEffort: a.DefaultEffort,
		// A control agent that has handed over gets no more turns.
		EffortMenu: a.Role != store.RoleControl || a.Status != store.StatusFinished,

		Helpers: a.Helpers,

		WaitsForBackground: a.WaitsForBackground,
	}
	if v.Control {
		v.Runner = store.HostRunner // control agents always run on host
	}
	if v.Control {
		v.Task = "Control agent"
	}
	return v
}

// canHandOver reports whether the user can ask the agent for a handover: a
// control agent that has not handed over yet, or a subagent with a session
// that is not suspended.
func canHandOver(a store.AgentRecord) bool {
	switch {
	case a.Status == store.StatusSuspended:
		return false
	case a.Role == store.RoleControl:
		return a.Status == store.StatusIdle || a.Status == store.StatusRunning
	default:
		return a.SessionID != "" && a.Tools != nil
	}
}

// Initial returns the first letter or digit of the agent's task, which marks
// the agent in the session bar.
func (a agentView) Initial() string { return initial(a.Task) }

func initial(name string) string {
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return string(unicode.ToUpper(r))
		}
	}
	return "·"
}

// link is a curve between the memos with the IDs From and To; D is its SVG
// path.
type link struct {
	From, To string
	D        string
	Agent    bool // it joins an agent memo, and is drawn in blue
}

const (
	linkY = 22 // links meet cards this far below their top: at the title
	// canvasPadding keeps memos at stored position 0 off the canvas edge. On the
	// left, where the edge of the session bar lies over the canvas, it is
	// canvasPaddingLeft.
	canvasPadding     = 40
	canvasPaddingLeft = 72
)

func buildIdeaPage(ideas []store.Idea, idea store.Idea, memos []store.Memo, frames store.Layout, unread store.Unread, files fileInfo, fileLinks runners.FileLinkTransform, agents []store.AgentRecord, budget func(role string) int, now time.Time) ideaPage {
	p := ideaPage{
		Ideas:       ideas,
		Idea:        idea,
		Width:       800,
		Height:      600,
		CardWidth:   layout.CardWidth,
		CardHeight:  layout.CardHeight,
		MinWidth:    layout.MinWidth,
		MinHeight:   layout.MinHeight,
		Padding:     canvasPadding,
		PaddingLeft: canvasPaddingLeft,
		LinkY:       linkY,
	}

	// at returns where a memo is drawn.
	at := func(id string) store.Frame {
		f := frames[id]
		f.X += canvasPaddingLeft
		f.Y += canvasPadding
		return f
	}

	byID := make(map[string]store.Memo, len(memos))
	for _, m := range memos {
		byID[m.ID] = m
	}
	refs := textRefs{refsOf(memos), files, fileLinks}

	users := map[string][]string{} // agent memo → the agents that list it
	editing := map[string]string{} // handover memo → the agent writing into it
	for _, a := range agents {
		name := agentName(a)
		for _, id := range a.AgentMemos {
			if !slices.Contains(users[id], name) {
				users[id] = append(users[id], name)
			}
		}
		if a.Status == store.StatusRunning && a.Current != nil && a.Current.Handover && len(a.AgentMemos) > 0 {
			editing[a.AgentMemos[0]] = name
		}
	}

	seen := map[[2]string]bool{}
	for _, m := range memos {
		if m.Archived() {
			continue // neither its card nor its links are drawn
		}
		f, size := at(m.ID), layout.Size(frames[m.ID])
		v := memoView{
			ID: m.ID, IdeaID: idea.ID, Title: m.DisplayTitle(), X: f.X, Y: f.Y, W: size.W, H: f.H,
			Status: m.Status,
			Inputs: inputViews(m.Inputs, now, refs),
			Runner: m.Runner, Placeholder: m.Placeholder,
		}
		if m.User {
			v.User, v.Edited = true, ago(now, m.Updated)
		}
		if m.AgentMemo() {
			v.Kind, v.Version, v.UsedBy, v.Editing = m.Kind, m.Version, users[m.ID], editing[m.ID]
			v.Updated = strings.TrimSuffix(ago(now, m.Updated), " ago")
		}
		v.Content, v.Questions, v.Files = renderMemo(m.ID, m.Content, m.Questions, refs)
		if c, ok := unread[m.ID]; ok {
			v.Unread = newUnreadView(c, m.Created, now)
		}
		// Links to archived memos are listed too, marked, but not drawn.
		for _, id := range m.LinkIDs(true) {
			other, ok := byID[id]
			if !ok {
				continue
			}
			v.Links = append(v.Links, refTo(other))
			if other.Archived() {
				continue
			}
			key := [2]string{min(m.ID, id), max(m.ID, id)}
			if !seen[key] {
				seen[key] = true
				p.Links = append(p.Links, link{From: m.ID, To: id, D: connect(boxOf(f), boxOf(at(id))), Agent: m.AgentMemo() || other.AgentMemo()})
			}
		}
		p.Memos = append(p.Memos, v)
		p.Width = max(p.Width, f.X+size.W+2*canvasPadding)
		p.Height = max(p.Height, f.Y+size.H+2*canvasPadding)
		p.Left, p.Top = max(p.Left, canvasPaddingLeft-f.X), max(p.Top, canvasPadding-f.Y)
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
		v := newAgentView(agents[current], budget(agents[current].Role))
		p.Control = &v
		agents = slices.Delete(slices.Clone(agents), current, current+1)
	}
	agents = slices.SortedStableFunc(slices.Values(agents), func(a, b store.AgentRecord) int {
		return b.Updated.Compare(a.Updated)
	})
	for _, a := range agents {
		v := newAgentView(a, budget(a.Role))
		if a.Status == store.StatusRunning {
			p.Active = append(p.Active, v)
		} else {
			p.Idle = append(p.Idle, v)
		}
	}
	return p
}

// agentName is how an agent is named on agent memos: its task, or "control
// agent".
func agentName(a store.AgentRecord) string {
	if a.Role == store.RoleControl {
		return "control agent"
	}
	return a.Task
}

// Working reports whether any agent of the idea is running.
func (p ideaPage) Working() bool {
	return len(p.Active) > 0 || (p.Control != nil && p.Control.Status == store.StatusRunning)
}

func inputViews(ins []store.Input, now time.Time, refs textRefs) []inputView {
	var vs []inputView
	for _, in := range ins {
		vs = append(vs, inputView{ID: in.ID, Time: fullTime(in.Time), Target: in.Target, Text: renderMarkdownRefs(in.Text, refs), When: ago(now, in.Time)})
	}
	return vs
}

// A box is the place of a memo card on the canvas, in pixels.
type box struct{ X, Y, W, H int }

// boxOf returns the box of a memo drawn at f. The height of a card that was
// not resized is the most it takes up: its content may make it shorter, which
// live.ts corrects once it is drawn.
func boxOf(f store.Frame) box {
	size := layout.Size(f)
	return box{f.X, f.Y, size.W, size.H}
}

// connect returns the SVG path of a link between the cards a and b, between
// their nearest edges. Cards further apart side by side than above each other
// are joined from the side edge of one to that of the other, at their titles;
// the others from the bottom edge of the upper one to the top edge of the
// lower one, at the middle. Cards that overlap are joined by a bow to the
// right of both. live.ts does the same, with the heights the cards have.
func connect(a, b box) string {
	gapX := max(b.X-(a.X+a.W), a.X-(b.X+b.W))
	gapY := max(b.Y-(a.Y+a.H), a.Y-(b.Y+b.H))
	switch {
	case gapX < 0 && gapY < 0:
		x1, x2 := a.X+a.W, b.X+b.W
		bow := max(x1, x2) + 60
		return fmt.Sprintf("M %d %d C %d %d, %d %d, %d %d", x1, a.Y+linkY, bow, a.Y+linkY, bow, b.Y+linkY, x2, b.Y+linkY)
	case gapY > gapX:
		if b.Y < a.Y {
			a, b = b, a
		}
		x1, y1, x2, y2 := a.X+a.W/2, a.Y+a.H, b.X+b.W/2, b.Y
		c := (y1 + y2) / 2
		return fmt.Sprintf("M %d %d C %d %d, %d %d, %d %d", x1, y1, x1, c, x2, c, x2, y2)
	default:
		if b.X < a.X {
			a, b = b, a
		}
		x1, y1, x2, y2 := a.X+a.W, a.Y+linkY, b.X, b.Y+linkY
		c := (x1 + x2) / 2
		return fmt.Sprintf("M %d %d C %d %d, %d %d, %d %d", x1, y1, c, y1, c, y2, x2, y2)
	}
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
	markdown = goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(chapterTransformer{}, 500), util.Prioritized(fileTransformer{}, 900), util.Prioritized(sourceTransformer{}, 950), util.Prioritized(refTransformer{}, 1000), util.Prioritized(cellTransformer{}, 1100))),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(refRenderer{}, 1000), util.Prioritized(chapterRenderer{}, 1000), util.Prioritized(fileRenderer{}, 1000), util.Prioritized(codeRenderer{}, 100), util.Prioritized(cellRenderer{}, 100))),
	)
	// sanitizer is safe for concurrent use once set up.
	sanitizer = newSanitizer()
)

// newSanitizer returns the policy for rendered Markdown: what users may write
// on the web, the chips of memo references and files, the marks of chapters and links to
// them (chapter.go), the language of a code block, which says which code blocks diagram.ts shows as diagrams, and the tokens
// of highlighted code (highlight.go).
func newSanitizer() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	// The paths of links to source code (sourcelink.go).
	p.AllowAttrs(filePathAttr).Matching(regexp.MustCompile(`^/`)).OnElements("a")
	// Links that a text itself has to the Zed editor, whatever they do there.
	p.AllowURLSchemes("zed")
	// The chips of memo references (memoref.go).
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^memo-ref( memo-ref-archived)?( memo-ref-chapter| memo-ref-both| memo-ref-file)?$|^memo-copy memo-download$`)).OnElements("a")
	p.AllowAttrs("data-jump", "data-archived-ref").Matching(regexp.MustCompile(`^[0-9a-f]{8}$`)).OnElements("a")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^memo-chip( memo-chip-agent)?$|^memo-ref-(title|sep|heading|end)$`)).OnElements("span")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^memo-copy$`)).OnElements("button")
	p.AllowAttrs("type").Matching(regexp.MustCompile(`^button$`)).OnElements("button")
	p.AllowAttrs("data-copy-memo").Matching(regexp.MustCompile(`^[0-9a-f]{8}$`)).OnElements("button")
	p.AllowAttrs("title").Matching(regexp.MustCompile(`^Copy the memo's ID$`)).OnElements("button")
	p.AllowAttrs("title").OnElements("a") // a memo's title, which may have any character
	// The chips of files (filechip.go).
	p.AllowAttrs("target").Matching(regexp.MustCompile(`^_blank$`)).OnElements("a")
	p.AllowAttrs("download").Matching(regexp.MustCompile(`^[^/\\\x00-\x1f]+$`)).OnElements("a")
	p.AllowAttrs("data-size").Matching(regexp.MustCompile(`^[\d.]+ [KM]?B$`)).OnElements("a")
	p.AllowAttrs("data-chapter").Matching(chapterSlug).OnElements("h1", "h2", "h3", "h4", "h5", "h6")
	p.AllowAttrs("data-to-chapter").Matching(chapterSlug).OnElements("a")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^language-[\w+#.-]+$`)).OnElements("code")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^hl-[a-z]$`)).OnElements("span")
	return p
}

// renderMarkdown turns Markdown into sanitized HTML.
func renderMarkdown(src string) template.HTML {
	return render(src, "")
}

// render is renderMarkdown with options for the parser. fileLinks makes the
// URLs of links to source code; empty means the default.
func render(src string, fileLinks runners.FileLinkTransform, opts ...parser.ParseOption) template.HTML {
	if src == "" {
		return ""
	}
	var buf bytes.Buffer
	if err := markdown.Convert([]byte(src), &buf, opts...); err != nil {
		log.Printf("web: render markdown: %v", err)
		return template.HTML(template.HTMLEscapeString(src))
	}
	return template.HTML(openFileLinks(string(sanitizer.SanitizeBytes(buf.Bytes())), fileLinks))
}

var funcs = template.FuncMap{
	"memoStatus":   memoStatus,
	"workingTitle": workingTitle,

	// What a message may have as images, for composer.ts.
	"imageTypes":   func() string { return strings.Join(store.ImageTypes(), ",") },
	"maxImageSize": func() int { return store.MaxImageSize },
	// What a wallpaper may be, for its chapter in the settings.
	"wallpaperTypes":         func() string { return strings.Join(store.WallpaperTypes(), ",") },
	"maxWallpaperSize":       func() int { return store.MaxWallpaperSize },
	"maxWallpaperBrightness": func() int { return store.MaxWallpaperBrightness },

	"maxFiles":    func() int { return maxAttachments },
	"maxFileSize": func() int { return store.MaxFileSize },

	// The editors of the new-idea page, of the session bar, of a card for a new
	// memo and of a memo card.
	"editor": func(placeholder string) editorView { return editorView{Placeholder: placeholder, TextWidth: "16rem"} },
	"barEditor": func(placeholder, handover string, runner runnerSelect) editorView {
		return editorView{Placeholder: placeholder, SendMenu: "send-idea", Handover: handover, Runner: &runner, Stacked: true}
	},
	"draftEditor": func(placeholder, handover string, runner runnerSelect) editorView {
		runner.ID = "runner-draft"
		return editorView{Placeholder: placeholder, SendMenu: "send-draft", Handover: handover, Runner: &runner, Stacked: true}
	},
	"cardEditor": func(m memoView, placeholder, handover string) editorView {
		return editorView{
			Placeholder: placeholder, SendMenu: "send-" + m.ID, Handover: handover, Runner: &m.RunnerSelect,
			Replies:   &quickReplies{ID: "replies-" + m.ID, Texts: m.QuickReplies},
			TextWidth: "10.5rem", // the placeholder
		}
	},
	"sessionIn":     func(a agentView, ideaID string) sessionHead { return sessionHead{Agent: a, IdeaID: ideaID} },
	"memoChip":      memoChip,
	"chapterChip":   chapterChip,
	"memoChipLabel": memoChipLabel,
	"memoChipCopy":  memoChipCopy,
	"memoChipTitle": memoChipTitle,
	"memoChipStart": chipStart,
	"tokens":        formatTokens,
	"rate":          formatRate,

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

// memoStatus returns what the page calls the status of a memo. The names in
// store are written for agents.
func memoStatus(status string) string {
	switch status {
	case store.MemoAnswer:
		return "agent replied"
	case store.MemoWaitingForUser:
		return "waiting for you"
	}
	return status
}

// workingTitle is what the pill "working" says when hovered, which a memo has
// in place of its status while an agent is at work on it.
func workingTitle(status string) string {
	if status == "" {
		return "An agent is working on this memo."
	}
	return fmt.Sprintf("An agent is working on this memo. Its status before: %s.", memoStatus(status))
}
