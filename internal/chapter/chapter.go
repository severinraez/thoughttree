// Package chapter finds the chapters of a memo, which are its headings, and
// the links to them: [Which base to use](#which-base-to-use) in the same memo,
// [Which base to use](#a0c2e903/which-base-to-use) in another one.
package chapter

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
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

// target splits what a link can have after the #: a memo's ID, a heading's
// slug, or both with a slash between them.
var target = regexp.MustCompile(`^([0-9a-f]{8})(?:/(.*))?$`)

// Link is a link within the idea.
type Link struct {
	Node *ast.Link
	Memo string // ID of the memo it leads to; empty for the one it is in
	Slug string // of the heading it leads to; empty for the whole memo
}

// Links returns the links in doc to a memo, a chapter of one, or a chapter
// of the same memo, whether they exist or not.
func Links(doc ast.Node) []Link {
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
		if m := target.FindStringSubmatch(to); m != nil {
			ls = append(ls, Link{Node: l, Memo: m[1], Slug: m[2]})
		} else {
			ls = append(ls, Link{Node: l, Slug: to})
		}
		return ast.WalkSkipChildren, nil
	})
	return ls
}

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

func parse(src string) ast.Node { return markdown.Parser().Parse(text.NewReader([]byte(src))) }

// Of returns the headings of a memo's content.
func Of(content string) []Heading { return Headings(parse(content), []byte(content)) }

// Find returns the slug of the heading that an agent names: by its text, with
// or without markup, or by its slug.
func Find(headings []Heading, name string) (string, bool) {
	name = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(name), "#"))
	for _, h := range headings { // the slug first: it tells headings with the same text apart
		if h.Slug == name {
			return h.Slug, true
		}
	}
	named := Of("# " + name)
	for _, h := range headings {
		if strings.EqualFold(h.Text, name) || len(named) > 0 && h.Slug == named[0].Slug {
			return h.Slug, true
		}
	}
	return "", false
}

// Check returns a message for the agent that wrote a memo if links in its
// content or questions lead nowhere, or else "". contentOf returns the
// content of another memo of the idea and whether there is one with the ID.
func Check(content string, questions []string, contentOf func(id string) (string, bool)) string {
	slugs := map[string][]string{"": slugsOf(content)} // by memo; "" is this one
	var broken, headings []string
	listed := map[string]bool{}
	links := Links(parse(content))
	for _, q := range questions {
		links = append(links, Links(parse(q))...)
	}
	for _, l := range links {
		to := string(l.Node.Destination)
		if _, ok := slugs[l.Memo]; !ok {
			c, ok := contentOf(l.Memo)
			if !ok {
				broken = append(broken, to+" (there is no memo "+l.Memo+")")
				continue
			}
			slugs[l.Memo] = slugsOf(c)
		}
		if l.Slug == "" && l.Memo != "" || slices.Contains(slugs[l.Memo], l.Slug) {
			continue
		}
		broken = append(broken, to)
		if listed[l.Memo] {
			continue
		}
		listed[l.Memo] = true
		whose, prefix := "this memo", "#"
		if l.Memo != "" {
			whose, prefix = "memo "+l.Memo, "#"+l.Memo+"/"
		}
		if len(slugs[l.Memo]) == 0 {
			headings = append(headings, whose+" has no headings")
		} else {
			headings = append(headings, "the headings of "+whose+" are "+prefix+strings.Join(slugs[l.Memo], ", "+prefix))
		}
	}
	if len(broken) == 0 {
		return ""
	}
	msg := "The memo was saved, but these links lead to no heading: " + strings.Join(broken, ", ") + ". Fix them with edit_memo."
	if len(headings) > 0 {
		msg += " For your links: " + strings.Join(headings, "; ") + "."
	}
	return msg
}

func slugsOf(content string) []string {
	var slugs []string
	for _, h := range Of(content) {
		slugs = append(slugs, h.Slug)
	}
	return slugs
}
