package web

import (
	"html/template"
	"regexp"
	"sync"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/severinraez/thoughttree/internal/chapter"
)

// Chapter links: a link to a heading of the same memo, [Name](#name), or of another
// one, [Name](#a0c2e903/name), which memoref.go shows. The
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
	memo   string // its ID
	filled bool
	texts  map[string]string // of the headings, by slug
}

var kindChapterLink = ast.NewNodeKind("ChapterLink")

// chapterNode is a link to a chapter, in place of the link in the text.
type chapterNode struct {
	ast.BaseInline
	Memo, Slug, Name string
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
			_, _ = w.WriteString(chapterLink(c.Memo, c.Slug, c.Name, ""))
		}
		return ast.WalkSkipChildren, nil
	})
}

// chapterLink returns the chip of a chapter; attrs are further attributes of
// its link.
func chapterLink(memo, slug, name, attrs string) string {
	memo, slug, name = template.HTMLEscapeString(memo), template.HTMLEscapeString(slug), template.HTMLEscapeString(name)
	return `<span class="memo-chip"><a href="#` + memo + `/` + slug + `" ` + attrs + `data-to-chapter="` + slug + `" class="memo-ref memo-ref-chapter" title="` + name + `">` + name + `</a></span>`
}

// chapterChip returns the chip of the chapter that l names, without the
// memo's title, as l stands in the memo or below the memo's chip.
func chapterChip(l replyLine) template.HTML {
	ref := l.Memo
	name, ok := ref.chapters.name(ref.Chapter)
	if !ok || ref.Archived { // an archived memo has no card to go to
		return ""
	}
	attrs := ""
	if l.Jump {
		attrs = `data-jump="` + template.HTMLEscapeString(ref.ID) + `" `
	}
	return template.HTML(chapterLink(ref.ID, ref.Chapter, name, attrs))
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
	for _, l := range chapter.Links(doc) {
		if l.Slug == "" || l.Memo != "" && l.Memo != cs.memo {
			continue // to a memo: refTransformer
		}
		if name, ok := cs.texts[l.Slug]; ok {
			l.Node.Parent().ReplaceChild(l.Node.Parent(), l.Node, &chapterNode{Memo: cs.memo, Slug: l.Slug, Name: name})
		} else {
			unlink(l.Node)
		}
	}
}

// unlink leaves only the text of a link.
func unlink(l *ast.Link) {
	parent := l.Parent()
	for c := l.FirstChild(); c != nil; c = l.FirstChild() {
		parent.InsertBefore(parent, l, c)
	}
	parent.RemoveChild(parent, l)
}

// memoChapters are the headings of a memo that other texts may link to. They
// are looked for when the first link asks.
type memoChapters struct {
	content string
	once    sync.Once
	texts   map[string]string // by slug
}

// name returns the text of the heading with the slug, if there is one.
func (c *memoChapters) name(slug string) (string, bool) {
	if c == nil {
		return "", false
	}
	c.once.Do(func() {
		c.texts = map[string]string{}
		for _, h := range chapter.Of(c.content) {
			c.texts[h.Slug] = h.Text
		}
	})
	name, ok := c.texts[slug]
	return name, ok
}

// renderMemo renders the content of the memo with the ID and each of its questions,
// with references to the memos in refs as chips and links to the content's
// chapters. files are the chips of the files that they link to, each once, with a button
// that deletes the file.
func renderMemo(id, content string, questions []string, refs textRefs) (c template.HTML, qs, files []template.HTML) {
	var linked []*fileNode
	cs := &chapters{memo: id}
	part := func(src string) template.HTML {
		ctx := parser.NewContext()
		ctx.Set(refsKey, refs.memos)
		ctx.Set(filesKey, refs.files)
		ctx.Set(linkedKey, &linked)
		ctx.Set(chaptersKey, cs)
		return render(src, refs.fileLinks, parser.WithContext(ctx))
	}
	c = part(content)
	cs.filled = true // also if there is no content
	for _, q := range questions {
		qs = append(qs, part(q))
	}
	for _, f := range linked {
		files = append(files, fileChipDelete(f.URL, f.Name, f.Info))
	}
	return c, qs, files
}
