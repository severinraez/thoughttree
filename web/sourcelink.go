package web

import (
	"html"
	"html/template"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"

	"github.com/severinraez/thoughttree/runners"
)

// Links to source code: a link to an absolute path, with a line and a column
// or without, [app/title.go:12](/home/me/shop/app/title.go:12:6), opens the
// file where the fileLinkTransform of runners.json says, by default in an
// editor on this machine. Only the page has that URL, so that texts don't
// depend on the editor. In a memo, the user can choose to open its links on a
// runner instead; filelink.ts then puts the runner's transform in place.

// appPath matches the paths that are pages and files of the app itself, and
// addresses without a scheme, //host/path. Links to them stay as they are.
var appPath = regexp.MustCompile(`^/($|/|[?#]|(ideas|static|mcp)([/?#]|$))`)

// filePathAttr holds the path of a link to source code, percent-encoded.
const filePathAttr = "data-file-path"

// sourceTransformer marks links to absolute paths with filePathAttr.
type sourceTransformer struct{}

func (sourceTransformer) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if l, ok := n.(*ast.Link); ok && entering {
			if path, ok := filePath(string(l.Destination)); ok {
				l.Destination = []byte(path)
				l.SetAttributeString(filePathAttr, []byte(path))
			}
		}
		return ast.WalkContinue, nil
	})
}

// filePath returns the path of the file that a link leads to, percent-encoded;
// in the link it may be encoded or not. It returns false if the link is not to
// an absolute path, or to one of the app.
func filePath(link string) (string, bool) {
	if !strings.HasPrefix(link, "/") || appPath.MatchString(link) {
		return "", false
	}
	if p, err := url.PathUnescape(link); err == nil {
		link = p
	}
	return (&url.URL{Path: link}).EscapedPath(), true
}

// fileLink matches the start of a link that sourceTransformer marked, in
// sanitized HTML. No other text can look like it: there, < is escaped.
var fileLink = regexp.MustCompile(`<a href="[^"]*"((?: title="[^"]*")? ` + filePathAttr + `="([^"]*)")`)

// openFileLinks gives the links to source code in sanitized HTML the URLs that
// t makes of their paths. The sanitizer would not know the URLs, which are the
// user's own; what a text says can only become the path in them.
func openFileLinks(s string, t runners.FileLinkTransform) string {
	if t == "" {
		t = runners.DefaultFileLinkTransform
	}
	return fileLink.ReplaceAllStringFunc(s, func(a string) string {
		m := fileLink.FindStringSubmatch(a)
		return `<a href="` + template.HTMLEscapeString(t.URL(html.UnescapeString(m[2]))) + `"` + m[1]
	})
}

// filePlace is a place where the user can open the files that a memo links to.
type filePlace struct {
	Runner    string // empty for this machine
	Color     runners.Color
	Transform runners.FileLinkTransform
}

// Label names the place in the menu.
func (p filePlace) Label() string {
	if p.Runner == "" {
		return "this machine"
	}
	return p.Runner
}

// filePlaces returns this machine and those of the allowed runners that have
// a fileLinkTransform; nil if there are none, so nothing to choose.
func filePlaces(cfg *runners.Config, allowed []string) []filePlace {
	host, _ := cfg.Get(runners.HostName) // it always exists
	places := []filePlace{{Color: host.Color, Transform: cfg.FileLinkTransform}}
	for _, r := range cfg.Runners() {
		if r.FileLinkTransform != "" && slices.Contains(allowed, r.Name) {
			places = append(places, filePlace{Runner: r.Name, Color: r.Color, Transform: r.FileLinkTransform})
		}
	}
	if len(places) == 1 {
		return nil
	}
	return places
}
