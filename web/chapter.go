package web

import (
	"html/template"
	"regexp"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"

	"github.com/severinraez/thoughttree/internal/chapter"
)

// Chapter links: a link to a heading of the same memo, [Name](#name). The
// headings and links are marked with the heading's slug, data-chapter and
// data-to-chapter, and chapter.ts and live.ts do the rest. They are no id
// attributes, as several memos on the page may have the same heading.

var (
	chaptersKey = parser.NewContextKey()

	// chapterSlug matches the slug of a heading.
	chapterSlug = regexp.MustCompile(`^[\p{L}\p{M}\p{N}_-]+$`)
)

// chapters are the slugs of a memo's headings. They are filled when its
// content is rendered, and then hold for its questions too.
type chapters struct {
	filled bool
	slugs  map[string]bool
}

// chapterTransformer marks the headings and the links to them, and leaves only
// the text of links that lead nowhere. Without chapters in the parser's context
// it does nothing.
type chapterTransformer struct{}

func (chapterTransformer) Transform(doc *ast.Document, reader text.Reader, pc parser.Context) {
	cs, _ := pc.Get(chaptersKey).(*chapters)
	if cs == nil {
		return
	}
	if !cs.filled {
		cs.filled, cs.slugs = true, map[string]bool{}
		for _, h := range chapter.Headings(doc, reader.Source()) {
			cs.slugs[h.Slug] = true
			h.Node.SetAttributeString("data-chapter", []byte(h.Slug))
		}
	}
	for _, l := range chapter.Links(doc, func(slug string) bool { return cs.slugs[slug] }) {
		if l.Slug != "" {
			l.Node.SetAttributeString("data-to-chapter", []byte(l.Slug))
			continue
		}
		parent := l.Node.Parent()
		for c := l.Node.FirstChild(); c != nil; c = l.Node.FirstChild() {
			parent.InsertBefore(parent, l.Node, c)
		}
		parent.RemoveChild(parent, l.Node)
	}
}

// renderMemo renders a memo's content and its questions, with references to
// the memos in refs as chips and links to the content's chapters.
func renderMemo(content, questions string, refs memoRefs) (c, q template.HTML) {
	cs := &chapters{}
	part := func(src string) template.HTML {
		ctx := parser.NewContext()
		ctx.Set(refsKey, refs)
		ctx.Set(chaptersKey, cs)
		return render(src, parser.WithContext(ctx))
	}
	c = part(content)
	cs.filled = true // also if there is no content
	return c, part(questions)
}
