package store

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
)

// Bookmarks returns the IDs of the memos the user bookmarked, in the order
// they were bookmarked. Like the layout, they are stored apart from the memos,
// so that a bookmark does not change a memo's version. An archived memo keeps
// its bookmark, for when it is restored.
func (s *Store) Bookmarks(ideaID string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.idea(ideaID); err != nil {
		return nil, err
	}
	return s.bookmarks(ideaID)
}

// SetBookmark sets or removes the bookmark of a memo that is not archived. It
// reports whether that changed anything.
func (s *Store) SetBookmark(ideaID, memoID string, on bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.canvasMemo(ideaID, memoID)
	if err != nil {
		return false, err
	}
	if m.Archived() {
		return false, archived(memoID)
	}
	ids, err := s.bookmarks(ideaID)
	if err != nil {
		return false, err
	}
	ids, changed := setMarked(ids, memoID, on)
	if !changed {
		return false, nil
	}
	return true, writeJSON(s.bookmarksFile(ideaID), ids)
}

// bookmarks reads an idea's bookmarks; without a file there are none. The
// caller holds s.mu.
func (s *Store) bookmarks(ideaID string) ([]string, error) {
	return readMarked(s.bookmarksFile(ideaID))
}

// readMarked reads a list of the memos the user marked; without a file it is
// empty.
func readMarked(file string) ([]string, error) {
	var ids []string
	if err := readJSON(file, &ids); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return ids, nil
}

// setMarked adds memoID at the end of ids or removes it. It reports whether
// that changed anything.
func setMarked(ids []string, memoID string, on bool) ([]string, bool) {
	i := slices.Index(ids, memoID)
	switch {
	case on == (i >= 0):
		return ids, false
	case on:
		return append(ids, memoID), true
	default:
		return slices.Delete(ids, i, i+1), true
	}
}

func (s *Store) bookmarksFile(id string) string {
	return filepath.Join(s.ideaDir(id), "bookmarks.json")
}
