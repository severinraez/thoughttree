package web

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// Links to source code: a link to an absolute path, with a line and a column
// or without, [app/title.go:12](/home/me/shop/app/title.go:12:6), opens the
// file in the Zed editor. Only the page has the editor's URL, so that texts
// don't depend on the editor.

// appPath matches the paths that are pages and files of the app itself, and
// addresses without a scheme, //host/path. Links to them stay as they are.
var appPath = regexp.MustCompile(`^/($|/|[?#]|(ideas|static|mcp)([/?#]|$))`)

// sourceTransformer makes links to absolute paths open the file in Zed.
type sourceTransformer struct{}

func (sourceTransformer) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if l, ok := n.(*ast.Link); ok && entering {
			if to, ok := editorURL(string(l.Destination)); ok {
				l.Destination = []byte(to)
			}
		}
		return ast.WalkContinue, nil
	})
}

// editorURL returns the URL that opens the file at path in Zed. The path may
// be percent-encoded or not. It returns false if path is not an absolute path
// or belongs to the app.
func editorURL(path string) (string, bool) {
	if !strings.HasPrefix(path, "/") || appPath.MatchString(path) {
		return "", false
	}
	if p, err := url.PathUnescape(path); err == nil {
		path = p
	}
	return (&url.URL{Scheme: "zed", Host: "file", Path: path}).String(), true
}
