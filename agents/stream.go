package agents

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// EventKind says what an Event is about.
type EventKind string

// The kinds of events.
const (
	EventText       EventKind = "text"        // text the assistant writes
	EventThinking   EventKind = "thinking"    // the assistant's thinking, summarized by claude
	EventToolUse    EventKind = "tool_use"    // a tool call
	EventToolResult EventKind = "tool_result" // what a tool call returned
	EventContext    EventKind = "context"     // the size of the context, at the start of each API call
	EventCall       EventKind = "call"        // an API call finished
	EventSession    EventKind = "session"     // the session's ID, when claude has started
	EventBlocked    EventKind = "blocked"     // claude's permission check refused a tool call; reported when the turn ends
	EventModel      EventKind = "model"       // the model that answers, at the start of each API call
	EventLimits     EventKind = "limits"      // the account's usage limits, after an API call's response headers
	EventRead       EventKind = "read"        // claude has read a message sent with Input.Send
	EventTasks      EventKind = "tasks"       // the commands and helpers running in the background have changed
	EventHelper     EventKind = "helper"      // a helper has started or ended
	EventWaiting    EventKind = "waiting"     // claude has answered and only waits for what runs in the background, or goes on
	EventCompaction EventKind = "compaction"  // claude summarizes the conversation to free up context: Partial while it does, then once it has, or has failed
)

// Event is something that happened in a session during a call.
//
// With Partial set, the block is still being written: Text is what there is
// of it so far, and the next event replaces it. A tool call's input is only
// known once it is complete.
type Event struct {
	Kind    EventKind
	Partial bool
	Text    string          // the text, the thinking or the tool's result; EventBlocked: the reason, may be empty; EventCompaction: why it failed, may be empty
	Tool    string          // EventToolUse, EventBlocked: the tool's name
	ToolID  string          // EventToolUse, EventToolResult, EventBlocked: pairs a call with its result
	Input   json.RawMessage // EventToolUse, EventBlocked: the tool's input
	IsError bool            // EventToolResult: the call failed; EventCompaction: it failed
	Context int             // EventContext: input tokens, as in Usage.Context; EventCompaction: about how many there were before, 0 if unknown
	Call    *Call           // EventCall: the call
	Session string          // EventSession: the session ID
	Model   string          // EventModel: the model's ID, for example "claude-opus-5-6"
	Limits  *Limits         // EventLimits: the five-hour and seven-day limits
	Message string          // EventRead: the message's ID
	Tasks   []Task          // EventTasks: all commands and helpers running in the background now
	Waiting bool            // EventWaiting: it waits
	Helper  string          // the ID of the helper the event is from; empty for the agent itself
	About   *Helper         // EventHelper: the helper
}

// Task is a command or a helper that runs in the background.
type Task struct {
	Description string    // what the agent says it does
	Start       time.Time // zero if claude does not say
	Helper      bool      // it is a helper, not a command
}

// Call is one finished API call: a request to the model and its whole answer.
// The usage of an exchange is the sum over its calls. A call that is cut off
// has no final usage, so there is no event for it.
type Call struct {
	Start time.Time // when the answer began to arrive
	End   time.Time // when it was complete
	Usage Usage     // without the cost, which claude gives only per exchange

	// Control is set by the app, which knows the agent's role: the call is
	// the control agent's. The parser leaves it false.
	Control bool
}

// streamParser reads what claude -p --output-format stream-json prints: one
// JSON object per line. It is the process's stdout. It calls onEvent (which
// may be nil) for the session's events and keeps the result. claude prints a
// result for each answer: several if messages came in between or a background
// command ended. They are added up.
type streamParser struct {
	onEvent func(Event)
	input   *input // the call's open input; nil if it has none
	res     *result
	other   bytes.Buffer // lines that are not JSON, for error messages

	line    bytes.Buffer // the line read so far
	partial Event        // the block being written

	// reasons holds why calls were refused, by tool use ID. claude says so
	// at once, but lists the refused calls with their input in the result.
	reasons map[string]string

	waiting bool // as last reported with EventWaiting

	require []string // Config.RequireMCP
	stop    func()   // interrupts claude; needed with require
	started bool     // claude has said that it started
	noTools error    // why claude was stopped at its start; wraps ErrNoTools

	call *callUnderWay // the agent's API call under way, if any

	helpers  map[string]*helperState // the helpers running, by ID
	helperOf map[string]string       // tool use ID → the helper that the call started, also after it ended
}

// callUnderWay is an API call whose answer is still arriving.
type callUnderWay struct {
	start time.Time
	usage rawUsage // as last reported
}

// Write implements io.Writer. It never fails, so that claude is not stopped
// by output this package does not understand.
func (p *streamParser) Write(b []byte) (int, error) {
	n := len(b)
	for {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			p.line.Write(b)
			return n, nil
		}
		p.line.Write(b[:i])
		b = b[i+1:]
		p.flush()
	}
}

// flush handles the line read so far. Call it after the last Write, as the
// last line may not end in a newline.
func (p *streamParser) flush() {
	defer p.line.Reset()
	line := bytes.TrimSpace(p.line.Bytes())
	if len(line) == 0 {
		return
	}
	var head struct {
		Type      string `json:"type"`
		Subtype   string `json:"subtype"`
		SessionID string `json:"session_id"`
		ToolUseID string `json:"tool_use_id"`     // permission_denied
		Reason    string `json:"decision_reason"` // permission_denied
	}
	if json.Unmarshal(line, &head) != nil {
		p.other.Write(line)
		p.other.WriteByte('\n')
		return
	}
	if p.input != nil {
		// After the line itself.
		defer func(line []byte) {
			if id := p.input.observe(head.Type, head.Subtype, line); id != "" {
				p.emit(Event{Kind: EventRead, Message: id})
			}
			if w := p.input.waiting(); w != p.waiting {
				p.waiting = w
				p.emit(Event{Kind: EventWaiting, Waiting: w})
			}
		}(line)
	}
	switch head.Type {
	case "system":
		// claude says it again for each further message. Only the first one
		// counts: work under way is not thrown away for a lost connection.
		if head.Subtype == "init" && !p.started {
			p.started = true
			if p.noTools = missingServer(line, p.require); p.noTools != nil {
				p.onEvent = nil // what follows until it ends is not the agent's work
				p.stop()
			}
		}
		if head.Subtype == "init" && head.SessionID != "" {
			p.emit(Event{Kind: EventSession, Session: head.SessionID})
		}
		if head.Subtype == "permission_denied" {
			if p.reasons == nil {
				p.reasons = make(map[string]string)
			}
			p.reasons[head.ToolUseID] = head.Reason
		}
		if head.Subtype == "background_tasks_changed" {
			p.tasks(line)
		}
		if head.Subtype == "task_started" || head.Subtype == "task_notification" {
			p.helperTask(head.Subtype, line)
		}
		if head.Subtype == "status" || head.Subtype == "compact_boundary" {
			p.compaction(head.Subtype, line)
		}
	case "result":
		var r result
		if json.Unmarshal(line, &r) == nil {
			r.follow(p.res)
			p.res = &r
			for _, d := range r.PermissionDenials {
				p.emit(Event{Kind: EventBlocked, Tool: d.ToolName, ToolID: d.ToolUseID, Input: d.ToolInput, Text: p.reasons[d.ToolUseID]})
			}
		}
	case "assistant", "user":
		p.message(line, head.Type == "assistant")
	case "stream_event":
		p.delta(line)
	case "rate_limit_event":
		if l, ok := parseLimitsEvent(line); ok {
			p.emit(Event{Kind: EventLimits, Limits: &l})
		}
	}
}

func (p *streamParser) emit(e Event) {
	if p.onEvent != nil {
		p.onEvent(e)
	}
}

// missingServer returns an error that wraps ErrNoTools if claude's init message
// says that it has no connection to one of the servers in require. A server
// that is still connecting ("pending") may yet come. A claude that says nothing
// about its servers is let through.
func missingServer(line []byte, require []string) error {
	var m struct {
		Servers []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"mcp_servers"`
	}
	if json.Unmarshal(line, &m) != nil || m.Servers == nil {
		return nil
	}
	for _, name := range require {
		status := "not loaded"
		for _, s := range m.Servers {
			if s.Name == name {
				status = s.Status
			}
		}
		if status != "connected" && status != "pending" {
			return fmt.Errorf("%w %q (claude reports: %s)", ErrNoTools, name, status)
		}
	}
	return nil
}

// tasks handles claude's list of the commands in the background.
func (p *streamParser) tasks(line []byte) {
	var m struct {
		Tasks []struct {
			Type        string `json:"task_type"`
			Description string `json:"description"`
			StartTime   int64  `json:"start_time"` // in ms
		} `json:"tasks"`
	}
	if json.Unmarshal(line, &m) != nil {
		return
	}
	e := Event{Kind: EventTasks}
	for _, t := range m.Tasks {
		task := Task{Description: t.Description, Helper: t.Type == "local_agent"}
		if t.StartTime > 0 {
			task.Start = time.UnixMilli(t.StartTime)
		}
		e.Tasks = append(e.Tasks, task)
	}
	p.emit(e)
}

// compaction handles what claude says while it compacts the conversation: a
// status when it begins, another when it ends, and if it went well, the
// boundary after which the summary stands for what was before. It says none of
// this for a helper: message sees that one by the summary.
func (p *streamParser) compaction(subtype string, line []byte) {
	var m struct {
		Status   string `json:"status"`
		Result   string `json:"compact_result"`
		Error    string `json:"compact_error"`
		Metadata struct {
			PreTokens int `json:"pre_tokens"`
		} `json:"compact_metadata"`
	}
	if json.Unmarshal(line, &m) != nil {
		return
	}
	e := Event{Kind: EventCompaction}
	switch {
	case subtype == "compact_boundary":
		e.Context = m.Metadata.PreTokens
	case m.Status == "compacting":
		e.Partial = true
	case m.Result != "" && m.Result != "success":
		e.IsError, e.Text = true, m.Error
	default: // another status, or the success that the boundary reports
		return
	}
	p.emit(e)
}

// summaryStart is how the message begins with which claude gives the model
// the summary of a compacted conversation.
const summaryStart = "This session is being continued from a previous conversation"

// message handles a complete message. claude prints one for each content
// block.
func (p *streamParser) message(line []byte, fromAssistant bool) {
	var msg struct {
		from
		Synthetic bool `json:"isSynthetic"` // claude put it in itself
		Message   struct {
			ID      string          `json:"id"`
			Model   string          `json:"model"`
			Usage   rawUsage        `json:"usage"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &msg) != nil {
		return
	}
	var blocks []struct {
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		Thinking  string          `json:"thinking"`
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		Input     json.RawMessage `json:"input"`
		ToolUseID string          `json:"tool_use_id"`
		Content   json.RawMessage `json:"content"`
		IsError   bool            `json:"is_error"`
	}
	if json.Unmarshal(msg.Message.Content, &blocks) != nil {
		return // a plain string: text put in by claude itself, not a block
	}
	emit, helper := p.emit, false
	if h, id, ok := p.sender(msg.from); ok {
		helper = true
		if h != nil {
			p.helperMessage(h, fromAssistant, msg.Message.ID, msg.Message.Model, msg.Message.Usage)
		}
		emit = func(e Event) {
			e.Helper = id
			if h != nil && fromAssistant {
				h.wrote(e)
			}
			p.emit(e)
		}
	}
	for _, b := range blocks {
		switch EventKind(b.Type) {
		case EventText:
			// In user messages, claude puts in text of its own, such as
			// "[Request interrupted by user]".
			if fromAssistant {
				emit(Event{Kind: EventText, Text: b.Text})
			} else if helper && msg.Synthetic && strings.HasPrefix(b.Text, summaryStart) {
				emit(Event{Kind: EventCompaction})
			}
		case EventThinking:
			emit(Event{Kind: EventThinking, Text: b.Thinking})
		case EventToolUse:
			emit(Event{Kind: EventToolUse, Tool: b.Name, ToolID: b.ID, Input: b.Input})
		case EventToolResult:
			emit(Event{Kind: EventToolResult, ToolID: b.ToolUseID, Text: resultText(b.Content), IsError: b.IsError})
		}
	}
}

// delta handles the start and the end of a message and the pieces of a block
// that is still being written.
func (p *streamParser) delta(line []byte) {
	var msg struct {
		// Set for messages of helpers. claude prints no pieces of those; if
		// it did, message would still handle them once they are complete.
		ParentToolUseID string `json:"parent_tool_use_id"`
		Event           struct {
			Type    string `json:"type"`
			Message struct {
				Model string   `json:"model"`
				Usage rawUsage `json:"usage"`
			} `json:"message"`
			Usage        json.RawMessage `json:"usage"` // message_delta
			ContentBlock struct {
				Type string `json:"type"`
				Name string `json:"name"`
				ID   string `json:"id"`
			} `json:"content_block"`
			Delta struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Thinking string `json:"thinking"`
			} `json:"delta"`
		} `json:"event"`
	}
	if json.Unmarshal(line, &msg) != nil {
		return
	}
	if msg.ParentToolUseID != "" {
		return
	}
	switch msg.Event.Type {
	case "message_start":
		p.call = &callUnderWay{start: time.Now(), usage: msg.Event.Message.Usage}
		if m := msg.Event.Message.Model; m != "" {
			p.emit(Event{Kind: EventModel, Model: m})
		}
		if n := msg.Event.Message.Usage.context(); n > 0 {
			p.emit(Event{Kind: EventContext, Context: n})
		}
	case "message_delta":
		// The output count in message_start is only the beginning. The counts
		// here are cumulative, so they replace the earlier ones; what is left
		// out stays as it was.
		if c := p.call; c != nil && msg.Event.Usage != nil {
			_ = json.Unmarshal(msg.Event.Usage, &c.usage)
		}
	case "message_stop":
		if c := p.call; c != nil {
			p.call = nil
			call := &Call{Start: c.start, End: time.Now()}
			call.Usage.add(c.usage)
			p.emit(Event{Kind: EventCall, Call: call})
		}
	case "content_block_start":
		b := msg.Event.ContentBlock
		p.partial = Event{Kind: EventKind(b.Type), Partial: true, Tool: b.Name, ToolID: b.ID}
		switch p.partial.Kind {
		case EventText, EventThinking, EventToolUse:
			p.emit(p.partial)
		}
	case "content_block_delta":
		d := msg.Event.Delta
		if d.Text == "" && d.Thinking == "" {
			return
		}
		p.partial.Text += d.Text + d.Thinking
		p.emit(p.partial)
	}
}

// imageSource is the text claude adds after an image in a tool result, to say
// where it saved a copy.
var imageSource = regexp.MustCompile(`^\[Image: source: [^\n]*\]$`)

// resultText returns a tool result as text. claude gives it as a string or
// as a list of blocks, of which only text blocks can be shown.
func resultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return string(raw)
	}
	var parts []string
	for i, b := range blocks {
		if i > 0 && blocks[i-1].Type == "image" && imageSource.MatchString(strings.TrimSpace(b.Text)) {
			continue
		}
		if b.Type == "text" {
			parts = append(parts, b.Text)
		} else {
			parts = append(parts, "["+b.Type+"]")
		}
	}
	return strings.Join(parts, "\n")
}
