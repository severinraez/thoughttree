package agents

import (
	"bytes"
	"encoding/json"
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
	EventTasks      EventKind = "tasks"       // the commands running in the background have changed
)

// Event is something that happened in a session during a call.
//
// With Partial set, the block is still being written: Text is what there is
// of it so far, and the next event replaces it. A tool call's input is only
// known once it is complete.
type Event struct {
	Kind    EventKind
	Partial bool
	Text    string          // the text, the thinking or the tool's result; EventBlocked: the reason, may be empty
	Tool    string          // EventToolUse, EventBlocked: the tool's name
	ToolID  string          // EventToolUse, EventToolResult, EventBlocked: pairs a call with its result
	Input   json.RawMessage // EventToolUse, EventBlocked: the tool's input
	IsError bool            // EventToolResult: the call failed
	Context int             // EventContext: input tokens, as in Usage.Context
	Call    *Call           // EventCall: the call
	Session string          // EventSession: the session ID
	Model   string          // EventModel: the model's ID, for example "claude-opus-5-6"
	Limits  *Limits         // EventLimits: the five-hour and seven-day limits
	Message string          // EventRead: the message's ID
	Tasks   []Task          // EventTasks: all commands running in the background now
}

// Task is a command that runs in the background.
type Task struct {
	Description string    // what the agent says it does
	Start       time.Time // zero if claude does not say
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

	// calls holds the API calls under way. claude's own subagents make theirs
	// at the same time, so the key is the parent tool use ID ("" for the
	// session itself).
	calls map[string]*callUnderWay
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
		}(line)
	}
	switch head.Type {
	case "system":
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

// tasks handles claude's list of the commands in the background.
func (p *streamParser) tasks(line []byte) {
	var m struct {
		Tasks []struct {
			Description string `json:"description"`
			StartTime   int64  `json:"start_time"` // in ms
		} `json:"tasks"`
	}
	if json.Unmarshal(line, &m) != nil {
		return
	}
	e := Event{Kind: EventTasks}
	for _, t := range m.Tasks {
		task := Task{Description: t.Description}
		if t.StartTime > 0 {
			task.Start = time.UnixMilli(t.StartTime)
		}
		e.Tasks = append(e.Tasks, task)
	}
	p.emit(e)
}

// message handles a complete message. claude prints one for each content
// block.
func (p *streamParser) message(line []byte, fromAssistant bool) {
	var msg struct {
		Message struct {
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
	for _, b := range blocks {
		switch EventKind(b.Type) {
		case EventText:
			// In user messages, claude puts in text of its own, such as
			// "[Request interrupted by user]".
			if fromAssistant {
				p.emit(Event{Kind: EventText, Text: b.Text})
			}
		case EventThinking:
			p.emit(Event{Kind: EventThinking, Text: b.Thinking})
		case EventToolUse:
			p.emit(Event{Kind: EventToolUse, Tool: b.Name, ToolID: b.ID, Input: b.Input})
		case EventToolResult:
			p.emit(Event{Kind: EventToolResult, ToolID: b.ToolUseID, Text: resultText(b.Content), IsError: b.IsError})
		}
	}
}

// delta handles the start and the end of a message and the pieces of a block
// that is still being written.
func (p *streamParser) delta(line []byte) {
	var msg struct {
		// Set for messages of claude's own subagents, which have a context
		// of their own.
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
	switch msg.Event.Type {
	case "message_start":
		if p.calls == nil {
			p.calls = make(map[string]*callUnderWay)
		}
		p.calls[msg.ParentToolUseID] = &callUnderWay{start: time.Now(), usage: msg.Event.Message.Usage}
		if m := msg.Event.Message.Model; m != "" && msg.ParentToolUseID == "" {
			p.emit(Event{Kind: EventModel, Model: m})
		}
		if n := msg.Event.Message.Usage.context(); n > 0 && msg.ParentToolUseID == "" {
			p.emit(Event{Kind: EventContext, Context: n})
		}
	case "message_delta":
		// The output count in message_start is only the beginning. The counts
		// here are cumulative, so they replace the earlier ones; what is left
		// out stays as it was.
		if c := p.calls[msg.ParentToolUseID]; c != nil && msg.Event.Usage != nil {
			_ = json.Unmarshal(msg.Event.Usage, &c.usage)
		}
	case "message_stop":
		if c := p.calls[msg.ParentToolUseID]; c != nil {
			delete(p.calls, msg.ParentToolUseID)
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
