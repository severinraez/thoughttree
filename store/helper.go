package store

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// StatusStopped is the status of a helper that the user stopped, or that
// ended with its agent's turn. Otherwise a helper is StatusRunning,
// StatusFinished or StatusFailed.
const StatusStopped = "stopped"

// HelperRecord is the entry for a helper of an agent: one of claude's own
// subagents, which runs inside the agent's session. ID is claude's.
//
// Changes are the memos it changed, one entry for each, the latest change
// last. Unlike those of an agent, they are kept.
type HelperRecord struct {
	ID        string       `json:"id"`
	AgentID   string       `json:"agent_id"`
	ToolID    string       `json:"tool_id"` // the call in the transcript that started it
	Task      string       `json:"task"`
	Type      string       `json:"type,omitempty"` // for example "general-purpose"
	Status    string       `json:"status"`
	UsedModel string       `json:"used_model,omitempty"`
	Context   int          `json:"context"`    // in tokens, at its latest API call
	ToolCalls int          `json:"tool_calls"` // how many it made
	Changes   []MemoChange `json:"changes,omitempty"`
	Created   time.Time    `json:"created"`
	Ended     time.Time    `json:"ended,omitzero"`
}

// SaveHelper writes rec, creating or replacing the record. Its agent must
// exist. SaveHelper sets rec.Created if it is empty, and returns the stored
// record.
func (s *Store) SaveHelper(ideaID string, rec HelperRecord) (HelperRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkHelper(ideaID, rec.AgentID, rec.ID); err != nil {
		return HelperRecord{}, err
	}
	if rec.Created.IsZero() {
		rec.Created = now()
	}
	path := s.helperFile(ideaID, rec.AgentID, rec.ID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return HelperRecord{}, fmt.Errorf("save helper: %w", err)
	}
	if err := writeJSON(path, rec); err != nil {
		return HelperRecord{}, fmt.Errorf("save helper: %w", err)
	}
	return rec, nil
}

// Helpers returns the helpers of an agent, the oldest first.
func (s *Store) Helpers(ideaID, agentID string) ([]HelperRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.checkAgent(ideaID, agentID); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(s.helpersDir(ideaID, agentID))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read helpers: %w", err)
	}
	var recs []HelperRecord
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !validHelperID.MatchString(id) {
			continue
		}
		var rec HelperRecord
		if err := readJSON(s.helperFile(ideaID, agentID, id), &rec); err != nil {
			return nil, fmt.Errorf("read helper %s: %w", id, err)
		}
		recs = append(recs, rec)
	}
	slices.SortFunc(recs, func(a, b HelperRecord) int {
		return cmp.Or(a.Created.Compare(b.Created), cmp.Compare(a.ID, b.ID))
	})
	return recs, nil
}

// AppendHelperTranscript is AppendTranscript for a helper of the agent.
func (s *Store) AppendHelperTranscript(ideaID, agentID, helperID string, e TranscriptEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkHelper(ideaID, agentID, helperID); err != nil {
		return err
	}
	return appendTranscript(s.helperTranscriptFile(ideaID, agentID, helperID), e)
}

// HelperTranscript is Transcript for a helper of the agent.
func (s *Store) HelperTranscript(ideaID, agentID, helperID string, offset int64) (entries []TranscriptEntry, next int64, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.checkHelper(ideaID, agentID, helperID); err != nil {
		return nil, 0, err
	}
	return readTranscript(s.helperTranscriptFile(ideaID, agentID, helperID), offset)
}

// validHelperID matches the IDs claude gives helpers, and keeps them from
// leading out of the folder. The caller of a file function checks them.
var validHelperID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)

// checkHelper returns an error wrapping ErrNotFound if the agent does not
// exist or the helper's ID is not valid. The caller holds s.mu.
func (s *Store) checkHelper(ideaID, agentID, helperID string) error {
	if err := s.checkAgent(ideaID, agentID); err != nil {
		return err
	}
	if !validHelperID.MatchString(helperID) {
		return invalidID("helper", helperID)
	}
	return nil
}

func (s *Store) helpersDir(ideaID, agentID string) string {
	return filepath.Join(s.ideaDir(ideaID), "helpers", agentID)
}
func (s *Store) helperFile(ideaID, agentID, id string) string {
	return filepath.Join(s.helpersDir(ideaID, agentID), id+".json")
}
func (s *Store) helperTranscriptFile(ideaID, agentID, id string) string {
	return filepath.Join(s.helpersDir(ideaID, agentID), id+".jsonl")
}
