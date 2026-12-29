package store

import "path/filepath"

// Looks returns the IDs of the memos the user marked as "have a look", in the
// order they were marked. Like bookmarks, they are stored apart from the
// memos, so that a mark does not change a memo's version.
func (s *Store) Looks(ideaID string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.idea(ideaID); err != nil {
		return nil, err
	}
	return readMarked(s.looksFile(ideaID))
}

// SetLook sets or removes the mark "have a look" of a memo. An archived memo
// cannot get it, but can lose it. SetLook reports whether that changed
// anything.
func (s *Store) SetLook(ideaID, memoID string, on bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.canvasMemo(ideaID, memoID)
	if err != nil {
		return false, err
	}
	if on && m.Archived() {
		return false, archived(memoID)
	}
	ids, err := readMarked(s.looksFile(ideaID))
	if err != nil {
		return false, err
	}
	ids, changed := setMarked(ids, memoID, on)
	if !changed {
		return false, nil
	}
	return true, writeJSON(s.looksFile(ideaID), ids)
}

func (s *Store) looksFile(id string) string {
	return filepath.Join(s.ideaDir(id), "looks.json")
}
