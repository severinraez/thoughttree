package store

import (
	"fmt"
	"io"
	"os"
	"path"
	"strings"
)

// MaxFileSize is how many bytes a file may have.
const MaxFileSize = 20 << 20

// maxFileName is how many characters of a file's own name are kept.
const maxFileName = 100

// Attachment is a file that the user sends with a message.
type Attachment struct {
	// Name is the file's own name. It is empty for an image to show in the
	// text, which is stored as one.
	Name string
	Data []byte
}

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
	if err := checkFile(ideaID, name); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, err := os.ReadFile(s.attachedFile(ideaID, name))
	if err != nil {
		return nil, notFound("file", name, err)
	}
	return data, nil
}

// DeleteFile deletes the file of the idea that AddFile stored under name, for
// good. With tell, it notes that in the idea, to tell the control agent later.
func (s *Store) DeleteFile(ideaID, name string, tell bool) error {
	if err := checkFile(ideaID, name); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idea, err := s.idea(ideaID)
	if err != nil {
		return err
	}
	if err := os.Remove(s.attachedFile(ideaID, name)); err != nil {
		return notFound("file", name, err)
	}
	if !tell {
		return nil
	}
	idea.DeletedFiles = append(idea.DeletedFiles, name)
	return writeJSON(s.ideaFile(ideaID), idea)
}

// TakeDeletedFiles returns the names of the files noted by DeleteFile and
// forgets them.
func (s *Store) TakeDeletedFiles(ideaID string) ([]string, error) {
	var deleted []string
	_, err := s.changeIdea(ideaID, func(idea *Idea) bool {
		deleted, idea.DeletedFiles = idea.DeletedFiles, nil
		return len(deleted) > 0
	})
	return deleted, err
}

// FileInfo is what can be told of a file without reading all of it.
type FileInfo struct {
	Size  int64
	Start []byte // its first 512 bytes, which http.DetectContentType goes by
}

// FileInfo returns the size and the start of the file that File returns.
func (s *Store) FileInfo(ideaID, name string) (FileInfo, error) {
	if err := checkFile(ideaID, name); err != nil {
		return FileInfo{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	f, err := os.Open(s.attachedFile(ideaID, name))
	if err != nil {
		return FileInfo{}, notFound("file", name, err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return FileInfo{}, err
	}
	start, err := io.ReadAll(io.LimitReader(f, 512))
	if err != nil {
		return FileInfo{}, err
	}
	return FileInfo{Size: st.Size(), Start: start}, nil
}

// checkFile returns an error unless the idea's ID is valid and the name is of
// the form AddFile makes, so that none leads out of the files folder.
func checkFile(ideaID, name string) error {
	if !validID(ideaID) {
		return invalidID("idea", ideaID)
	}
	id, rest, _ := strings.Cut(name, "-")
	if !validID(id) || rest == "" || len(rest) > maxFileName || strings.ContainsFunc(rest, func(r rune) bool { return !fileNameChar(r) }) {
		return invalidID("file", name)
	}
	return nil
}
