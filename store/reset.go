package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// SetResetting marks whether the idea's agents are being reset.
func (s *Store) SetResetting(ideaID string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idea, err := s.idea(ideaID)
	if err != nil {
		return err
	}
	if idea.Resetting == on {
		return nil
	}
	idea.Resetting = on
	return writeJSON(s.ideaFile(ideaID), idea)
}

// ArchiveAgents moves all agent records, helpers and transcripts of an idea to a new
// folder <idea>/dropped/<time>, where Agents and Transcript do not see them,
// and returns that folder.
func (s *Store) ArchiveAgents(ideaID string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.idea(ideaID); err != nil {
		return "", err
	}
	dir, err := s.newDroppedDir(ideaID)
	if err != nil {
		return "", fmt.Errorf("archive agents: %w", err)
	}
	for _, sub := range []string{"agents", "transcripts", "helpers"} {
		err := os.Rename(filepath.Join(s.ideaDir(ideaID), sub), filepath.Join(dir, sub))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return dir, fmt.Errorf("archive agents: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Join(s.ideaDir(ideaID), "agents"), 0o755); err != nil {
		return dir, fmt.Errorf("archive agents: %w", err)
	}
	return dir, nil
}

// PruneAgents moves the records, helpers and transcripts of some of an idea's agents
// to a new folder <idea>/dropped/<time>, laid out like the one of
// ArchiveAgents, and returns that folder. An agent without a transcript is
// fine; one without a record is an error, and those after it stay.
func (s *Store) PruneAgents(ideaID string, agentIDs []string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.idea(ideaID); err != nil {
		return "", err
	}
	for _, id := range agentIDs {
		if !validID(id) {
			return "", invalidID("agent", id)
		}
	}
	dir, err := s.newDroppedDir(ideaID)
	if err != nil {
		return "", fmt.Errorf("prune agents: %w", err)
	}
	for _, sub := range []string{"agents", "transcripts", "helpers"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return dir, fmt.Errorf("prune agents: %w", err)
		}
	}
	for _, id := range agentIDs {
		rec := s.agentFile(ideaID, id)
		if err := os.Rename(rec, filepath.Join(dir, "agents", filepath.Base(rec))); err != nil {
			return dir, fmt.Errorf("prune agent %s: %w", id, err)
		}
		tr := s.transcriptFile(ideaID, id)
		err := os.Rename(tr, filepath.Join(dir, "transcripts", filepath.Base(tr)))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return dir, fmt.Errorf("prune agent %s: %w", id, err)
		}
		err = os.Rename(s.helpersDir(ideaID, id), filepath.Join(dir, "helpers", id))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return dir, fmt.Errorf("prune agent %s: %w", id, err)
		}
	}
	return dir, nil
}

// newDroppedDir makes a new folder <idea>/dropped/<time> and returns it. The
// caller holds s.mu.
func (s *Store) newDroppedDir(ideaID string) (string, error) {
	base := filepath.Join(s.ideaDir(ideaID), "dropped", now().Format("20060102T150405Z"))
	dir := base
	for i := 2; ; i++ {
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			break
		}
		dir = fmt.Sprintf("%s-%d", base, i)
	}
	return dir, os.MkdirAll(dir, 0o755)
}

// NotePrunedAgents notes in the idea that the user pruned these agents, to
// tell the control agent later.
func (s *Store) NotePrunedAgents(ideaID string, pruned []PrunedAgent) error {
	if len(pruned) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idea, err := s.idea(ideaID)
	if err != nil {
		return err
	}
	idea.PrunedAgents = append(idea.PrunedAgents, pruned...)
	return writeJSON(s.ideaFile(ideaID), idea)
}

// TakePrunedAgents returns the agents noted by NotePrunedAgents and forgets
// them.
func (s *Store) TakePrunedAgents(ideaID string) ([]PrunedAgent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idea, err := s.idea(ideaID)
	if err != nil || len(idea.PrunedAgents) == 0 {
		return nil, err
	}
	pruned := idea.PrunedAgents
	idea.PrunedAgents = nil
	return pruned, writeJSON(s.ideaFile(ideaID), idea)
}
