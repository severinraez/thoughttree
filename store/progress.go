package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Kinds of input progress.
const (
	InputSent     = "sent"     // the user sent it to the agents
	InputFinished = "finished" // the last agent that had it is done
	InputStopped  = "stopped"  // that agent was cancelled or failed
)

// InputProgress is a step in the agents' work on a user input. An idea's
// progress is kept like its activities, in the order it happened. Inputs from
// before it was recorded have none. AgentID and Role are the agent that
// finished or stopped; empty for InputSent.
type InputProgress struct {
	Time    time.Time `json:"time"`
	InputID string    `json:"input_id"`
	Kind    string    `json:"kind"`
	AgentID string    `json:"agent_id,omitempty"`
	Role    string    `json:"role,omitempty"`
	Task    string    `json:"task,omitempty"`   // a subagent's, as in Activity
	Runner  string    `json:"runner,omitempty"` // a subagent's, as in Activity
}

// AppendInputProgress adds p to the end of an idea's input progress. It sets
// its Time if it is empty.
func (s *Store) AppendInputProgress(ideaID string, p InputProgress) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.idea(ideaID); err != nil {
		return err
	}
	if p.Time.IsZero() {
		p.Time = now()
	}
	if err := appendLine(s.progressFile(ideaID), p); err != nil {
		return fmt.Errorf("append input progress: %w", err)
	}
	return nil
}

// InputProgress returns an idea's input progress, the oldest first.
func (s *Store) InputProgress(ideaID string) ([]InputProgress, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.idea(ideaID); err != nil {
		return nil, err
	}
	ps, err := readLines[InputProgress](s.progressFile(ideaID))
	if err != nil {
		return nil, fmt.Errorf("read input progress: %w", err)
	}
	return ps, nil
}

func (s *Store) progressFile(id string) string {
	return filepath.Join(s.ideaDir(id), "inputs.jsonl")
}

// readLines returns the lines of JSON in the file at path, which appendLine
// wrote; none if there is no file. A line cut short by a crash is skipped.
func readLines[T any](path string) ([]T, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var vs []T
	for line := range bytes.Lines(data) {
		var v T
		if json.Unmarshal(line, &v) == nil {
			vs = append(vs, v)
		}
	}
	return vs, nil
}
