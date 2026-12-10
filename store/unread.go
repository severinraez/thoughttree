package store

import (
	"errors"
	"io/fs"
	"path/filepath"
	"time"
)

// Unread holds the changes by agents that the user has not seen yet, by memo
// ID. Like the layout, it is stored apart from the memos, so that seeing one
// does not change its version.
type Unread map[string]Change

// Change is the latest unseen change of a memo.
type Change struct {
	New     bool      `json:"new,omitempty"` // the user has not seen the memo at all
	Version int       `json:"version"`       // of the memo after the change
	Time    time.Time `json:"time"`
}

// Unread returns the unseen changes of an idea's memos. Memos from before
// there was such a record count as seen.
func (s *Store) Unread(ideaID string) (Unread, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.idea(ideaID); err != nil {
		return nil, err
	}
	return s.unread(ideaID)
}

// MarkUnread records that m, which the store returned, was created or changed
// and the user has not seen it. A memo that is new stays so until it is seen.
func (s *Store) MarkUnread(ideaID string, m Memo, isNew bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.memo(ideaID, m.ID); err != nil {
		return err
	}
	u, err := s.unread(ideaID)
	if err != nil {
		return err
	}
	u[m.ID] = Change{New: isNew || u[m.ID].New, Version: m.Version, Time: m.Updated}
	return writeJSON(s.unreadFile(ideaID), u)
}

// MarkSeen records that the user has seen a memo at the given version. A later
// change stays unseen. It reports whether that changed anything.
func (s *Store) MarkSeen(ideaID, memoID string, version int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.memo(ideaID, memoID); err != nil {
		return false, err
	}
	u, err := s.unread(ideaID)
	if err != nil {
		return false, err
	}
	if c, ok := u[memoID]; !ok || c.Version > version {
		return false, nil
	}
	delete(u, memoID)
	return true, writeJSON(s.unreadFile(ideaID), u)
}

// unread reads an idea's unseen changes; without a file there are none. The
// caller holds s.mu.
func (s *Store) unread(ideaID string) (Unread, error) {
	u := Unread{}
	if err := readJSON(s.unreadFile(ideaID), &u); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return u, nil
}

func (s *Store) unreadFile(id string) string { return filepath.Join(s.ideaDir(id), "unread.json") }
