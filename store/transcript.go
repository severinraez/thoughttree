package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// AppendTranscript adds e to the end of an agent's transcript. It sets the
// entry's Time if it is empty.
func (s *Store) AppendTranscript(ideaID, agentID string, e TranscriptEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkAgent(ideaID, agentID); err != nil {
		return err
	}
	return appendTranscript(s.transcriptFile(ideaID, agentID), e)
}

func appendTranscript(path string, e TranscriptEntry) error {
	if e.Time.IsZero() {
		e.Time = now()
	}
	if err := appendLine(path, e); err != nil {
		return fmt.Errorf("append transcript: %w", err)
	}
	return nil
}

// Transcript returns the entries of an agent's transcript from offset on, in
// order, and the offset to continue from. Offset 0 is the start; other
// offsets come from an earlier call. An agent that has done nothing yet has
// no entries.
func (s *Store) Transcript(ideaID, agentID string, offset int64) (entries []TranscriptEntry, next int64, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := s.checkAgent(ideaID, agentID); err != nil {
		return nil, 0, err
	}
	return readTranscript(s.transcriptFile(ideaID, agentID), offset)
}

func readTranscript(path string, offset int64) (entries []TranscriptEntry, next int64, err error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("read transcript: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.NewSectionReader(f, offset, 1<<62))
	if err != nil {
		return nil, 0, fmt.Errorf("read transcript: %w", err)
	}
	for {
		line, rest, ok := bytes.Cut(data, []byte{'\n'})
		if !ok {
			return entries, offset, nil
		}
		offset += int64(len(line)) + 1
		data = rest
		var e TranscriptEntry
		if json.Unmarshal(line, &e) == nil { // skip a line cut short by a crash
			entries = append(entries, e)
		}
	}
}

// checkAgent returns an error wrapping ErrNotFound if the agent does not
// exist. The caller holds s.mu.
func (s *Store) checkAgent(ideaID, agentID string) error {
	if !validID(ideaID) {
		return invalidID("idea", ideaID)
	}
	if !validID(agentID) {
		return invalidID("agent", agentID)
	}
	if _, err := os.Stat(s.agentFile(ideaID, agentID)); err != nil {
		return notFound("agent", agentID, err)
	}
	return nil
}
