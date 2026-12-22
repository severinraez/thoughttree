package web

import (
	"html/template"
	"regexp"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/severinraez/thoughttree/internal/chapter"
)

// Chapter links: a link to a heading of the same memo, [Name](#name). The
// link is shown as a chip with the heading's text, whatever its own text is, like
// the chips of memos (memoref.go). The headings and links are marked with the
// heading's slug, data-chapter and data-to-chapter, and chapter.ts and live.ts do
// the rest. They are no id attributes, as several memos on the page may have the
// same heading.

var (
	chaptersKey = parser.NewContextKey()

	// chapterSlug matches the slug of a heading.
	chapterSlug = regexp.MustCompile(`^[\p{L}\p{M}\p{N}_-]+$`)
)

// chapters are the slugs of a memo's headings. They are filled when its
// content is rendered, and then hold for its questions too.
type chapters struct {
	filled bool
	texts  map[string]string // of the headings, by slug
}

var kindChapterLink = ast.NewNodeKind("ChapterLink")

// chapterNode is a link to a chapter, in place of the link in the text.
type chapterNode struct {
	ast.BaseInline
	Slug, Name string
}

func (n *chapterNode) Kind() ast.NodeKind { return kindChapterLink }

func (n *chapterNode) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"Slug": n.Slug}, nil)
}

// chapterRenderer renders chapterNodes as chips. The › before the text comes
// from input.css.
type chapterRenderer struct{}

func (chapterRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindChapterLink, func(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			c := n.(*chapterNode)
			slug, text := template.HTMLEscapeString(c.Slug), template.HTMLEscapeString(c.Name)
			_, _ = w.WriteString(`<span class="memo-chip"><a href="#` + slug + `" data-to-chapter="` + slug + `" class="memo-ref memo-ref-chapter" title="` + text + `">` + text + `</a></span>`)
		}
		return ast.WalkSkipChildren, nil
	})
}

// chapterTransformer marks the headings, puts chapterNodes in the place of the
// links to them, and leaves only the text of links that lead nowhere. Without chapters in the parser's context
// it does nothing.
type chapterTransformer struct{}

func (chapterTransformer) Transform(doc *ast.Document, reader text.Reader, pc parser.Context) {
	cs, _ := pc.Get(chaptersKey).(*chapters)
	if cs == nil {
		return
	}
	if !cs.filled {
		cs.filled, cs.texts = true, map[string]string{}
		for _, h := range chapter.Headings(doc, reader.Source()) {
			cs.texts[h.Slug] = h.Text
			h.Node.SetAttributeString("data-chapter", []byte(h.Slug))
		}
	}
	exists := func(slug string) bool { _, ok := cs.texts[slug]; return ok }
	for _, l := range chapter.Links(doc, exists) {
		parent := l.Node.Parent()
		if l.Slug != "" {
			parent.ReplaceChild(parent, l.Node, &chapterNode{Slug: l.Slug, Name: cs.texts[l.Slug]})
			continue
		}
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
