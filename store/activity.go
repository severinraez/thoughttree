package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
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
// a reset of the agents. Status and Questions are what a subagent reported
// with the change (see MemoChange); empty for the control agent.
type Activity struct {
	Time      time.Time `json:"time"`
	MemoID    string    `json:"memo_id"`
	Version   int       `json:"version"` // of the memo after the change
	Kind      string    `json:"kind"`
	AgentID   string    `json:"agent_id"`
	Role      string    `json:"role"` // RoleControl or RoleSubagent
	Status    string    `json:"status,omitempty"`
	Questions bool      `json:"questions,omitempty"`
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
	data, err := os.ReadFile(s.activityFile(ideaID))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read activities: %w", err)
	}
	var as []Activity
	for line := range bytes.Lines(data) {
		var a Activity
		if json.Unmarshal(line, &a) == nil { // skip a line cut short by a crash
			as = append(as, a)
		}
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
