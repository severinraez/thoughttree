package store

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ErrHighlight is returned for a highlight without text.
var ErrHighlight = errors.New("a highlight needs a text")

// Highlight is a passage that the user highlighted in a memo's text. It is
// kept as the words the browser shows, with some of the text around them, so
// that the browser finds it again after the memo has changed; see marker.ts.
type Highlight struct {
	ID     string    `json:"id"`
	Text   string    `json:"text"`
	Before string    `json:"before,omitempty"` // the text right before it
	After  string    `json:"after,omitempty"`  // the text right after it
	Start  int       `json:"start"`            // where it began when it was made, in characters without spaces, as JavaScript counts them
	Time   time.Time `json:"time"`
}

// Highlights holds the user's highlights by memo ID, in the order they were
// made. Like the bookmarks, they are stored apart from the memos, so that they
// do not change a memo's version and agents don't get them with it.
type Highlights map[string][]Highlight

// Highlights returns the highlights in an idea's memos. An archived memo keeps
// its highlights, for when it is restored.
func (s *Store) Highlights(ideaID string) (Highlights, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.idea(ideaID); err != nil {
		return nil, err
	}
	return s.highlights(ideaID)
}

// ChangeHighlights removes the highlights with the given IDs from a memo that
// is not archived, and adds add unless it is nil. It does both at once, as a
// highlight that overlaps others takes their place. It sets the ID and Time of
// the new one, and ignores IDs that the memo has no highlight with. It
// reports whether anything changed.
func (s *Store) ChangeHighlights(ideaID, memoID string, add *Highlight, remove []string) (bool, error) {
	if add != nil && strings.TrimSpace(add.Text) == "" {
		return false, ErrHighlight
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.canvasMemo(ideaID, memoID)
	if err != nil {
		return false, err
	}
	if m.Archived() {
		return false, archived(memoID)
	}
	all, err := s.highlights(ideaID)
	if err != nil {
		return false, err
	}
	before := len(all[memoID])
	hs := slices.DeleteFunc(all[memoID], func(h Highlight) bool { return slices.Contains(remove, h.ID) })
	if add == nil && len(hs) == before {
		return false, nil
	}
	if add != nil {
		h := *add
		if h.ID, err = newID(); err != nil {
			return false, err
		}
		h.Time = now()
		hs = append(hs, h)
	}
	if len(hs) == 0 {
		delete(all, memoID)
	} else {
		all[memoID] = hs
	}
	return true, writeJSON(s.highlightsFile(ideaID), all)
}

// highlights reads an idea's highlights; without a file there are none. The
// caller holds s.mu.
func (s *Store) highlights(ideaID string) (Highlights, error) {
	hs := Highlights{}
	if err := readJSON(s.highlightsFile(ideaID), &hs); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return hs, nil
}

func (s *Store) highlightsFile(id string) string {
	return filepath.Join(s.ideaDir(id), "highlights.json")
}
