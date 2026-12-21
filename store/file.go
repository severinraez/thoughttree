package store

import (
	"fmt"
	"os"
	"path"
	"strings"
)

// MaxFileSize is how many bytes a file may have.
const MaxFileSize = 20 << 20

// maxFileName is how many characters of a file's own name are kept.
const maxFileName = 100

// ErrFileSize is returned for a file of more than MaxFileSize bytes.
var ErrFileSize = fmt.Errorf("file larger than %d MB", MaxFileSize>>20)

// CleanFileName returns the last part of name with everything but ASCII
// letters, digits, ".", "-" and "_" replaced by "_", as AddFile stores it: the
// name ends up in URLs, in Markdown and in commands that agents run. A long
// name loses its middle, so that it keeps its extension.
func CleanFileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if fileNameChar(r) {
			return r
		}
		return '_'
	}, path.Base(name))
	if len(name) > maxFileName {
		name = name[:maxFileName-20] + name[len(name)-20:]
	}
	return name
}

func fileNameChar(r rune) bool {
	return 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || r == '.' || r == '-' || r == '_'
}

// AddFile stores a file of the idea, of any type, and returns the name it is
// stored under: a random ID, "-" and the file's cleaned name.
func (s *Store) AddFile(ideaID, name string, data []byte) (stored string, err error) {
	if len(data) > MaxFileSize {
		return "", ErrFileSize
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.idea(ideaID); err != nil {
		return "", err
	}
	name = CleanFileName(name)
	id, err := s.unusedID(func(id string) string { return s.attachedFile(ideaID, id+"-"+name) })
	if err != nil {
		return "", err
	}
	stored = id + "-" + name
	return stored, writeFile(s.attachedFile(ideaID, stored), data)
}

// File returns the contents of the file of the idea that AddFile stored under
// name.
func (s *Store) File(ideaID, name string) ([]byte, error) {
	if !validID(ideaID) {
		return nil, invalidID("idea", ideaID)
	}
	// Only names of the form AddFile makes get through, so none leads out of
	// the files folder.
	id, rest, _ := strings.Cut(name, "-")
	if !validID(id) || rest == "" || len(rest) > maxFileName || strings.ContainsFunc(rest, func(r rune) bool { return !fileNameChar(r) }) {
		return nil, invalidID("file", name)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, err := os.ReadFile(s.attachedFile(ideaID, name))
	if err != nil {
		return nil, notFound("file", name, err)
	}
	return data, nil
}
