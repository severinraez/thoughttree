package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"
)

// UserMemo is a memo that the user writes for themselves. Agents are neither
// shown nor told of it. So it is a type of its own, stored apart from the
// memos: what reads Memos, as everything for agents does, can't come across
// one. Content is Markdown.
//
// Version counts the changes of the title and the content: the store refuses a
// change based on an older version. Links are the memos of either sort that it
// links to. They are stored here only, as the other memo is an agent's to read;
// of two linked user memos, one has the link.
type UserMemo struct {
	ID         string    `json:"id"`
	Version    int       `json:"version"`
	Title      string    `json:"title"`
	Content    string    `json:"content"`
	Links      []string  `json:"links,omitempty"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
	ArchivedAt time.Time `json:"archived_at,omitzero"`
}

// NoTitle is what a user memo without a title is called.
const NoTitle = "Untitled"

// canvasMemo returns the user memo as one of the memos on the canvas, without
// its links.
func (u UserMemo) canvasMemo() Memo {
	m := Memo{
		ID: u.ID, User: true, Version: u.Version, ContentVersion: u.Version, Title: u.Title, Content: u.Content,
		Created: u.Created, Updated: u.Updated, ArchivedAt: u.ArchivedAt,
	}
	if m.Title == "" {
		m.Title = NoTitle
	}
	if m.Archived() {
		m.ArchivedBy = ArchivedByUser
	}
	return m
}

// CanvasMemos returns all memos on an idea's canvas, oldest first: those of
// Memos and the user memos, which have User set. The links of user memos are on
// both memos. This is for the web UI and the layout. Nothing that reaches an
// agent may use it.
func (s *Store) CanvasMemos(ideaID string) ([]Memo, error) {
	memos, err := s.Memos(ideaID)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	users, err := s.userMemos(ideaID)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		memos = append(memos, u.canvasMemo())
	}
	at := make(map[string]int, len(memos))
	for i, m := range memos {
		at[m.ID] = i
	}
	for _, u := range users {
		for _, id := range u.Links {
			i, ok := at[id]
			if !ok {
				continue
			}
			a, b := &memos[at[u.ID]], &memos[i]
			archived := a.Archived() || b.Archived()
			a.Links = append(a.Links, Link{ID: b.ID, Archived: archived})
			b.Links = append(b.Links, Link{ID: a.ID, Archived: archived})
		}
	}
	sortOldestFirst(memos, func(m Memo) (time.Time, string) { return m.Created, m.ID })
	return memos, nil
}

// UserMemo returns one user memo of an idea.
func (s *Store) UserMemo(ideaID, memoID string) (UserMemo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.userMemo(ideaID, memoID)
}

// CreateUserMemo adds an empty user memo to an idea.
func (s *Store) CreateUserMemo(ideaID string) (UserMemo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.idea(ideaID); err != nil {
		return UserMemo{}, err
	}
	id, err := s.unusedMemoID(ideaID)
	if err != nil {
		return UserMemo{}, err
	}
	u := UserMemo{ID: id, Version: 1, Created: now()}
	u.Updated = u.Created
	return u, writeJSON(s.userMemoFile(ideaID, id), u)
}

// SaveUserMemo changes the title and the content of a user memo. If version is
// no longer its version, it changes nothing and returns an error wrapping
// ErrConflict.
func (s *Store) SaveUserMemo(ideaID, memoID string, version int, title, content string) (UserMemo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, err := s.userMemo(ideaID, memoID)
	if err != nil {
		return UserMemo{}, err
	}
	if !u.ArchivedAt.IsZero() {
		return UserMemo{}, archived(memoID)
	}
	if version != u.Version {
		return UserMemo{}, fmt.Errorf("user memo %s is at version %d, not %d: %w", memoID, u.Version, version, ErrConflict)
	}
	if u.Title == title && u.Content == content {
		return u, nil
	}
	u.Title, u.Content = title, content
	u.Version++
	u.Updated = now()
	return u, writeJSON(s.userMemoFile(ideaID, memoID), u)
}

// SetUserMemoArchived archives a user memo or restores it. It reports whether
// that changed anything.
func (s *Store) SetUserMemoArchived(ideaID, memoID string, on bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, err := s.userMemo(ideaID, memoID)
	if err != nil {
		return false, err
	}
	if on == !u.ArchivedAt.IsZero() {
		return false, nil
	}
	u.ArchivedAt = time.Time{}
	if on {
		u.ArchivedAt = now()
	}
	return true, writeJSON(s.userMemoFile(ideaID, memoID), u)
}

// LinkUserMemo links memos a and b (on) or removes their link, if at least one
// of them is a user memo. The other one does not change, whatever it is. It
// reports whether anything changed. If neither is a user memo, the error
// wraps ErrNotFound.
func (s *Store) LinkUserMemo(ideaID, a, b string, on bool) (bool, error) {
	if a == b {
		return false, fmt.Errorf("link memo %s to itself", a)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var users []UserMemo
	for _, id := range []string{a, b} {
		m, err := s.canvasMemo(ideaID, id)
		if err != nil {
			return false, err
		}
		if m.Archived() {
			return false, archived(id)
		}
		if m.User {
			u, err := s.userMemo(ideaID, id)
			if err != nil {
				return false, err
			}
			users = append(users, u)
		}
	}
	if len(users) == 0 {
		return false, fmt.Errorf("a user memo among %s and %s: %w", a, b, ErrNotFound)
	}
	other := func(u UserMemo) string {
		if u.ID == a {
			return b
		}
		return a
	}
	if on {
		if slices.ContainsFunc(users, func(u UserMemo) bool { return slices.Contains(u.Links, other(u)) }) {
			return false, nil
		}
		u := users[0]
		u.Links = append(u.Links, other(u))
		return true, writeJSON(s.userMemoFile(ideaID, u.ID), u)
	}
	changed := false
	for _, u := range users {
		i := slices.Index(u.Links, other(u))
		if i < 0 {
			continue
		}
		u.Links = slices.Delete(u.Links, i, i+1)
		if err := writeJSON(s.userMemoFile(ideaID, u.ID), u); err != nil {
			return changed, err
		}
		changed = true
	}
	return changed, nil
}

// canvasMemo reads a memo of either sort, without the links of user memos. It
// is for what the user does with cards. The caller holds s.mu.
func (s *Store) canvasMemo(ideaID, memoID string) (Memo, error) {
	m, err := s.memo(ideaID, memoID)
	if !errors.Is(err, ErrNotFound) {
		return m, err
	}
	u, userErr := s.userMemo(ideaID, memoID)
	if errors.Is(userErr, ErrNotFound) {
		return Memo{}, err
	}
	return u.canvasMemo(), userErr
}

// userMemo reads a user memo. The caller holds s.mu.
func (s *Store) userMemo(ideaID, memoID string) (UserMemo, error) {
	if _, err := s.idea(ideaID); err != nil {
		return UserMemo{}, err
	}
	if !validID(memoID) {
		return UserMemo{}, invalidID("user memo", memoID)
	}
	var u UserMemo
	if err := readJSON(s.userMemoFile(ideaID, memoID), &u); err != nil {
		return UserMemo{}, notFound("user memo", memoID, err)
	}
	return u, nil
}

// userMemos reads an idea's user memos, in no order. The caller holds s.mu.
func (s *Store) userMemos(ideaID string) ([]UserMemo, error) {
	return readAll[UserMemo](filepath.Join(s.ideaDir(ideaID), "user-memos"))
}

// unusedMemoID returns an ID that no memo of the idea has, of either sort: they
// share the layout and the user's marks.
func (s *Store) unusedMemoID(ideaID string) (string, error) {
	for {
		id, err := s.unusedID(func(id string) string { return s.memoFile(ideaID, id) })
		if err != nil {
			return "", err
		}
		if _, err := s.userMemo(ideaID, id); errors.Is(err, ErrNotFound) {
			return id, nil
		} else if err != nil {
			return "", err
		}
	}
}

func (s *Store) userMemoFile(ideaID, id string) string {
	return filepath.Join(s.ideaDir(ideaID), "user-memos", id+".json")
}
