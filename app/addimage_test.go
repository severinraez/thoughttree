package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// A subagent adds image files from its working directory and the temp dir,
// but nothing outside them, nothing in a read-only directory, and nothing
// that is not an image.
func TestAddImage(t *testing.T) {
	root := t.TempDir()
	work, temp, outside := filepath.Join(root, "work"), filepath.Join(root, "tmp"), filepath.Join(root, "outside")
	readDir := filepath.Join(work, "lib")
	for _, d := range []string{work, temp, outside, readDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TMPDIR", temp)
	a, _ := newApp(t, Options{WorkDir: work, ReadDirs: []string{readDir}})
	idea, err := a.StartIdea("Doors", nil)
	if err != nil {
		t.Fatal(err)
	}
	sub := Caller{IdeaID: idea.ID, AgentID: "a", Role: store.RoleSubagent}

	png := testPNG(t)
	write := func(path string, data []byte) string {
		t.Helper()
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write(filepath.Join(work, "door.png"), png)
	write(filepath.Join(temp, "door.png"), png)
	write(filepath.Join(outside, "door.png"), png)
	write(filepath.Join(readDir, "door.png"), png)
	write(filepath.Join(work, "door.txt"), []byte("a door"))
	write(filepath.Join(work, "large.png"), append(slices.Clone(png), make([]byte, store.MaxImageSize)...))
	if err := os.Symlink(filepath.Join(outside, "door.png"), filepath.Join(work, "link.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(work, "linkdir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(work, "door.png"), filepath.Join(outside, "back.png")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(work, "pipe.png"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{
		filepath.Join(work, "door.png"),
		"door.png", // relative to the working directory
		filepath.Join(temp, "door.png"),
		filepath.Join(outside, "back.png"), // a symlink to a file inside
	} {
		url, err := a.AddImage(sub, path)
		if err != nil {
			t.Errorf("add %s: %v", path, err)
			continue
		}
		prefix := "/ideas/" + idea.ID + "/images/"
		if !strings.HasPrefix(url, prefix) || !strings.HasSuffix(url, ".png") {
			t.Errorf("add %s: URL %q", path, url)
			continue
		}
		if img, err := a.Image(idea.ID, strings.TrimPrefix(url, prefix)); err != nil || !bytes.Equal(img.Data, png) {
			t.Errorf("add %s: stored image %d bytes, %v", path, len(img.Data), err)
		}
	}

	for _, tt := range []struct {
		path, want string
		err        error
	}{
		{filepath.Join(outside, "door.png"), "outside", nil},
		{"../outside/door.png", "outside", nil},
		{filepath.Join(work, "link.png"), "outside", nil},
		{filepath.Join(work, "linkdir", "door.png"), "outside", nil},
		{filepath.Join(readDir, "door.png"), "read-only", nil},
		{filepath.Join(work, "door.txt"), "", store.ErrImageType},
		{filepath.Join(work, "large.png"), "", store.ErrImageSize},
		{filepath.Join(work, "pipe.png"), "not a regular file", nil},
		{work, "not a regular file", nil},
		{filepath.Join(work, "missing.png"), "no such file", nil},
		{"", "no path", nil},
	} {
		_, err := a.AddImage(sub, tt.path)
		switch {
		case err == nil:
			t.Errorf("add %q: no error", tt.path)
		case tt.err != nil && !errors.Is(err, tt.err):
			t.Errorf("add %q: %v, want %v", tt.path, err, tt.err)
		case tt.want != "" && !strings.Contains(err.Error(), tt.want):
			t.Errorf("add %q: %v, want an error with %q", tt.path, err, tt.want)
		}
	}

	if _, err := a.AddImage(Caller{IdeaID: idea.ID, AgentID: "c", Role: store.RoleControl}, filepath.Join(work, "door.png")); err == nil {
		t.Error("control agent added an image")
	}
}
