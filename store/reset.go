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

// ArchiveAgents moves all agent records and transcripts of an idea to a new
// folder <idea>/dropped/<time>, where Agents and Transcript do not see them,
// and returns that folder.
func (s *Store) ArchiveAgents(ideaID string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.idea(ideaID); err != nil {
		return "", err
	}
	base := filepath.Join(s.ideaDir(ideaID), "dropped", now().Format("20060102T150405Z"))
	dir := base
	for i := 2; ; i++ {
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			break
		}
		dir = fmt.Sprintf("%s-%d", base, i)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("archive agents: %w", err)
	}
	for _, sub := range []string{"agents", "transcripts"} {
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
