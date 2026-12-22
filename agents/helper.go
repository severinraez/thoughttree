package agents

import (
	"encoding/json"
	"strconv"
	"time"
)

// Helpers are claude's own subagents, which run inside the session: those an
// agent starts with the Agent tool, and those a skill with "context: fork"
// starts. The events of a helper have its ID in Event.Helper. claude reports a
// helper's messages only once they are complete, so they are never Partial.

// Helper is a helper that has started or ended.
type Helper struct {
	ID     string // as in Event.Helper
	Status HelperStatus

	// Only when it starts.
	ToolID string // the call that started it: of the Agent tool, or of the Skill tool
	Task   string // what it does, in a few words
	Type   string // the type of subagent, for example "general-purpose"
	Prompt string
}

// HelperStatus is how far a helper is.
type HelperStatus string

// The statuses of helpers.
const (
	HelperRunning  HelperStatus = "running"
	HelperFinished HelperStatus = "finished"
	HelperFailed   HelperStatus = "failed"
	HelperStopped  HelperStatus = "stopped" // before it was done
)

// helperState is what the parser knows of a helper that is running.
type helperState struct {
	id   string
	last time.Time // when it last did something, which is when its next API call starts

	// The API call whose messages arrive: claude prints one per content block.
	message string // the message's ID; empty between two calls
	start   time.Time
	end     time.Time
	usage   rawUsage
	chars   int // of all it wrote in the call
	tools   int // tool calls in it
}

// taskLine is claude's report about a task: a command or a helper.
type taskLine struct {
	TaskID      string `json:"task_id"`
	TaskType    string `json:"task_type"`
	ToolUseID   string `json:"tool_use_id"`
	Description string `json:"description"`
	Type        string `json:"subagent_type"`
	Prompt      string `json:"prompt"`
	Status      string `json:"status"`
	Usage       struct {
		TotalTokens int `json:"total_tokens"`
	} `json:"usage"`
}

// helperTask handles a report that a task has started or ended, if the task is
// a helper.
func (p *streamParser) helperTask(subtype string, line []byte) {
	var t taskLine
	if json.Unmarshal(line, &t) != nil || t.TaskID == "" {
		return
	}
	switch subtype {
	case "task_started":
		if t.TaskType == "local_agent" {
			p.startHelper(Helper{ID: t.TaskID, ToolID: t.ToolUseID, Task: t.Description, Type: t.Type, Prompt: t.Prompt})
		}
	case "task_notification":
		h := p.helpers[t.TaskID]
		if h == nil {
			return
		}
		p.endHelperCall(h, t.Usage.TotalTokens)
		delete(p.helpers, h.id)
		status := HelperStopped
		switch t.Status {
		case "completed":
			status = HelperFinished
		case "failed":
			status = HelperFailed
		}
		p.emit(Event{Kind: EventHelper, Helper: h.id, About: &Helper{ID: h.id, Status: status}})
	}
}

func (p *streamParser) startHelper(about Helper) *helperState {
	if p.helpers == nil {
		p.helpers, p.helperOf = make(map[string]*helperState), make(map[string]string)
	}
	h := &helperState{id: about.ID, last: time.Now()}
	p.helpers[h.id] = h
	p.helperOf[about.ToolID] = h.id
	about.Status = HelperRunning
	p.emit(Event{Kind: EventHelper, Helper: h.id, About: &about})
	return h
}

// from says which helper a message is from.
type from struct {
	ParentToolUseID string `json:"parent_tool_use_id"` // the call that started the helper; empty for the agent itself
	AgentID         string `json:"agent_id"`
	Type            string `json:"subagent_type"`
	Task            string `json:"task_description"`
}

// sender returns the helper that a message is from. ok is false for a message
// of the agent itself. The helper is nil if it has ended: claude may still
// print how its last calls were stopped.
func (p *streamParser) sender(f from) (h *helperState, id string, ok bool) {
	if f.ParentToolUseID == "" {
		return nil, "", false
	}
	id = f.AgentID
	if id == "" {
		id = p.helperOf[f.ParentToolUseID]
	}
	if id == "" {
		id = f.ParentToolUseID
	}
	if h = p.helpers[id]; h == nil && p.helperOf[f.ParentToolUseID] != id {
		// claude did not report its start.
		h = p.startHelper(Helper{ID: id, ToolID: f.ParentToolUseID, Task: f.Task, Type: f.Type})
	}
	return h, id, true
}

// helperMessage notes a message of a helper before its blocks are reported.
func (p *streamParser) helperMessage(h *helperState, fromAssistant bool, id, model string, u rawUsage) {
	now := time.Now()
	defer func() { h.last = now }()
	if !fromAssistant {
		p.endHelperCall(h, 0)
		return
	}
	if id != h.message || id == "" {
		p.endHelperCall(h, 0)
		h.message, h.start, h.usage = id, h.last, u
		if model != "" {
			p.emit(Event{Kind: EventModel, Helper: h.id, Model: model})
		}
		if n := u.context(); n > 0 {
			p.emit(Event{Kind: EventContext, Helper: h.id, Context: n})
		}
	}
	h.end = now
}

// endHelperCall reports the API call of h under way, if any, as finished.
//
// claude does not say how many tokens a helper's call put out, only how many
// it had when the answer began. When the helper has finished, total is the
// context of its last call plus its output. For the calls before that, the
// output is estimated from what the helper wrote, of which thinking is only a
// summary: in tests that was within about a third of the real number.
func (p *streamParser) endHelperCall(h *helperState, total int) {
	if h.message == "" {
		return
	}
	estimate := h.chars*2/5 + 45*h.tools
	h.usage.OutputTokens = max(h.usage.OutputTokens, estimate)
	if n := total - h.usage.context(); n > 0 {
		h.usage.OutputTokens = n
	}
	call := &Call{Start: h.start, End: h.end}
	call.Usage.add(h.usage)
	h.message, h.chars, h.tools = "", 0, 0
	p.emit(Event{Kind: EventCall, Helper: h.id, Call: call})
}

// wrote counts what a helper wrote in a block.
func (h *helperState) wrote(e Event) {
	h.chars += len(e.Text) + len(e.Input)
	if e.Kind == EventToolUse {
		h.tools++
	}
}

// settings returns the --settings of a call as JSON.
func (cfg Config) settings() string {
	s := map[string]any{
		// Without it, thinking blocks come without their text.
		"showThinkingSummaries": true,
	}
	if cfg.ReportHelpers {
		env := map[string]string{
			// The same as --forward-subagent-text, but a claude that doesn't
			// know it yet ignores it.
			"CLAUDE_CODE_FORWARD_SUBAGENT_TEXT": "1",
		}
		if cfg.MaxHelpers > 0 {
			env["CLAUDE_CODE_MAX_CONCURRENT_SUBAGENTS"] = strconv.Itoa(cfg.MaxHelpers)
		}
		if cfg.MaxHelperDepth > 0 {
			env["CLAUDE_CODE_MAX_SUBAGENT_SPAWN_DEPTH"] = strconv.Itoa(cfg.MaxHelperDepth)
		}
		s["env"] = env
	}
	b, err := json.Marshal(s)
	if err != nil {
		panic(err) // only strings and a bool
	}
	return string(b)
}
