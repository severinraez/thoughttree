package runners

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// PathArg is the placeholder in a FileLinkTransform that stands for the path.
const PathArg = "{path}"

// DefaultFileLinkTransform opens files on this machine in the Zed editor.
const DefaultFileLinkTransform FileLinkTransform = "zed://file" + PathArg

// A FileLinkTransform makes the URL that opens a file from the file's path,
// such as "zed://ssh/dev@vm{path}". The path starts with a slash and may end in
// a line and a column, as in /src/a.go:12:6.
type FileLinkTransform string

// URL returns the URL that opens the file at path, which is percent-encoded.
func (t FileLinkTransform) URL(path string) string {
	return strings.Replace(string(t), PathArg, path, 1)
}

var (
	urlScheme = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*):`)
	// scriptSchemes are those of URLs that can run a script in the app's page.
	scriptSchemes = []string{"javascript", "data", "vbscript", "blob"}
)

// check returns what is wrong with t, if anything.
func (t FileLinkTransform) check() error {
	if n := strings.Count(string(t), PathArg); n != 1 {
		return fmt.Errorf("fileLinkTransform %q has %s %d times; it must have it once, in the place of the file's path", t, PathArg, n)
	}
	if strings.ContainsFunc(string(t), func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return fmt.Errorf("fileLinkTransform %q has spaces or control characters", t)
	}
	m := urlScheme.FindStringSubmatch(string(t))
	if m == nil {
		return fmt.Errorf("fileLinkTransform %q must start with a scheme, such as zed:", t)
	}
	if slices.Contains(scriptSchemes, strings.ToLower(m[1])) {
		return errors.New("fileLinkTransform must not be a " + m[1] + ": URL, which could run a script in the app's page")
	}
	return nil
}
