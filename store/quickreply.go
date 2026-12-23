package store

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
)

// DefaultQuickReplies are the quick replies until the user changes them.
var DefaultQuickReplies = []string{"Merge into main and archive this"}

// QuickReplies returns the texts the user can send on a memo with a click, in
// the order to offer them. They are the same for all ideas.
func (s *Store) QuickReplies() ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.quickReplies()
}

// SetQuickReplies stores the quick replies as given; none is a choice too, and
// does not bring back the default. It reports whether they changed.
func (s *Store) SetQuickReplies(replies []string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.quickReplies()
	if err != nil {
		return false, err
	}
	if slices.Equal(old, replies) {
		return false, nil
	}
	if replies == nil {
		replies = []string{} // written as [], not null
	}
	return true, writeJSON(s.quickRepliesFile(), replies)
}

// quickReplies reads the quick replies. The caller holds s.mu.
func (s *Store) quickReplies() ([]string, error) {
	var replies []string
	err := readJSON(s.quickRepliesFile(), &replies)
	if errors.Is(err, fs.ErrNotExist) {
		return slices.Clone(DefaultQuickReplies), nil
	}
	return replies, err
}

func (s *Store) quickRepliesFile() string {
	return filepath.Join(s.dir, "quick-replies.json")
}
