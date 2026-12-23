package store

import (
	"errors"
	"io/fs"
	"path/filepath"
)

// Drawn is what the browser told about an idea's canvas when its layout was
// last reset. The server cannot know it, but needs it to place new memos.
type Drawn struct {
	// Columns is how many columns of cards fitted into the window; 0 if it is
	// not known.
	Columns int `json:"columns,omitempty"`
	// Cards has the cards that were not resized, by memo ID.
	Cards map[string]DrawnCard `json:"cards,omitempty"`
}

// DrawnCard is how high a memo's card was.
type DrawnCard struct {
	Height int `json:"height"`
	// ContentVersion is the memo's ContentVersion then. If the memo has a later
	// one, its card may have another height by now.
	ContentVersion int `json:"content_version,omitempty"`
}

// Drawn returns what SetDrawn stored last for an idea; it is empty if nothing
// was. Like the layout, it is stored apart from the memos.
func (s *Store) Drawn(ideaID string) (Drawn, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.idea(ideaID); err != nil {
		return Drawn{}, err
	}
	var d Drawn
	if err := readJSON(s.drawnFile(ideaID), &d); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Drawn{}, err
	}
	return d, nil
}

// SetDrawn replaces what is stored about how an idea's canvas is drawn.
func (s *Store) SetDrawn(ideaID string, d Drawn) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.idea(ideaID); err != nil {
		return err
	}
	return writeJSON(s.drawnFile(ideaID), d)
}

func (s *Store) drawnFile(id string) string {
	return filepath.Join(s.ideaDir(id), "drawn.json")
}
