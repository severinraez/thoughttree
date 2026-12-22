package agents

import (
	"encoding/json"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/severinraez/thoughttree/internal/feed"
)

// Input is the open input of a running call (see Config.OnInput). Its methods
// are safe for concurrent use, do not wait for claude, and may be called after
// the call has ended. They must not be called from OnEvent.
type Input interface {
	// Send passes a message to claude, which reads it after the tool call it
	// is at, or at once if only background commands are left. id is a UUID; an
	// EventRead with it follows when claude has read the message. If a command
	// keeps claude from reading it for a few seconds, the command is moved to
	// the background, and claude is told so.
	//
	// Send returns false if the call takes no more messages. A message
	// without an EventRead by the end of the call was not read.
	Send(id, text string) bool

	// Stop interrupts what claude is doing, including a running command, and
	// stops its background commands. claude then goes on with the messages
	// sent after Stop; there should be one, or the call ends with an error.
	Stop()

	// StopHelper stops the helper with the given ID, and passes note to
	// claude, which goes on. It returns false if the call has ended.
	StopHelper(id, note string) bool
}

// Variables, so that tests can shorten them.
var (
	// moveAfter is how long a message waits for a running command before the
	// command is moved to the background.
	moveAfter = 5 * time.Second
	// settle is how long claude gets to go on by itself after a background
	// command has ended.
	settle = 3 * time.Second
	// unreadLimit is how long claude may do nothing although it was sent a
	// message, before the input is closed. It does not count while something
	// runs in the background (see restLocked).
	unreadLimit = time.Minute
)

// movedNote is sent along when running commands are moved to the background:
// without it, claude tends to go on as if they were done.
const movedNote = `[note from the app]
So that you could read a new message, the app moved the command or the helpers you were waiting for to the background, if they had not ended by then. They were not stopped and are still running. Wait for their results before you do anything that depends on them.`

// input is the Input of a call to claude with streamed JSON input. It follows
// claude's output to know when a message was read, which commands run, and
// when the call is done: then it closes claude's stdin, and claude exits.
type input struct {
	feed *feed.Feed

	mu         sync.Mutex
	closed     bool
	requests   int                  // control requests sent
	unread     map[string]time.Time // messages sent and not read, by ID → when sent
	notes      map[string]bool      // unread movedNotes, by ID
	foreground map[string]bool      // commands and helpers claude waits for → whether they were asked to move
	background []string             // tasks in the background

	idle    bool // claude has answered and does nothing by itself
	ended   bool // a background task has ended since the last answer
	idleFor *time.Timer
	move    *time.Timer
}

func newInput(prompt string) *input {
	in := &input{
		feed:       feed.New(),
		unread:     make(map[string]time.Time),
		notes:      make(map[string]bool),
		foreground: make(map[string]bool),
	}
	in.message("", prompt)
	return in
}

func (in *input) write(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // only maps and strings are passed
	}
	in.feed.Write(append(b, '\n'))
}

func (in *input) message(id, text string) {
	m := map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}}
	if id != "" {
		m["uuid"] = id
	}
	in.write(m)
}

func (in *input) request(r map[string]any) {
	in.requests++
	in.write(map[string]any{"type": "control_request", "request_id": "r" + strconv.Itoa(in.requests), "request": r})
}

// Send implements Input.
func (in *input) Send(id, text string) bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed {
		return false
	}
	in.message(id, text)
	in.unread[id] = time.Now()
	if in.idle {
		in.restLocked(unreadLimit)
	}
	if in.move == nil {
		in.move = time.AfterFunc(moveAfter, in.moveCommands)
	}
	return true
}

// Stop implements Input.
func (in *input) Stop() {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed {
		return
	}
	in.request(map[string]any{"subtype": "interrupt"})
	for _, id := range in.background {
		in.request(map[string]any{"subtype": "stop_task", "task_id": id})
	}
}

// StopHelper implements Input. The note goes first, so that claude reads it
// together with the news that the helper was stopped: claude's own words for
// that sound as if the user wanted all work to stop.
func (in *input) StopHelper(id, note string) bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed {
		return false
	}
	noteID := NewMessageID()
	in.notes[noteID] = true
	in.message(noteID, note)
	in.request(map[string]any{"subtype": "stop_task", "task_id": id})
	if in.idle {
		in.restLocked(unreadLimit)
	}
	return true
}

// moveCommands moves the running commands and helpers to the background if a message has
// been waiting for them long enough. It runs again as long as messages wait.
func (in *input) moveCommands() {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.move = nil
	if in.closed || len(in.unread) == 0 {
		return
	}
	var sent time.Time // the oldest one
	for _, t := range in.unread {
		if sent.IsZero() || t.Before(sent) {
			sent = t
		}
	}
	if time.Since(sent) >= moveAfter {
		ask := false
		for id, asked := range in.foreground {
			if !asked {
				in.foreground[id] = true
				ask = true
			}
		}
		if ask {
			id := NewMessageID()
			in.notes[id] = true
			in.message(id, movedNote)
			in.request(map[string]any{"subtype": "background_tasks"})
		}
	}
	in.move = time.AfterFunc(moveAfter, in.moveCommands)
}

// close ends the input. Messages sent before are still read.
func (in *input) close() {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.closeLocked()
}

func (in *input) closeLocked() {
	in.closed = true
	in.feed.Close()
	in.busyLocked()
	if in.move != nil {
		in.move.Stop()
		in.move = nil
	}
}

// restLocked notes that claude does nothing by itself, and closes the input
// if that stays so for d. While commands or helpers run in the background, it
// stays open however long they take: claude goes on when they end, and could
// not be sent anything any more if it were closed.
func (in *input) restLocked(d time.Duration) {
	in.busyLocked()
	in.idle = true
	if len(in.background) > 0 {
		return
	}
	var t *time.Timer
	t = time.AfterFunc(d, func() {
		in.mu.Lock()
		defer in.mu.Unlock()
		if in.idleFor == t { // otherwise it was stopped too late
			in.closeLocked()
		}
	})
	in.idleFor = t
}

// waiting reports whether claude has answered and only waits for commands or
// helpers in the background.
func (in *input) waiting() bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.idle && len(in.background) > 0
}

// busyLocked notes that claude is working.
func (in *input) busyLocked() {
	in.idle = false
	if in.idleFor != nil {
		in.idleFor.Stop()
		in.idleFor = nil
	}
}

// observe follows a line of claude's output. It returns the ID of the message
// that claude has read according to it, or "".
func (in *input) observe(kind, subtype string, line []byte) string {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed && kind != "user" {
		return ""
	}
	if kind == "assistant" || kind == "user" {
		var m struct {
			ParentToolUseID string `json:"parent_tool_use_id"`
		}
		if json.Unmarshal(line, &m) == nil && m.ParentToolUseID != "" {
			return "" // a helper works, which says nothing about claude itself
		}
	}
	switch kind {
	case "assistant", "stream_event":
		in.busyLocked()
	case "user":
		in.busyLocked()
		var m struct {
			UUID     string `json:"uuid"`
			IsReplay bool   `json:"isReplay"`
		}
		if json.Unmarshal(line, &m) != nil || !m.IsReplay {
			return ""
		}
		delete(in.notes, m.UUID)
		if _, ok := in.unread[m.UUID]; ok {
			delete(in.unread, m.UUID)
			return m.UUID
		}
	case "result":
		in.answeredLocked()
	case "system":
		in.taskLocked(subtype, line)
	}
	return ""
}

// answeredLocked decides whether the call is done after an answer.
func (in *input) answeredLocked() {
	ended := in.ended
	in.ended = false
	clear(in.foreground)
	switch {
	case len(in.unread)+len(in.notes) > 0 || len(in.background) > 0:
		in.restLocked(unreadLimit)
	case ended:
		// claude may not have looked at its result yet.
		in.restLocked(settle)
	default:
		in.closeLocked()
	}
}

// taskLocked follows claude's reports on commands and helpers. claude reports
// the start of a foreground command only once it has run for about 3 s.
func (in *input) taskLocked(subtype string, line []byte) {
	var m struct {
		TaskID       string `json:"task_id"`
		TaskType     string `json:"task_type"`
		Backgrounded bool   `json:"is_backgrounded"`
		// ParentTaskID is the helper that started the task; claude itself does
		// not wait for it.
		ParentTaskID string `json:"parent_task_id"`
		Patch        struct {
			Backgrounded bool `json:"is_backgrounded"`
		} `json:"patch"`
		Tasks []struct {
			TaskID string `json:"task_id"`
		} `json:"tasks"`
	}
	if json.Unmarshal(line, &m) != nil {
		return
	}
	switch subtype {
	case "init": // claude begins an answer
		in.busyLocked()
	case "task_started":
		if !m.Backgrounded && m.ParentTaskID == "" && (m.TaskType == "local_bash" || m.TaskType == "local_agent") {
			in.foreground[m.TaskID] = false
		}
	case "task_updated":
		if m.Patch.Backgrounded {
			delete(in.foreground, m.TaskID)
		}
	case "task_notification":
		delete(in.foreground, m.TaskID)
	case "background_tasks_changed":
		now := make([]string, 0, len(m.Tasks))
		for _, t := range m.Tasks {
			now = append(now, t.TaskID)
		}
		if slices.ContainsFunc(in.background, func(id string) bool { return !slices.Contains(now, id) }) {
			in.ended = true
		}
		in.background = now
		if in.idle && len(now) == 0 {
			if len(in.unread)+len(in.notes) > 0 {
				in.restLocked(unreadLimit)
			} else {
				in.restLocked(settle)
			}
		}
	}
}
