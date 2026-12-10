// Package store keeps ideas, memos and agent records on disk, one folder per
// idea. It knows nothing about agents' sessions or the web UI.
package store

import (
	"encoding/json"
	"errors"
	"time"
)

// ErrNotFound is returned when an idea, memo or agent record does not exist.
var ErrNotFound = errors.New("not found")

// ErrConflict is returned when a memo was changed since the caller read it.
var ErrConflict = errors.New("version conflict")

// Idea is what is being worked on. Its inputs are the ones not about a memo,
// such as the question that started it.
type Idea struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Inputs  []Input   `json:"inputs,omitempty"`
	Created time.Time `json:"created"`
}

// Memo is one linked part of an idea. Content is Markdown. Links are the IDs
// of linked memos; a link is stored on both memos. Version counts the stored
// changes, whatever they touch: the store refuses an update based on an older
// version (optimistic locking).
type Memo struct {
	ID      string    `json:"id"`
	Version int       `json:"version"`
	Title   string    `json:"title"`
	Content string    `json:"content"`
	Links   []string  `json:"links,omitempty"`
	Inputs  []Input   `json:"inputs,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// Layout holds where an idea's memos are on the canvas and how large, by memo
// ID. It is stored apart from the memos, so that moving or resizing one does
// not change its version.
type Layout map[string]Frame

// Frame is the area of a memo on the canvas, in pixels: its top left corner
// and its size. W and H are 0 for a memo that was never resized.
type Frame struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w,omitempty"`
	H int `json:"h,omitempty"`
}

// Position is the top left corner of a memo on the canvas, in pixels.
type Position struct{ X, Y int }

// Size is the width and height of a memo on the canvas, in pixels.
type Size struct{ W, H int }

// Input is a user message on a memo or an idea. Target is what it is about
// within the memo, for example a list item; empty for the whole memo.
type Input struct {
	ID     string    `json:"id"`
	Target string    `json:"target,omitempty"`
	Text   string    `json:"text"`
	Time   time.Time `json:"time"`
}

// Agent roles.
const (
	RoleControl  = "control"
	RoleSubagent = "subagent"
)

// Agent statuses.
const (
	StatusRunning   = "running"   // working on a message, or about to
	StatusIdle      = "idle"      // waiting for a message
	StatusFinished  = "finished"  // done; a subagent's result is in Result
	StatusCancelled = "cancelled" // stopped by the user or the control agent
	StatusFailed    = "failed"    // the last call failed; see Error
)

// AgentRecord is the app's entry for an agent. Tools are the built-in tools a
// subagent was given when it was spawned: empty if it got none, nil if they
// are unknown because the record was stored before Tools existed. A control
// agent has none, and Tools is nil.
type AgentRecord struct {
	ID        string    `json:"id"`
	IdeaID    string    `json:"idea_id"`
	Role      string    `json:"role"`
	SessionID string    `json:"session_id,omitempty"`
	Task      string    `json:"task"`
	Status    string    `json:"status"`
	MemoID    string    `json:"memo_id,omitempty"` // the memo it concerns, if any
	Tools     []string  `json:"tools,omitzero"`    // omitzero, unlike omitempty, keeps an empty list
	Tokens    int       `json:"tokens"`            // total tokens over all exchanges
	Context   int       `json:"context"`           // context size after the last exchange
	CostUSD   float64   `json:"cost_usd"`
	Result    string    `json:"result,omitempty"` // last answer (Markdown)
	Error     string    `json:"error,omitempty"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
}

// Cancellable reports whether there is anything to cancel: only a running
// agent has a turn or queued messages.
func (r AgentRecord) Cancellable() bool { return r.Status == StatusRunning }

// Transcript entry kinds.
const (
	EntryPrompt     = "prompt"      // a message the app sent to the agent
	EntryText       = "text"        // text the agent wrote (Markdown)
	EntryThinking   = "thinking"    // the agent's thinking (Markdown)
	EntryToolUse    = "tool_use"    // a tool call
	EntryToolResult = "tool_result" // what a tool call returned
	EntryError      = "error"       // why a turn ended early
)

// TranscriptEntry is one thing that happened in an agent's session.
type TranscriptEntry struct {
	Time    time.Time       `json:"time"`
	Kind    string          `json:"kind"`
	Text    string          `json:"text,omitempty"`
	Tool    string          `json:"tool,omitempty"`     // EntryToolUse: the tool's name
	ToolID  string          `json:"tool_id,omitempty"`  // EntryToolUse, EntryToolResult: pairs a call with its result
	Input   json.RawMessage `json:"input,omitempty"`    // EntryToolUse: the tool's input
	IsError bool            `json:"is_error,omitempty"` // EntryToolResult: the call failed
}
