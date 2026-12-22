package store

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ErrCLIKeyName is returned for a key for CLI sessions without a name.
var ErrCLIKeyName = errors.New("a key for CLI sessions needs a name")

// CLIKey is a key for CLI sessions of the user. Only its hash is stored, so
// the user sees the key once, when it is made.
type CLIKey struct {
	ID      string    `json:"id"`
	Hash    string    `json:"hash"`           // SHA-256 of the key, in hex
	Name    string    `json:"name,omitempty"` // the user's name for it
	Created time.Time `json:"created"`
	Dir     string    `json:"dir,omitempty"` // where the session ran that connected with it last
}

// CLISession is a Claude CLI session that the user started, for example in
// their IDE, and that is connected to the idea's MCP server, or was. The app
// knows it only by its connection: if that is lost, the session comes back
// as another one.
type CLISession struct {
	ID       string    `json:"id"`
	IdeaID   string    `json:"idea_id"`
	KeyID    string    `json:"key_id"`             // the CLIKey it connected with
	Dir      string    `json:"dir,omitempty"`      // where it runs; empty if it did not say
	Name     string    `json:"name,omitempty"`     // the user's name for it
	KeyName  string    `json:"key_name,omitempty"` // the name of its key, kept here for when that is revoked
	Client   string    `json:"client,omitempty"`   // the program and its version
	Created  time.Time `json:"created"`            // when it connected
	LastUsed time.Time `json:"last_used"`          // its latest tool call, or when it connected
	Ended    time.Time `json:"ended,omitzero"`     // when its connection ended; zero while connected
}

// Connected reports whether the session's connection is open.
func (c CLISession) Connected() bool { return c.Ended.IsZero() }

// DisplayName returns the user's name for the session, or else that of its
// key.
func (c CLISession) DisplayName() string {
	if c.Name != "" {
		return c.Name
	}
	return c.KeyName
}

// AddCLIKey adds a key with the given name and hash to the idea.
func (s *Store) AddCLIKey(ideaID, name, hash string) (CLIKey, error) {
	if name == "" {
		return CLIKey{}, ErrCLIKeyName
	}
	id, err := newID()
	if err != nil {
		return CLIKey{}, err
	}
	k := CLIKey{ID: id, Name: name, Hash: hash, Created: now()}
	return k, s.updateIdea(ideaID, func(idea *Idea) error {
		idea.CLIKeys = append(idea.CLIKeys, k)
		return nil
	})
}

// SetCLIKeyDir notes the directory of the session that used a key last.
func (s *Store) SetCLIKeyDir(ideaID, keyID, dir string) error {
	return s.updateCLIKey(ideaID, keyID, func(k *CLIKey) { k.Dir = dir })
}

// RenameCLIKey gives a key another name.
func (s *Store) RenameCLIKey(ideaID, keyID, name string) error {
	if name == "" {
		return ErrCLIKeyName
	}
	return s.updateCLIKey(ideaID, keyID, func(k *CLIKey) { k.Name = name })
}

func (s *Store) updateCLIKey(ideaID, keyID string, change func(*CLIKey)) error {
	return s.updateIdea(ideaID, func(idea *Idea) error {
		i := slices.IndexFunc(idea.CLIKeys, func(k CLIKey) bool { return k.ID == keyID })
		if i < 0 {
			return fmt.Errorf("CLI key %s: %w", keyID, ErrNotFound)
		}
		change(&idea.CLIKeys[i])
		return nil
	})
}

// RemoveCLIKey removes a key from the idea.
func (s *Store) RemoveCLIKey(ideaID, keyID string) error {
	return s.updateIdea(ideaID, func(idea *Idea) error {
		n := len(idea.CLIKeys)
		idea.CLIKeys = slices.DeleteFunc(idea.CLIKeys, func(k CLIKey) bool { return k.ID == keyID })
		if len(idea.CLIKeys) == n {
			return fmt.Errorf("CLI key %s: %w", keyID, ErrNotFound)
		}
		return nil
	})
}

// SetCLIToldAt notes the time of the latest change by a CLI session that a
// control agent was told about.
func (s *Store) SetCLIToldAt(ideaID string, t time.Time) error {
	return s.updateIdea(ideaID, func(idea *Idea) error {
		idea.CLIToldAt = t
		return nil
	})
}

// updateIdea changes an idea's record. If change fails, nothing is stored.
func (s *Store) updateIdea(ideaID string, change func(*Idea) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idea, err := s.idea(ideaID)
	if err != nil {
		return err
	}
	if err := change(&idea); err != nil {
		return err
	}
	return writeJSON(s.ideaFile(ideaID), idea)
}

// SaveCLISession writes c, creating or replacing the record. It sets c.ID and
// the times if they are empty, and returns the stored record.
func (s *Store) SaveCLISession(c CLISession) (CLISession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.idea(c.IdeaID); err != nil {
		return CLISession{}, err
	}
	if c.ID == "" {
		id, err := newID()
		if err != nil {
			return CLISession{}, err
		}
		c.ID = id
	} else if !validID(c.ID) {
		return CLISession{}, invalidID("CLI session", c.ID)
	}
	if c.Created.IsZero() {
		c.Created = now()
	}
	if c.LastUsed.IsZero() {
		c.LastUsed = c.Created
	}
	if err := writeJSON(s.cliFile(c.IdeaID, c.ID), c); err != nil {
		return CLISession{}, fmt.Errorf("save CLI session: %w", err)
	}
	return c, nil
}

// CLISessions returns the CLI sessions of an idea, the oldest first.
func (s *Store) CLISessions(ideaID string) ([]CLISession, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := s.idea(ideaID); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(s.cliDir(ideaID))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read CLI sessions: %w", err)
	}
	var cs []CLISession
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !validID(id) {
			continue
		}
		var c CLISession
		if err := readJSON(s.cliFile(ideaID, id), &c); err != nil {
			return nil, fmt.Errorf("read CLI session %s: %w", id, err)
		}
		cs = append(cs, c)
	}
	slices.SortFunc(cs, func(a, b CLISession) int {
		return cmp.Or(a.Created.Compare(b.Created), cmp.Compare(a.ID, b.ID))
	})
	return cs, nil
}

// RemoveCLISession deletes the record of a CLI session. What it did stays in
// the idea's activities and reads.
func (s *Store) RemoveCLISession(ideaID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !validID(ideaID) {
		return invalidID("idea", ideaID)
	}
	if !validID(id) {
		return invalidID("CLI session", id)
	}
	if err := os.Remove(s.cliFile(ideaID, id)); err != nil {
		return notFound("CLI session", id, err)
	}
	return nil
}

func (s *Store) cliDir(ideaID string) string { return filepath.Join(s.ideaDir(ideaID), "cli") }
func (s *Store) cliFile(ideaID, id string) string {
	return filepath.Join(s.cliDir(ideaID), id+".json")
}
