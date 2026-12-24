package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Instructions are what an agent's session is told besides its messages: the
// app's addition to its system prompt, what the user adds to that for
// subagents, and the app's tools. claude keeps those the session started with.
type Instructions struct {
	Prompt string    `json:"prompt"`
	User   string    `json:"user,omitempty"`
	Tools  []ToolDoc `json:"tools,omitempty"` // by name
}

// ToolDoc is a tool as an agent sees it. Input is its JSON schema.
type ToolDoc struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Input       json.RawMessage `json:"input,omitempty"`
}

// ID returns the ID under which SaveInstructions stores in: a fingerprint of
// what is in it.
func (in Instructions) ID() string {
	b, err := json.Marshal(in)
	if err != nil {
		panic(err) // only a tool whose schema is not JSON
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// SaveInstructions stores in with an idea, for its agents' records to refer
// to, and returns its ID. The same instructions are stored once.
func (s *Store) SaveInstructions(ideaID string, in Instructions) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.idea(ideaID); err != nil {
		return "", err
	}
	id := in.ID()
	path := s.instructionsFile(ideaID, id)
	if _, err := os.Stat(path); err == nil {
		return id, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("save instructions: %w", err)
	}
	if err := writeJSON(path, in); err != nil {
		return "", fmt.Errorf("save instructions: %w", err)
	}
	return id, nil
}

// Instructions returns the instructions stored under id.
func (s *Store) Instructions(ideaID, id string) (Instructions, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, err := hex.DecodeString(id); err != nil || id == "" || !validID(ideaID) {
		return Instructions{}, fmt.Errorf("instructions %q: %w", id, ErrNotFound)
	}
	var in Instructions
	err := readJSON(s.instructionsFile(ideaID, id), &in)
	if errors.Is(err, fs.ErrNotExist) {
		err = ErrNotFound
	}
	if err != nil {
		return Instructions{}, fmt.Errorf("instructions %s: %w", id, err)
	}
	return in, nil
}

func (s *Store) instructionsFile(ideaID, id string) string {
	return filepath.Join(s.ideaDir(ideaID), "instructions", id+".json")
}
