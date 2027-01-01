package store

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Kinds of memo activity.
const (
	ActivityCreated  = "created"
	ActivityUpdated  = "updated" // its title or text changed
	ActivityArchived = "archived"
)

// Activity is something an agent did to a memo. An idea's activities are
// kept in the order they happened, and never changed or removed, also not by
// a reset of the agents. Status and Questions are the memo's status after
// the change, and whether it has questions for the user then.
//
// Inputs are the IDs of the user inputs the change is for, and Notes what the
// agent says about it, for the user; without notes it is a minor change. Turn
// is when the agent's turn began in which it made the change, which tells
// apart the notes of different turns.
type Activity struct {
	Time    time.Time `json:"time"`
	MemoID  string    `json:"memo_id"`
	Version int       `json:"version"` // of the memo after the change
	Kind    string    `json:"kind"`
	AgentID string    `json:"agent_id"`
	Role    string    `json:"role"`             // RoleControl, RoleSubagent or RoleCLI
	Helper  string    `json:"helper,omitempty"` // the ID of the agent's helper that did it, if it was one
	// HelperTask is what that helper does, in a few words.
	HelperTask string `json:"helper_task,omitempty"`
	// Task and Runner are a subagent's task and the runner it ran on
	// (HostRunner for host), kept here for when its record is gone. Empty for
	// others, and for activities from before they were recorded.
	Task   string `json:"task,omitempty"`
	Runner string `json:"runner,omitempty"`

	Status    string `json:"status,omitempty"`
	Questions bool   `json:"questions,omitempty"`

	Inputs []string `json:"inputs,omitempty"`
	// Shared are inputs that a new memo is for too, though the agent did not
	// name them: they were to share it with Inputs (see Shares).
	Shared []string     `json:"shared,omitempty"`
	Notes  []ChangeNote `json:"notes,omitempty"`
	Turn   time.Time    `json:"turn,omitzero"`
}

// For reports whether the change is for the input, named or shared.
func (a Activity) For(inputID string) bool {
	return slices.Contains(a.Inputs, inputID) || slices.Contains(a.Shared, inputID)
}

// ChangeNote says in a few words what changed in a chapter of a memo. Chapter
// is the slug of its heading (see internal/chapter), empty for the whole memo.
type ChangeNote struct {
	Chapter string `json:"chapter,omitempty"`
	Note    string `json:"note"`
}

// AppendActivity adds a to the end of an idea's activities. It sets the
// activity's Time if it is empty.
func (s *Store) AppendActivity(ideaID string, a Activity) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.idea(ideaID); err != nil {
		return err
	}
	if a.Time.IsZero() {
		a.Time = now()
	}
	if err := appendLine(s.activityFile(ideaID), a); err != nil {
		return fmt.Errorf("append activity: %w", err)
	}
	return nil
}

// Activities returns an idea's activities, the oldest first. An idea from
// before activities were recorded has none.
func (s *Store) Activities(ideaID string) ([]Activity, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.idea(ideaID); err != nil {
		return nil, err
	}
	as, err := readLines[Activity](s.activityFile(ideaID))
	if err != nil {
		return nil, fmt.Errorf("read activities: %w", err)
	}
	return as, nil
}

func (s *Store) activityFile(id string) string {
	return filepath.Join(s.ideaDir(id), "activity.jsonl")
}

// appendLine adds v as a line of JSON to the end of the file at path, which
// it creates if needed, with its folder.
func appendLine(path string, v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	// A crash can leave half a line at the end. End it, so that only that
	// line is lost and not this one too.
	if size, err := f.Seek(0, io.SeekEnd); err == nil && size > 0 {
		var last [1]byte
		if _, err := f.ReadAt(last[:], size-1); err == nil && last[0] != '\n' {
			line = append([]byte{'\n'}, line...)
		}
	}
	_, err = f.Write(line)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
