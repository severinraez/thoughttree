// Package store keeps ideas, memos, images and agent records on disk, one
// folder per idea. It knows nothing about agents' sessions or the web UI.
package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// ErrNotFound is returned when an idea, memo, image or agent record does not
// exist.
var ErrNotFound = errors.New("not found")

// ErrIdeaTitle is returned when an idea would be renamed to nothing.
var ErrIdeaTitle = errors.New("an idea needs a title")

// ErrNoInstructions is returned when instructions for subagents would have no
// text.
var ErrNoInstructions = errors.New("instructions need a text")

// ErrResetting is returned for input to an idea whose agents are being
// reset. The store does not return it; it marks the state that
// Idea.Resetting records.
var ErrResetting = errors.New("the agents are being reset")

// ErrConflict is returned when a memo was changed since the caller read it.
var ErrConflict = errors.New("version conflict")

// ErrArchived is returned when a change to an archived memo is refused.
var ErrArchived = errors.New("memo is archived")

// ErrRunnerNotAllowed is returned for a runner an idea does not allow, or
// that is not configured, and for runner settings that break the rules. The
// store does not return it; the app does, and
// the web UI answers it with 400.
var ErrRunnerNotAllowed = errors.New("runner not allowed")

// InputOptions are the choices the user made with an input, besides its
// text and images.
type InputOptions struct {
	// Handover is "Hand over first".
	Handover bool
	// Runner is the runner the user chose for the work on the input; empty
	// means the memo's runner, or the idea's default for an input on the
	// idea. Input.Runner stores it if it differs from that.
	Runner string
	// At, AddsTo and LinkTo are as in Input, for an input on the idea.
	At     *Position
	AddsTo string
	LinkTo string
}

// Idea is what is being worked on. Its inputs are the ones not about a memo,
// such as the question that started it. ArchiveToldAt is the latest archive
// time of a memo the control agent has been told about; zero if none. The app
// makes the title from the first input; the user can change it.
type Idea struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	Inputs        []Input   `json:"inputs,omitempty"`
	Created       time.Time `json:"created"`
	ArchiveToldAt time.Time `json:"archive_told_at,omitzero"`
	// Resetting is set while the user resets the idea's agents: the app waits
	// for them to finish and then archives them.
	Resetting bool `json:"resetting,omitempty"`
	// LinkChanges are the links the user made or removed that the control
	// agent has not been told about yet, oldest first. A change undone before
	// it was told is not in it.
	LinkChanges []LinkChange `json:"link_changes,omitempty"`
	// PrunedAgents are the agents the user pruned that the control agent has
	// not been told about yet, oldest first.
	PrunedAgents []PrunedAgent `json:"pruned_agents,omitempty"`
	// DeletedFiles are the names of the files the user deleted that the
	// control agent has not been told about yet, oldest first.
	DeletedFiles []string `json:"deleted_files,omitempty"`
	// ControlHandover is the ID of the control agents' handover memo, which
	// each control agent edits before it hands over to its successor; empty
	// until the first handover. Control agents change ID at each handover, so
	// the reference lives on the idea.
	ControlHandover string `json:"control_handover,omitempty"`
	// Runners are the runners the idea's subagents may run on, and the one
	// they run on unless told otherwise. Zero means host only.
	Runners IdeaRunners `json:"runners,omitzero"` // omitzero: omitempty never leaves out a struct
	// Instructions is the user's guidance for the idea's control agent, in
	// Markdown; empty if there is none.
	Instructions string `json:"instructions,omitempty"`
	// SubagentInstructions is the user's guidance for the idea's subagents,
	// in the order it was added. SortedSubagentInstructions has the order in
	// which it counts and is shown.
	SubagentInstructions []SubagentInstructions `json:"subagent_instructions,omitempty"`
	// Effort is how thoroughly the idea's agents think.
	Effort IdeaEffort `json:"effort,omitzero"`
	// SettingsChanged says which settings the user changed that the control
	// agent has not been told about yet: SettingRunners, SettingInstructions.
	SettingsChanged []string `json:"settings_changed,omitempty"`
	// CLIKeys are the keys with which the user's own Claude CLI sessions
	// connect to the idea, the oldest first.
	CLIKeys []CLIKey `json:"cli_keys,omitempty"`
	// CLIToldAt is the time of the latest change by a CLI session that a
	// control agent was told about.
	CLIToldAt time.Time `json:"cli_told_at,omitzero"`
}

// The idea settings NoteSettingChange takes.
const (
	SettingRunners      = "runners"
	SettingInstructions = "instructions"
)

// HostRunner is the runner that starts agents on the user's machine, as the
// app always did. The control agent always runs there. An empty runner name
// anywhere in the store means HostRunner.
const HostRunner = "host"

// RunnerOrHost returns name, or HostRunner if name is empty.
func RunnerOrHost(name string) string {
	if name == "" {
		return HostRunner
	}
	return name
}

// IdeaRunners are the runners an idea allows, by name, and its default
// runner. The store does not check them against the configured runners or
// each other; the app does when the user changes them.
type IdeaRunners struct {
	Allowed []string `json:"allowed,omitempty"`
	Default string   `json:"default,omitempty"`
}

// AllowedOrHost returns the allowed runners, or just HostRunner if none are
// stored.
func (r IdeaRunners) AllowedOrHost() []string {
	if len(r.Allowed) == 0 {
		return []string{HostRunner}
	}
	return slices.Clone(r.Allowed)
}

// DefaultOrHost returns the default runner, or HostRunner if none is stored.
func (r IdeaRunners) DefaultOrHost() string { return RunnerOrHost(r.Default) }

// IdeaEffort is the effort level of an idea's control agent, and of its
// subagents for which none was chosen. Empty means the app's default.
type IdeaEffort struct {
	Control  string `json:"control,omitempty"`
	Subagent string `json:"subagent,omitempty"`
}

// PrunedAgent is an agent the user pruned: its ID and task.
type PrunedAgent struct {
	ID   string `json:"id"`
	Task string `json:"task"`
}

// LinkChange is a link between memos A and B that the user made (Linked) or
// removed.
type LinkChange struct {
	A      string `json:"a"`
	B      string `json:"b"`
	Linked bool   `json:"linked,omitempty"`
}

// joins reports whether c is about the link between memos a and b, in either
// direction.
func (c LinkChange) joins(a, b string) bool {
	return c.A == a && c.B == b || c.A == b && c.B == a
}

// Memo is one linked part of an idea. Content is Markdown. A link is stored
// on both memos. Version counts the stored changes, whatever they touch: the
// store refuses an update based on an older version (optimistic locking).
// ArchivedAt is when the memo was archived, zero if not: an archived memo
// cannot be changed any more. ArchivedBy is who archived it: ArchivedByUser
// or the ID of the control agent that did. UnarchivedAt is when the user last
// restored it from the archive, zero if never.
//
// Status and Questions are shown above the content: the memo status the
// writing agent reported (one of MemoStatuses), and questions for the user,
// each Markdown without a number; both are empty if there are none. ContentVersion is the version
// at which Title, Content, Status or Questions last changed, so that an
// agent can tell whether what it read is still current; 0 if unknown,
// because the memo was last changed before the field existed.
//
// Kind is empty for a normal memo, which is for the user, and KindHandover or
// KindNotes for an agent memo: agents' working notes, shown as a compact card
// that only has a header. Agent memos have no status, questions or inputs.
//
// Runner is the runner of the agent that wrote the memo; empty means
// HostRunner.
type Memo struct {
	ID             string    `json:"id"`
	Version        int       `json:"version"`
	ContentVersion int       `json:"content_version,omitempty"`
	Title          string    `json:"title"`
	Content        string    `json:"content"`
	Status         string    `json:"status,omitempty"`
	Questions      []string  `json:"questions,omitempty"`
	Kind           string    `json:"kind,omitempty"`
	Runner         string    `json:"runner,omitempty"`
	Links          []Link    `json:"links,omitempty"`
	Inputs         []Input   `json:"inputs,omitempty"`
	Created        time.Time `json:"created"`
	Updated        time.Time `json:"updated"`
	ArchivedAt     time.Time `json:"archived_at,omitzero"` // omitzero: omitempty never leaves out a struct
	ArchivedBy     string    `json:"archived_by,omitempty"`
	// UnarchivedAt is newer than ArchivedAt if the memo was archived again.
	UnarchivedAt time.Time `json:"unarchived_at,omitzero"`
	// User marks a user memo among the memos of CanvasMemos. It is never stored:
	// see UserMemo.
	User bool `json:"-"`
}

// Kinds of agent memos (Memo.Kind).
const (
	// KindHandover is an agent memo with the state agents need to continue
	// their work in a fresh session. Only the app creates one.
	KindHandover = "handover"
	// KindNotes is an agent memo with anything else an agent wants to keep
	// that the user need not review.
	KindNotes = "notes"
)

// AgentMemo reports whether m is an agent memo rather than a memo for the
// user.
func (m Memo) AgentMemo() bool { return m.Kind != "" }

// HandoverPrefix starts a handover memo's title wherever it is shown. The app
// adds it from the memo's kind; the stored title leaves it out.
const HandoverPrefix = "Handover: "

// DisplayTitle is the memo's title as the user and the agents see it: a
// handover memo's starts with HandoverPrefix.
func (m Memo) DisplayTitle() string {
	if m.Kind == KindHandover {
		return HandoverPrefix + m.Title
	}
	return m.Title
}

// ArchivedByUser is Memo.ArchivedBy for a memo the user archived.
const ArchivedByUser = "user"

// Link is a memo's link to the memo with the given ID. It is archived when
// either memo is.
type Link struct {
	ID       string `json:"id"`
	Archived bool   `json:"archived,omitempty"`
}

// sameContent reports whether m and o agree in what ContentVersion tracks.
func (m Memo) sameContent(o Memo) bool {
	return m.Title == o.Title && m.Content == o.Content && m.Status == o.Status && slices.Equal(m.Questions, o.Questions)
}

// Archived reports whether the memo is archived.
func (m Memo) Archived() bool { return !m.ArchivedAt.IsZero() }

// LinkIDs returns the IDs of the linked memos, without those of archived
// links unless archived is true.
func (m Memo) LinkIDs(archived bool) []string {
	var ids []string
	for _, l := range m.Links {
		if archived || !l.Archived {
			ids = append(ids, l.ID)
		}
	}
	return ids
}

// hasLink reports whether m links to the memo id.
func (m Memo) hasLink(id string) bool {
	return slices.ContainsFunc(m.Links, func(l Link) bool { return l.ID == id })
}

// Layout holds where an idea's memos are on the canvas and how large, by memo
// ID. It is stored apart from the memos, so that moving or resizing one does
// not change its version.
type Layout map[string]Frame

// Frame is the area of a memo on the canvas, in pixels: its top left corner
// and its size. X and Y are negative for a memo that the user dragged left of
// or above where the canvas began. W and H are 0 for a memo that was never resized.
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

// Input is a user message on a memo or an idea. Text is Markdown. Target is
// what it is about within the memo, for example a list item; empty for the
// whole memo. Version is the memo's version once the input was added; 0 on
// the idea's inputs and on inputs added before the field existed. Runner is
// the runner the user chose for the message where it differs from the
// memo's runner (for an input on the idea, from the idea's default); empty
// means no other runner was chosen.
//
// An input on the idea may be about one new memo in particular. At is where on
// the canvas the user asked for it. AddsTo is the input whose placeholder the
// user wrote this one on, to add to it before the memo is there. LinkTo is the
// memo that the user drew a link from to where the new one goes. It may be a user
// memo, of which agents must not hear.
// DroppedAt is where the user last dropped this input's placeholder.
type Input struct {
	ID      string    `json:"id"`
	Target  string    `json:"target,omitempty"`
	Text    string    `json:"text"`
	Time    time.Time `json:"time"`
	Version int       `json:"version,omitempty"`
	Runner  string    `json:"runner,omitempty"`
	At      *Position `json:"at,omitempty"`
	AddsTo  string    `json:"adds_to,omitempty"`
	LinkTo  string    `json:"link_to,omitempty"`

	DroppedAt *Position `json:"dropped_at,omitempty"`
}

// Agent roles.
const (
	RoleControl  = "control"
	RoleSubagent = "subagent"
	// RoleCLI is the role of the user's own CLI sessions (see CLISession) in
	// activities. They are no agents of the app and have no AgentRecord.
	RoleCLI = "cli"
)

// Agent statuses.
const (
	StatusRunning   = "running"   // working on a message, or about to
	StatusIdle      = "idle"      // waiting for a message
	StatusFinished  = "finished"  // done; a subagent's result is in Result
	StatusCancelled = "cancelled" // stopped by the user or the control agent
	StatusFailed    = "failed"    // the last call failed; see Error
	StatusSuspended = "suspended" // was not done when the app stopped; waits for the user's choice
)

// Message is something an agent is told: one turn of its session.
type Message struct {
	Text       string `json:"text,omitempty"`        // empty if the message is not known any more
	FinishWork bool   `json:"finish_work,omitempty"` // the app asks a control agent to wrap up
	CutOff     bool   `json:"cut_off,omitempty"`     // the app stopped during the turn
	Input      bool   `json:"input,omitempty"`       // user input, not a report from the app or a subagent
	// Handover asks the agent to write its handover memo. A subagent then
	// continues in a fresh session; a control agent hands over to a new
	// control agent.
	Handover bool `json:"handover,omitempty"`
	// HandoverFor is the request the handover is for, if any: the handover
	// prompt quotes it, so that the agent writes down what it needs.
	HandoverFor string `json:"handover_for,omitempty"`
	// ID is set once the message was passed to an agent that was already
	// working, to know it again when the agent has read it.
	ID string `json:"id,omitempty"`
	// Stop asks to stop what the agent is running when it gets the message.
	Stop bool `json:"stop,omitempty"`
	// Inputs are the IDs of the user inputs the message passes on.
	Inputs []string `json:"inputs,omitempty"`
	// Where the control agent expects the result, if not in a new memo:
	// ResultMemo is the ID of an existing memo, ResultOf that of an input whose
	// memo, which was not there yet, will hold this result too. In a message
	// to the control agent, ResultOf is the input that the user's adds to.
	ResultMemo string `json:"result_memo,omitempty"`
	ResultOf   string `json:"result_of,omitempty"`
}

// Memo statuses a subagent reports when it writes a memo.
const (
	MemoAnswer         = "answer"           // it answers the question
	MemoBuilt          = "built"            // something was built, as the memo describes
	MemoWaitingForUser = "waiting for user" // the user has to answer or choose before the work goes on
)

// MemoStatuses are the memo statuses, in the order they are documented.
var MemoStatuses = []string{MemoAnswer, MemoBuilt, MemoWaitingForUser}

// MemoChange is a memo a subagent created or updated during a turn, with what
// it said about the memo. Several changes to one memo are kept as one: the
// latest title, status, summary and questions.
type MemoChange struct {
	MemoID           string   `json:"memo_id"`
	Title            string   `json:"title"`
	Created          bool     `json:"created,omitempty"` // created in this turn, not only updated
	LinkTo           []string `json:"link_to,omitempty"` // the memos it was linked to when created
	Status           string   `json:"status"`
	Summary          string   `json:"summary"`
	QuestionsForUser bool     `json:"questions_for_user,omitempty"`
}

// BlockedAction is a tool call that claude's permission check refused, for
// example in auto mode. It did not run.
type BlockedAction struct {
	Tool   string `json:"tool"`
	Action string `json:"action"`           // the command, the file or the like, in one line
	Reason string `json:"reason,omitempty"` // what the check said, in one line
}

// AgentRecord is the app's entry for an agent. Current, Read, Queue and Note hold
// what the agent still has to do, so that it outlives the app. Tools are the built-in tools a
// subagent was given when it was spawned: empty if it got none, nil if they
// are unknown because the record was stored before Tools existed. A control
// agent has none, and Tools is nil. Runner is the runner the agent runs on,
// which it keeps; empty means HostRunner, where control agents always run.
// Model is the model chosen for a subagent when it was spawned, which it keeps;
// empty means the default, which App.Agents fills in.
// UsedModel is the ID of the model that answered its latest API call, as
// claude reported it; empty until the first one.
// Effort is the effort level chosen for a subagent; empty means DefaultEffort,
// also for control agents. EffortLevel returns the one that counts.
type AgentRecord struct {
	ID        string       `json:"id"`
	IdeaID    string       `json:"idea_id"`
	Role      string       `json:"role"`
	Runner    string       `json:"runner,omitempty"`
	Model     string       `json:"model,omitempty"`
	UsedModel string       `json:"used_model,omitempty"`
	Effort    string       `json:"effort,omitempty"`
	SessionID string       `json:"session_id,omitempty"`
	Task      string       `json:"task"`
	Status    string       `json:"status"`
	MemoID    string       `json:"memo_id,omitempty"` // the memo it concerns, if any
	Tools     []string     `json:"tools,omitzero"`    // omitzero, unlike omitempty, keeps an empty list
	Tokens    int          `json:"tokens"`            // total tokens over all exchanges
	Context   int          `json:"context"`           // context size after the last exchange
	CostUSD   float64      `json:"cost_usd"`
	Result    string       `json:"result,omitempty"` // last answer (Markdown)
	Error     string       `json:"error,omitempty"`
	Current   *Message     `json:"current,omitempty"` // the message it is working on
	Read      []Message    `json:"read,omitempty"`    // messages it has read since it started on Current
	Queue     []Message    `json:"queue,omitempty"`   // the messages waiting for it, the next one first
	Note      string       `json:"note,omitempty"`    // put before its next message
	Changes   []MemoChange `json:"changes,omitempty"` // subagent: memos it changed and the control agent has not been told of
	// Blocked are the actions that were blocked in its last turn.
	Blocked []BlockedAction `json:"blocked,omitempty"`
	// AgentMemos are the IDs of the agent memos it works with, its handover
	// memo first if it has one. Several records may list the same memo.
	AgentMemos []string `json:"agent_memos,omitempty"`
	// Handovers counts the handovers after which a subagent continued in a
	// fresh session; it is in session Handovers+1.
	Handovers int `json:"handovers,omitempty"`
	// FirstPrompt is a subagent's first message, its task, which a fresh
	// session after a handover starts with.
	FirstPrompt string `json:"first_prompt,omitempty"`
	// Inputs are the IDs of all user inputs the agent was given, the oldest
	// first. The changes it makes to memos name the ones they are for.
	Inputs []string `json:"inputs,omitempty"`
	// Instructions is the ID of the instructions (see Store.Instructions) the
	// agent knows: those its session started with, or those it was told of
	// since. Empty if it has no session, or one from before they were recorded.
	Instructions string `json:"instructions,omitempty"`
	// Waiting is set while the agent waits for its runner to start before a
	// turn. The app fills it in; it is never stored.
	Waiting bool `json:"-"`
	// WaitsForBackground is set while a running agent has answered and only
	// waits for commands or helpers in the background. The app fills it in; it
	// is never stored.
	WaitsForBackground bool `json:"-"`
	// DefaultEffort is the effort level of the agent if none is chosen for it.
	// App.Agents fills it in; it is never stored.
	DefaultEffort string `json:"-"`
	// Helpers is how many of its helpers are running. The app fills it in; it
	// is never stored.
	Helpers int       `json:"-"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// EffortLevel returns the effort level of the agent's next turn, given that
// DefaultEffort is filled in.
func (r AgentRecord) EffortLevel() string { return cmp.Or(r.Effort, r.DefaultEffort) }

// Cancellable reports whether there is anything to cancel: only a running
// agent has a turn or queued messages.
func (r AgentRecord) Cancellable() bool { return r.Status == StatusRunning }

// Has reports whether the agent has the user input with the given ID and is
// not done with it: it works on it, or will once it gets to it.
func (r AgentRecord) Has(inputID string) bool { return slices.Contains(r.OpenInputs(), inputID) }

// PlaceholderID returns the ID of the placeholder on the canvas for the memo
// that an input on the idea is expected to lead to. The idea's Layout has the
// placeholder's frame under it, among those of the memos.
func PlaceholderID(inputID string) string { return placeholderPrefix + inputID }

// PlaceholderInput returns the input that the placeholder with the given ID is
// for, and false if id is not the ID of a placeholder.
func PlaceholderInput(id string) (inputID string, ok bool) {
	return strings.CutPrefix(id, placeholderPrefix)
}

const placeholderPrefix = "new-" // no memo ID has a hyphen

// OpenInputs returns the inputs that the agent has and is not done with: those
// of the message it is working on, of those it read meanwhile and of those that
// wait for it. An input can be in it more than once.
func (r AgentRecord) OpenInputs() []string {
	var ids []string
	for _, m := range r.OpenMessages() {
		ids = append(ids, m.Inputs...)
	}
	return ids
}

// OpenMessages returns the messages that the agent is not done with: the one it
// is working on, those it read meanwhile and those that wait for it.
func (r AgentRecord) OpenMessages() []Message {
	var ms []Message
	if r.Current != nil {
		ms = append(ms, *r.Current)
	}
	return slices.Concat(ms, r.Read, r.Queue)
}

// Unread returns how many messages wait for the agent that it has not read. A
// request for a handover, and the message a stopped agent was working on, do
// not count.
func (r AgentRecord) Unread() int {
	n := 0
	for _, m := range r.Queue {
		if !m.Handover && !m.FinishWork && !m.CutOff {
			n++
		}
	}
	return n
}

// Unfinished says what a suspended agent still had to do: whether it was cut
// off while working, and how many messages were waiting besides.
func (r AgentRecord) Unfinished() (working bool, waiting int) {
	working = len(r.Queue) > 0 && r.Queue[0].CutOff
	waiting = len(r.Queue)
	if working {
		waiting--
	}
	return working, waiting
}

// Transcript entry kinds.
const (
	EntryPrompt     = "prompt"      // a message the app sent to the agent
	EntryText       = "text"        // text the agent wrote (Markdown)
	EntryThinking   = "thinking"    // the agent's thinking (Markdown)
	EntryToolUse    = "tool_use"    // a tool call
	EntryToolResult = "tool_result" // what a tool call returned
	EntryError      = "error"       // why a turn ended early
	EntrySession    = "session"     // a new session begins here, after a handover
	EntryCompaction = "compaction"  // claude summarized the conversation so far to free up context, or failed to (IsError)
)

// TranscriptEntry is one thing that happened in an agent's session.
type TranscriptEntry struct {
	Time    time.Time       `json:"time"`
	Kind    string          `json:"kind"`
	Text    string          `json:"text,omitempty"`
	Tool    string          `json:"tool,omitempty"`     // EntryToolUse: the tool's name
	ToolID  string          `json:"tool_id,omitempty"`  // EntryToolUse, EntryToolResult: pairs a call with its result
	Input   json.RawMessage `json:"input,omitempty"`    // EntryToolUse: the tool's input
	IsError bool            `json:"is_error,omitempty"` // EntryToolResult: the call failed; EntryCompaction: it failed

	// Context is the size of the agent's context, in tokens, when it began
	// the step (API call) that this entry is the first of; 0 for the step's
	// other entries and for those the agent did not write. ContextWas is the
	// size at the step before, or 0 if there is none in the session.
	Context    int `json:"context,omitempty"`
	ContextWas int `json:"context_was,omitempty"`
}
