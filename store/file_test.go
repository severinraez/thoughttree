package store

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestFiles(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "House")
	for _, data := range []string{"", "line 1\nline 2\n", "\x00\xff"} {
		name, err := s.AddFile(idea.ID, "/tmp/test run.log", []byte(data))
		if err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(`^[0-9a-f]{8}-test_run\.log$`).MatchString(name) {
			t.Errorf("stored as %q", name)
		}
		if got, err := s.File(idea.ID, name); err != nil || string(got) != data {
			t.Errorf("file %s = %q, %v; want %q", name, got, err, data)
		}
		if got, err := s.FileInfo(idea.ID, name); err != nil || got.Size != int64(len(data)) || string(got.Start) != data {
			t.Errorf("info of %s = %+v, %v; want that of %q", name, got, err, data)
		}
	}
	if _, err := s.AddFile(idea.ID, "big", make([]byte, MaxFileSize+1)); !errors.Is(err, ErrFileSize) {
		t.Errorf("too large: %v", err)
	}
	if _, err := s.AddFile("00000000", "a.log", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing idea: %v", err)
	}
}

func TestCleanFileName(t *testing.T) {
	for _, tt := range []struct{ name, want string }{
		{"test.log", "test.log"},
		{"/a/b/test.log", "test.log"},
		{"$(rm -rf x)`'\".log", "__rm_-rf_x____.log"},
		{"Grüße](x).txt", "Gr__e__x_.txt"},
		{"a\nb", "a_b"},
		{"", "."},
		{"..", ".."},
		{strings.Repeat("a", 200) + ".log", strings.Repeat("a", 96) + ".log"},
	} {
		if got := CleanFileName(tt.name); got != tt.want {
			t.Errorf("CleanFileName(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
}

// No name reaches a file that AddFile did not store for the idea.
func TestFileNotFound(t *testing.T) {
	s := openTest(t)
	idea, other := mustIdea(t, s, "House"), mustIdea(t, s, "Other")
	name, err := s.AddFile(idea.ID, "a.log", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.ideaDir(idea.ID), "files", "own.log"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, at := range [][2]string{
		{idea.ID, ""}, {idea.ID, "own.log"}, {idea.ID, "00000000-a.log"}, {idea.ID, name[:8]}, {idea.ID, name[:9]},
		{idea.ID, "../idea.json"}, {idea.ID, name[:9] + "/../../idea.json"}, {idea.ID, name + "/"}, {idea.ID, "/etc/passwd"},
		{other.ID, name}, {"..", name}, {"00000000", name},
	} {
		if _, err := s.File(at[0], at[1]); !errors.Is(err, ErrNotFound) {
			t.Errorf("file %q of idea %q: %v, want ErrNotFound", at[1], at[0], err)
		}
		if _, err := s.FileInfo(at[0], at[1]); !errors.Is(err, ErrNotFound) {
			t.Errorf("info of file %q of idea %q: %v, want ErrNotFound", at[1], at[0], err)
		}
	}
}
