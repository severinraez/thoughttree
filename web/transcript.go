package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// streamPause is the least time between two updates of a transcript, so that
// text arriving word by word is sent in somewhat larger pieces.
const streamPause = 100 * time.Millisecond

// transcript streams the transcript of an agent, or of a helper of it, as
// HTML, until the client goes away. The events are:
//
//   - head: the agent's task, status and so on; replaces the last one
//   - entries: new entries, to be added at the end; the event ID is where to
//     continue, so that a client that reconnects misses and repeats nothing
//   - helpers: the agent's helpers, for the bar at the bottom and the calls
//     that started them; replaces the last one, not sent if there are none
//   - background: the agent's commands in the background, for the bar above
//     the helpers; replaces the last one, empty if there are none. Not sent
//     for a helper
//   - partial: the entry being written; replaces the last one, may be empty
func (s *server) transcript(w http.ResponseWriter, r *http.Request) {
	ideaID, agentID, helperID := r.PathValue("id"), r.PathValue("agent"), r.PathValue("helper")
	headOf := func(read []string) (string, error) {
		if helperID != "" {
			return s.helperHead(ideaID, agentID, helperID, read)
		}
		return s.sessionHead(ideaID, agentID, read)
	}
	transcriptFrom := func(offset int64) ([]store.TranscriptEntry, *store.TranscriptEntry, int64, error) {
		if helperID != "" {
			entries, next, err := s.b.HelperTranscript(ideaID, agentID, helperID, offset)
			return entries, nil, next, err
		}
		return s.b.Transcript(ideaID, agentID, offset)
	}
	// Subscribe before reading, so that no change falls in between.
	ideaEvents, cancelIdea := s.b.Subscribe(ideaID)
	defer cancelIdea()
	events, cancel := s.b.SubscribeTranscript(ideaID, agentID)
	defer cancel()

	if _, err := headOf(nil); err != nil {
		s.fail(w, err)
		return
	}
	offset, err := strconv.ParseInt(r.Header.Get("Last-Event-ID"), 10, 64)
	if err != nil || offset < 0 {
		offset = 0
	}

	es := newEventStream(w)
	head := ""
	// The memos the agent opened, in the order it first did, as of the last
	// call of loadRead.
	var read []string
	loadRead := func() bool {
		reads, err := s.b.Reads(ideaID)
		if err != nil {
			return false
		}
		read = readMemos(reads, agentID, helperID)
		return true
	}
	// sendHead sends the head if it changed.
	sendHead := func() bool {
		h, err := headOf(read)
		if err != nil {
			return false
		}
		if h == head {
			return true
		}
		head = h
		return es.send("head", "", head)
	}
	helpers := ""
	// sendHelpers sends the helpers if they changed.
	sendHelpers := func() bool {
		h, err := s.sessionHelpers(ideaID, agentID, helperID)
		if err != nil {
			return false
		}
		if h == helpers {
			return true
		}
		helpers = h
		return es.send("helpers", "", helpers)
	}
	background, sentBackground := "", false
	// sendBackground sends the commands in the background if they changed, and
	// the first time even if there are none: a client that reconnects may
	// still show some.
	sendBackground := func() bool {
		if helperID != "" {
			return true
		}
		b, err := s.backgroundBar(ideaID, agentID)
		if err != nil {
			return false
		}
		if b == background && sentBackground {
			return true
		}
		background, sentBackground = b, true
		return es.send("background", "", background)
	}
	first, lastPartial := true, ""
	inputs := &inputIndex{b: s.b, ideaID: ideaID}
	budget := s.contextBudget(ideaID, agentID)
	// The idea's memos, for the chips of memo IDs in text (memoref.go). They
	// are read again after the idea changes. Entries already sent keep the
	// titles they were rendered with.
	var refs textRefs
	refsNow := func() textRefs {
		if refs.memos == nil {
			memos, err := s.b.CanvasMemos(ideaID)
			if err != nil {
				return textRefs{files: s.b.FileInfo, fileLinks: s.b.RunnerConfig().FileLinkTransform}
			}
			refs = textRefs{refsOf(memos), s.b.FileInfo, s.b.RunnerConfig().FileLinkTransform}
		}
		return refs
	}
	render := func(entries []store.TranscriptEntry) []entryView {
		return entryRenderer{now: s.now(), find: inputs.find, refs: refsNow(), budget: budget, cfg: s.b.RunnerConfig(), agents: func() []store.AgentRecord {
			agents, _ := s.b.Agents(ideaID) // without them, the chips say less
			return agents
		}}.views(entries)
	}
	// update sends what is new in the transcript, and the head first if the
	// agent read more memos or it is a helper's, which shows its tool calls.
	update := func() bool {
		entries, partial, next, err := transcriptFrom(offset)
		if err != nil {
			return false
		}
		before := len(read)
		if !loadRead() {
			return false
		}
		if (head == "" || len(read) > before || helperID != "") && !sendHead() {
			return false
		}
		if !sendHelpers() || !sendBackground() {
			return false
		}
		if len(entries) > 0 {
			html, err := s.execute("entries", render(entries))
			if err != nil || !es.send("entries", strconv.FormatInt(next, 10), html) {
				return false
			}
		}
		offset = next
		html := ""
		if partial != nil {
			vs := render([]store.TranscriptEntry{*partial})
			vs[0].Partial = true
			if html, err = s.execute("entries", vs); err != nil {
				return false
			}
		}
		// The first time, send it even if it is empty: it tells the client
		// that it has the whole transcript.
		if html == lastPartial && !first {
			return true
		}
		first, lastPartial = false, html
		return es.send("partial", "", html)
	}
	if !update() {
		return
	}

	tick := time.NewTicker(heartbeat)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-events:
			if !update() {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(streamPause):
			}
		case <-ideaEvents:
			refs.memos = nil
			if !sendHead() || !sendHelpers() || !sendBackground() {
				return
			}
		case <-tick.C:
			if !es.ping() {
				return
			}
		}
	}
}

// contextBudget returns the context budget of an agent, or 0 if there is no
// such agent (any longer).
func (s *server) contextBudget(ideaID, agentID string) int {
	agents, err := s.b.Agents(ideaID)
	if err != nil {
		return 0
	}
	for _, a := range agents {
		if a.ID == agentID {
			return s.b.ContextBudget(a.Role)
		}
	}
	return 0
}

// sessionHead renders the top of an agent's transcript, with its memos;
// read are the IDs of those it read, in the order it first read them.
func (s *server) sessionHead(ideaID, agentID string, read []string) (string, error) {
	agents, err := s.b.Agents(ideaID)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(agents, func(a store.AgentRecord) bool { return a.ID == agentID })
	if i < 0 {
		return "", fmt.Errorf("agent %s: %w", agentID, store.ErrNotFound)
	}
	memos, err := s.b.CanvasMemos(ideaID)
	if err != nil {
		return "", err
	}
	v := newAgentView(agents[i], s.b.ContextBudget(agents[i].Role))
	if _, resetting := s.b.Resetting(ideaID); resetting {
		// Cancelling would tell the control agent, which only makes the reset
		// take longer.
		v.ForceCancellable = agents[i].Status == store.StatusRunning || agents[i].Status == store.StatusSuspended
		v.Cancellable = false
	}
	v.Prunable = slices.Contains(s.b.Prunable(ideaID), agentID)
	if rs, err := s.b.IdeaRunnerStates(ideaID); err == nil {
		v.colour(rs)
	}
	if _, resetting := s.b.Resetting(ideaID); resetting {
		v.HandOver = false
	}
	acts, err := s.b.Activities(ideaID)
	if err != nil {
		return "", err
	}
	unread, err := s.b.Unread(ideaID)
	if err != nil {
		return "", err
	}
	ms := newAgentMemos(agents[i], acts, read, memos, agents, unread, s.now())
	return s.execute("session-head", sessionHead{Agent: v, IdeaID: ideaID, Memos: ms})
}

// backgroundBar renders the bar with the commands an agent has running in the
// background; empty if there are none.
func (s *server) backgroundBar(ideaID, agentID string) (string, error) {
	tasks, err := s.b.BackgroundCommands(ideaID, agentID)
	if err != nil || len(tasks) == 0 {
		return "", err
	}
	html, err := s.execute("background", tasks)
	return strings.TrimSpace(html), err
}

// sessionHead is the data for the "session-head" template.
type sessionHead struct {
	Agent  agentView
	IdeaID string
	Memos  []updateView // only in the tooltip, not for the circle
}

// entryView is one transcript entry.
type entryView struct {
	Kind    string
	Partial bool          // still being written
	HTML    template.HTML // text and thinking, rendered
	Text    string        // results and errors, as they are
	Parts   []promptPart  // of a prompt

	Tool     string // the tool's name, without the app's MCP prefix
	ToolID   string
	Arg      string        // the most telling part of the tool's input, in one line
	Input    string        // the tool's whole input, indented JSON, without Inputs
	Inputs   []passedInput // the user inputs a control agent passed on, by their IDs
	Task     string        // of the agent that the call starts
	Receiver *agentChip    // the agent that the call sends a message to
	IsError  bool

	When *entryTime // when the entry was recorded; nil while it is being written

	Agent bool // a call of the Agent tool, which the helper's card stands for

	Context *stepContext // at the start of the step the entry is the first of; nil for other entries
}

// stepContext is the size of an agent's context at the start of a step.
type stepContext struct {
	gauge
	Was int // at the step before; 0 if unknown
}

// Label says all about the size in words, for the tooltip and screen readers.
func (c stepContext) Label() string {
	s := "Context: " + groupDigits(c.Used)
	if c.Budget > 0 {
		s += fmt.Sprintf(" of %s tokens (%d%%)", formatTokens(c.Budget), c.Used*100/c.Budget)
	} else {
		s += " tokens"
	}
	switch d := c.Used - c.Was; {
	case c.Was <= 0:
	case d < 0:
		s += ", −" + groupDigits(-d) + " since the step before"
	default:
		s += ", +" + groupDigits(d) + " since the step before"
	}
	return s
}

// groupDigits writes n, which is not negative, with commas between groups of
// three digits.
func groupDigits(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// entryTime is when a transcript entry was recorded, in the server's time
// zone, like the other times on the page.
type entryTime struct {
	Clock    string // 15:04:05
	Day      string // Jan 2, or "" if it is today
	Full     string // the whole date and time, for the tooltip
	Datetime string // for the datetime attribute
}

func newEntryTime(t, now time.Time) *entryTime {
	if t.IsZero() {
		return nil
	}
	t, now = t.Local(), now.Local()
	w := &entryTime{
		Clock:    t.Format("15:04:05"),
		Full:     t.Format("Mon Jan 2, 2006 15:04:05 MST"),
		Datetime: t.Format(time.RFC3339),
	}
	switch y, m, d := t.Date(); {
	case y != now.Year():
		w.Day = t.Format("Jan 2, 2006")
	case m != now.Month() || d != now.Day():
		w.Day = t.Format("Jan 2")
	}
	return w
}

// entryRenderer has what it takes to show transcript entries.
type entryRenderer struct {
	now    time.Time
	find   findInput
	refs   textRefs                   // memo IDs in texts become chips if they are in it
	budget int                        // the agent's context budget in tokens
	agents func() []store.AgentRecord // the idea's, the oldest first
	cfg    *runners.Config
}

// views renders transcript entries.
func (r entryRenderer) views(entries []store.TranscriptEntry) []entryView {
	vs := make([]entryView, len(entries))
	for i, e := range entries {
		vs[i] = r.view(e)
		if e.Context > 0 {
			vs[i].Context = &stepContext{gauge{Used: e.Context, Budget: r.budget}, e.ContextWas}
		}
	}
	return vs
}

func (r entryRenderer) view(e store.TranscriptEntry) entryView {
	v := entryView{Kind: e.Kind, ToolID: e.ToolID, IsError: e.IsError, When: newEntryTime(e.Time, r.now)}
	switch e.Kind {
	case store.EntryText, store.EntryThinking:
		v.HTML = renderMarkdownRefs(e.Text, r.refs)
	case store.EntryPrompt:
		v.Parts = r.promptParts(e.Text)
	case store.EntryToolUse:
		v.Tool = strings.TrimPrefix(e.Tool, "mcp__thoughttree__")
		v.Arg = toolArg(e.Input)
		v.Agent = v.Tool == "Agent" || v.Tool == "Task" // the tool's old name
		input := e.Input
		if v.Tool == "spawn_agent" || v.Tool == "send_to_agent" {
			input = r.delegation(&v, e.Input)
		}
		var buf bytes.Buffer
		if json.Indent(&buf, input, "", "  ") == nil {
			v.Input = buf.String()
		}
	default:
		v.Text = strings.TrimRight(newlines.Replace(e.Text), "\n")
	}
	return v
}

// telling lists the tool inputs that say best what a call is about, the
// best first.
var telling = []string{"query", "url", "command", "file_path", "pattern", "task", "title", "message", "note", "memo_id", "agent_id", "description", "skill", "name"}

// toolArg picks what to show of a tool's input next to its name.
func toolArg(input json.RawMessage) string {
	var args map[string]any
	if json.Unmarshal(input, &args) != nil || len(args) == 0 {
		return ""
	}
	for _, name := range telling {
		if s, ok := args[name].(string); ok && s != "" {
			return oneLine(s)
		}
	}
	return oneLine(string(input))
}

// passedInput is a user input that a control agent passed on to a subagent.
type passedInput struct {
	Target string
	Text   template.HTML
}

// placedInput is a user input and the ID of the memo it is on, empty for the
// idea.
type placedInput struct {
	store.Input
	On string
}

// findInput returns the idea's input with the given ID.
type findInput func(id string) (in placedInput, ok bool)

// inputIndex finds the inputs of an idea by their ID. It reads the idea
// again when it does not know an ID, since inputs are added but never
// changed.
type inputIndex struct {
	b      Backend
	ideaID string
	inputs map[string]placedInput
}

func (x *inputIndex) find(id string) (placedInput, bool) {
	if in, ok := x.inputs[id]; ok {
		return in, true
	}
	idea, err := x.b.Idea(x.ideaID)
	if err != nil {
		return placedInput{}, false
	}
	memos, err := x.b.CanvasMemos(x.ideaID)
	if err != nil {
		return placedInput{}, false
	}
	x.inputs = map[string]placedInput{}
	for _, in := range idea.Inputs {
		x.inputs[in.ID] = placedInput{Input: in}
	}
	for _, m := range memos {
		for _, in := range m.Inputs {
			x.inputs[in.ID] = placedInput{in, m.ID}
		}
	}
	in, ok := x.inputs[id]
	return in, ok
}

// delegation sets what a call of spawn_agent or send_to_agent is about: the new
// agent's task or the receiver, and the user inputs that it passes on. It
// returns the call's input without their IDs.
func (r entryRenderer) delegation(v *entryView, input json.RawMessage) json.RawMessage {
	var args map[string]json.RawMessage
	if json.Unmarshal(input, &args) != nil {
		return input
	}
	var agentID string
	if v.Tool == "spawn_agent" {
		_ = json.Unmarshal(args["task"], &v.Task)
	} else if json.Unmarshal(args["agent_id"], &agentID) == nil && agentID != "" {
		c := r.chip(agentID, "")
		v.Receiver = &c
	}
	var ids []string
	if json.Unmarshal(args["inputs"], &ids) != nil || len(ids) == 0 {
		return input
	}
	for _, id := range ids {
		in, ok := r.find(id)
		if !ok {
			in.Text = "input " + id + " (unknown)"
		}
		v.Inputs = append(v.Inputs, passedInput{Target: in.Target, Text: renderMarkdownRefs(in.Text, r.refs)})
	}
	delete(args, "inputs")
	if out, err := json.Marshal(args); err == nil {
		return out
	}
	return input
}

// oneLine returns the start of s with every run of white space as one space.
func oneLine(s string) string {
	const limit = 200 // more than fits; the stylesheet cuts it to the width
	if len(s) > 4*limit {
		s = strings.ToValidUTF8(s[:4*limit], "") // do not go through all of a long result
	}
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > limit {
		s = string([]rune(s)[:limit]) + "…"
	}
	return s
}

// eventStream writes server-sent events. Its methods report whether the
// client is still there.
type eventStream struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

// newEventStream starts an event stream as the response.
func newEventStream(w http.ResponseWriter) *eventStream {
	es := &eventStream{w: w, rc: http.NewResponseController(w)}
	_ = es.rc.SetWriteDeadline(time.Time{}) // the stream outlives any server write timeout
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	return es
}

// newlines turns every line ending into the one that send splits at: a lone
// carriage return would end a line of the event too.
var newlines = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// send sends an event. An empty id leaves the client's last event ID as is.
func (es *eventStream) send(event, id, data string) bool {
	var b strings.Builder
	fmt.Fprintf(&b, "event: %s\n", event)
	if id != "" {
		fmt.Fprintf(&b, "id: %s\n", id)
	}
	for line := range strings.SplitSeq(newlines.Replace(data), "\n") {
		fmt.Fprintf(&b, "data: %s\n", line)
	}
	b.WriteByte('\n')
	return es.write(b.String())
}

// ping sends a comment, which the client ignores.
func (es *eventStream) ping() bool { return es.write(": ping\n\n") }

func (es *eventStream) write(s string) bool {
	if _, err := es.w.Write([]byte(s)); err != nil {
		return false
	}
	return es.rc.Flush() == nil
}
