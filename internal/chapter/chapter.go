// Package chapter finds the chapters of a memo, which are its headings, and
// the links to them: [Which base to use](#which-base-to-use).
package chapter

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Heading is a heading of a memo.
type Heading struct {
	Node *ast.Heading
	Text string // without markup
	Slug string // what a link to it has after the #
}

// Headings returns the headings in doc, parsed from source, in order. Their
// slugs are as on GitHub: a second heading with the same text gets -1 at the
// end, a third one -2.
func Headings(doc ast.Node, source []byte) []Heading {
	var hs []Heading
	used := map[string]bool{}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		h, ok := n.(*ast.Heading)
		if !ok || !entering {
			return ast.WalkContinue, nil
		}
		t := plain(h, source)
		if base := slug(t); base != "" {
			s := base
			for i := 1; used[s]; i++ {
				s = fmt.Sprintf("%s-%d", base, i)
			}
			used[s] = true
			hs = append(hs, Heading{Node: h, Text: t, Slug: s})
		}
		return ast.WalkSkipChildren, nil
	})
	return hs
}

// plain returns the text in n without markup.
func plain(n ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Text:
			v := n.Segment.Value(source)
			if _, code := n.Parent().(*ast.CodeSpan); !code {
				v = util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(v)))
			}
			b.Write(v)
			if n.SoftLineBreak() || n.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(n.Value)
		case *ast.AutoLink:
			b.Write(n.Label(source))
		case *ast.Image:
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(b.String())
}

// slug returns the text in lower case, with hyphens for spaces and without
// punctuation.
func slug(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == ' ' || r == '\t':
			return '-'
		case r == '-' || r == '_' || unicode.In(r, unicode.L, unicode.M, unicode.N):
			return unicode.ToLower(r)
		}
		return -1
	}, text)
}

// memoID matches what may be a memo's ID, which a link can have after the #
// too.
var memoID = regexp.MustCompile(`^[0-9a-f]{8}$`)

// Link is a link to a chapter.
type Link struct {
	Node *ast.Link
	Slug string // of the heading it leads to; empty if there is none
}

// Links returns the links in doc to a chapter, whether it exists or not.
// exists tells which slugs do.
func Links(doc ast.Node, exists func(slug string) bool) []Link {
	var ls []Link
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		l, ok := n.(*ast.Link)
		if !ok || !entering {
			return ast.WalkContinue, nil
		}
		to, ok := strings.CutPrefix(string(l.Destination), "#")
		if !ok {
			return ast.WalkSkipChildren, nil
		}
		if s, err := url.PathUnescape(to); err == nil {
			to = s
		}
		to = strings.ToLower(to)
		switch {
		case exists(to):
			ls = append(ls, Link{Node: l, Slug: to})
		case !memoID.MatchString(to):
			ls = append(ls, Link{Node: l})
		}
		return ast.WalkSkipChildren, nil
	})
	return ls
}

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

// Check returns a message for the agent that wrote a memo if links in its
// content or questions lead to no chapter of the content, or else "".
func Check(content, questions string) string {
	source := []byte(content)
	doc := markdown.Parser().Parse(text.NewReader(source))
	slugs := map[string]bool{}
	var known []string
	for _, h := range Headings(doc, source) {
		slugs[h.Slug] = true
		known = append(known, "#"+h.Slug)
	}
	exists := func(s string) bool { return slugs[s] }

	links := Links(doc, exists)
	if questions != "" {
		links = append(links, Links(markdown.Parser().Parse(text.NewReader([]byte(questions))), exists)...)
	}
	var broken []string
	for _, l := range links {
		if l.Slug == "" {
			broken = append(broken, string(l.Node.Destination))
		}
	}
	if len(broken) == 0 {
		return ""
	}
	msg := "The memo was saved, but these links lead to no heading in its content, so the user sees them as plain text: " + strings.Join(broken, ", ") + ". "
	if len(known) == 0 {
		return msg + "The content has no headings. Fix it with edit_memo."
	}
	return msg + "Fix them with edit_memo. The headings are: " + strings.Join(known, ", ")
}
