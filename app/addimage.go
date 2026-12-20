package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/severinraez/thoughttree/store"
)

// AddImage stores an image file of a subagent with the caller's idea and
// returns the image's URL, for a Markdown reference in a memo.
//
// The app reads the file on the agent's behalf, so it reads only what the
// agent's sandbox lets it write anyway: files in the working directory or
// the temp dir, but not in the read-only directories (ReadDirs), even where
// they lie inside one of those. A relative path is taken from the working
// directory, where the agent runs. The check goes by the file that was
// opened, so symlinks and renames cannot lead it elsewhere.
func (a *App) AddImage(c Caller, path string) (string, error) {
	if c.Role != store.RoleSubagent {
		return "", errors.New("only subagents may add images")
	}
	data, err := a.readImageFile(path)
	if err != nil {
		return "", err
	}
	name, err := a.st.AddImage(c.IdeaID, data)
	if err != nil {
		return "", err
	}
	return imageURL(c.IdeaID, name), nil
}

// readImageFile reads an image file for AddImage.
func (a *App) readImageFile(path string) ([]byte, error) {
	if path == "" {
		return nil, errors.New("no path given")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(a.opts.WorkDir, path)
	}
	// O_NONBLOCK, so that a named pipe cannot make the open wait.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	real, err := openedPath(f)
	if err != nil {
		return nil, err
	}
	if err := a.mayReadImage(real); err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	if fi.Size() > store.MaxImageSize {
		return nil, fmt.Errorf("%s: %w", path, store.ErrImageSize)
	}
	data, err := io.ReadAll(io.LimitReader(f, store.MaxImageSize+1))
	if err != nil {
		return nil, err
	}
	if err := store.CheckImage(data); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return data, nil
}

// openedPath returns the path of the file f, with all symlinks resolved. On
// Linux it asks the kernel which file was opened, so the file cannot be
// swapped between the check and the open.
func openedPath(f *os.File) (string, error) {
	if p, err := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", f.Fd())); err == nil && filepath.IsAbs(p) {
		return p, nil
	}
	abs, err := filepath.Abs(f.Name())
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// mayReadImage returns an error unless AddImage may read the file at real,
// a path without symlinks.
func (a *App) mayReadImage(real string) error {
	work, temp := resolved(a.opts.WorkDir), resolved(os.TempDir())
	for _, d := range a.opts.ReadDirs {
		if within(resolved(d), real) {
			return fmt.Errorf("%s is in a read-only directory: add_image reads only files you could write, so copy it into your working directory (%s) or the temp dir (%s) first", real, work, temp)
		}
	}
	if within(work, real) || within(temp, real) {
		return nil
	}
	return fmt.Errorf("%s is outside the directories add_image reads: save the image in your working directory (%s) or the temp dir (%s)", real, work, temp)
}

// resolved returns dir as an absolute path without symlinks, or "" if it
// cannot be resolved.
func resolved(dir string) string {
	if dir == "" {
		return ""
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r
	}
	return ""
}

// within reports whether path lies inside dir. Both are absolute and
// without symlinks; an empty dir contains nothing.
func within(dir, path string) bool {
	if dir == "" {
		return false
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
