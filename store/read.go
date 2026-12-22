package store

import (
	"fmt"
	"path/filepath"
	"slices"
	"time"
)

// MemoRead says that an agent opened a memo, and when it first did. The reads
// of an idea are kept apart from its activities, which are what the user is
// shown as news. Like those, they are never removed, also not by a reset of
// the agents.
type MemoRead struct {
	Time    time.Time `json:"time"`
	MemoID  string    `json:"memo_id"`
	AgentID string    `json:"agent_id"`
	Helper  string    `json:"helper,omitempty"` // the ID of the agent's helper that opened it, if it was one
}

// AddRead records r, unless the same agent or helper opened the memo before.
// It sets r's Time if it is empty, and reports whether r was added.
func (s *Store) AddRead(ideaID string, r MemoRead) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.idea(ideaID); err != nil {
		return false, err
	}
	rs, err := readLines[MemoRead](s.readsFile(ideaID))
	if err != nil {
		return false, fmt.Errorf("add read: %w", err)
	}
	if slices.ContainsFunc(rs, func(old MemoRead) bool {
		return old.MemoID == r.MemoID && old.AgentID == r.AgentID && old.Helper == r.Helper
	}) {
		return false, nil
	}
	if r.Time.IsZero() {
		r.Time = now()
	}
	if err := appendLine(s.readsFile(ideaID), r); err != nil {
		return false, fmt.Errorf("add read: %w", err)
	}
	return true, nil
}

// Reads returns which agents opened which of the idea's memos, the oldest
// first. An idea from before reads were recorded has none.
func (s *Store) Reads(ideaID string) ([]MemoRead, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.idea(ideaID); err != nil {
		return nil, err
	}
	rs, err := readLines[MemoRead](s.readsFile(ideaID))
	if err != nil {
		return nil, fmt.Errorf("read reads: %w", err)
	}
	return rs, nil
}

func (s *Store) readsFile(id string) string {
	return filepath.Join(s.ideaDir(id), "reads.jsonl")
}
