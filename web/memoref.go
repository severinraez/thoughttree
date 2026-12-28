package web

import (
	"bytes"
	"html/template"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/severinraez/thoughttree/internal/chapter"
	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// Memo references: where a memo of the idea is named by its ID in Markdown,
// in text, as the whole of a code span or as the target of a link, [text](#ID),
// renderMarkdownRefs shows a chip with the start of the memo's title, which
// jumps to the memo. A link to a chapter of the memo, [text](#ID/heading), gets
// a chip with the heading too, or if there is none, that of the memo.
// Only IDs of memos in the idea count, so that other hex strings, such as
// commit hashes, stay text.

// refTitleLen is how many characters of a memo's title a chip shows.
const refTitleLen = 40

// memoRefs are the memos that a text may refer to, by ID.
type memoRefs map[string]memoRef

// textRefs is what a text may refer to that is shown as chips: the idea's
// memos, and files (filechip.go). It also has what makes the URLs of links to
// source code (sourcelink.go).
type textRefs struct {
	memos     memoRefs
	files     fileInfo                  // nil leaves links to files as they are
	fileLinks runners.FileLinkTransform // empty means the default
}

// refsOf returns the memos as memoRefs, archived ones included.
func refsOf(memos []store.Memo) memoRefs {
	refs := make(memoRefs, len(memos))
	for _, m := range memos {
		ref := refTo(m)
		ref.chapters = &memoChapters{content: m.Content}
		refs[m.ID] = ref
	}
	return refs
}

// refTo returns the memoRef that names m.
func refTo(m store.Memo) memoRef {
	return memoRef{ID: m.ID, Title: m.DisplayTitle(), Archived: m.Archived(), Kind: m.Kind}
}

var (
	refsKey = parser.NewContextKey()

	// refID matches what may be a memo ID: 8 lowercase hex characters. Whether
	// it stands alone is checked against the characters around it.
	refID = regexp.MustCompile(`[0-9a-f]{8}`)

	kindMemoRef = ast.NewNodeKind("MemoRef")
)

// refNode is a reference to a memo, in place of its ID.
type refNode struct {
	ast.BaseInline
	Ref memoRef
}

func (n *refNode) Kind() ast.NodeKind { return kindMemoRef }

func (n *refNode) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"ID": n.Ref.ID}, nil)
}

// refTransformer replaces memo IDs in the parsed text by refNodes. The memos
// are in the parser's context; without them it does nothing.
type refTransformer struct{}

func (refTransformer) Transform(doc *ast.Document, reader text.Reader, pc parser.Context) {
	refs, _ := pc.Get(refsKey).(memoRefs)
	if len(refs) == 0 {
		return
	}
	for _, l := range chapter.Links(doc) {
		if l.Memo == "" {
			continue
		}
		ref, ok := refs[l.Memo]
		if !ok {
			unlink(l.Node)
			continue
		}
		if _, ok := ref.chapters.name(l.Slug); ok {
			ref.Chapter = l.Slug
		}
		l.Node.Parent().ReplaceChild(l.Node.Parent(), l.Node, &refNode{Ref: ref})
	}
	source := reader.Source()
	var texts []*ast.Text
	var codes []*ast.CodeSpan
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Link, *ast.AutoLink, *ast.Image, *ast.RawHTML:
			return ast.WalkSkipChildren, nil
		case *ast.CodeSpan:
			codes = append(codes, n)
			return ast.WalkSkipChildren, nil
		case *ast.Text:
			if !n.IsRaw() {
				texts = append(texts, n)
			}
		}
		return ast.WalkContinue, nil
	})

	for _, c := range codes {
		var id []byte
		for t := c.FirstChild(); t != nil; t = t.NextSibling() {
			if t, ok := t.(*ast.Text); ok {
				id = append(id, t.Segment.Value(source)...)
			}
		}
		if ref, ok := refs[string(bytes.TrimSpace(id))]; ok {
			c.Parent().ReplaceChild(c.Parent(), c, &refNode{Ref: ref})
		}
	}
	for _, t := range texts {
		splitRefs(t, source, refs)
	}
}

// splitRefs splits text node t around the memo IDs in it.
func splitRefs(t *ast.Text, source []byte, refs memoRefs) {
	seg := t.Segment
	value := seg.Value(source)
	parent := t.Parent()
	var pieces []ast.Node
	from := 0 // where the text not yet in pieces starts, in value
	for _, m := range refID.FindAllIndex(value, -1) {
		start, stop := seg.Start+m[0], seg.Start+m[1]
		if wordByte(source, start-1) || wordByte(source, stop) {
			continue
		}
		ref, ok := refs[string(value[m[0]:m[1]])]
		if !ok {
			continue
		}
		if m[0] > from {
			pieces = append(pieces, ast.NewTextSegment(text.NewSegment(seg.Start+from, start)))
		}
		pieces = append(pieces, &refNode{Ref: ref})
		from = m[1]
	}
	if len(pieces) == 0 {
		return
	}
	// The rest keeps the text's line break, empty if the ID ends the line.
	rest := ast.NewTextSegment(text.NewSegment(seg.Start+from, seg.Stop))
	rest.SetSoftLineBreak(t.SoftLineBreak())
	rest.SetHardLineBreak(t.HardLineBreak())
	pieces = append(pieces, rest)
	for _, p := range pieces {
		parent.InsertBefore(parent, t, p)
	}
	parent.RemoveChild(parent, t)
}

// wordByte reports whether source has a letter, digit or underscore at i,
// which would make a hex string there part of a longer word.
func wordByte(source []byte, i int) bool {
	if i < 0 || i >= len(source) {
		return false
	}
	b := source[i]
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= utf8.RuneSelf
}

// refRenderer renders refNodes as chips (memoChip).
type refRenderer struct{}

func (refRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindMemoRef, func(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			_, _ = w.WriteString(string(memoChip(n.(*refNode).Ref)))
		}
		return ast.WalkSkipChildren, nil
	})
}

// memoChip returns the chip that links to a memo. It is the only one: texts
// have it for memo IDs, and the templates wherever they link to a memo. A
// click shows the memo on the canvas, or if it is archived, in the archive
// sidebar; the button at its right end copies the memo's ID (live.ts).
func memoChip(ref memoRef) template.HTML {
	id, title := template.HTMLEscapeString(ref.ID), template.HTMLEscapeString(memoChipTitle(ref))
	class, to, mark := "memo-ref", id, ""
	if ref.Chapter != "" {
		slug := template.HTMLEscapeString(ref.Chapter)
		class, to, mark = "memo-ref memo-ref-both", id+"/"+slug, `" data-to-chapter="`+slug
	}
	open := `<a href="#` + to + `" data-jump="` + id + mark + `" class="` + class + `" title="` + title + `">`
	if ref.Archived {
		open = `<a href="#archive" data-archived-ref="` + id + `" class="` + strings.Replace(class, "memo-ref", "memo-ref memo-ref-archived", 1) + `" title="` + title + `">`
	}
	return chipStart(ref) + template.HTML(open) + memoChipLabel(ref) + `</a>` + memoChipCopy(ref) + `</span>`
}

// chipStart opens the element around a chip's parts, whose class gives the
// chip its colour: that of agent memos, of the memo an agent was started for,
// or of all others.
func chipStart(ref memoRef) template.HTML {
	switch {
	case ref.Started:
		return `<span class="memo-chip memo-chip-started">`
	case ref.Kind != "":
		return `<span class="memo-chip memo-chip-agent">`
	}
	return `<span class="memo-chip">`
}

// memoChipCopy returns the part of a chip that copies the memo's ID. Its icon
// comes from input.css, so that the sanitizer need not allow SVG.
func memoChipCopy(ref memoRef) template.HTML {
	return template.HTML(`<button type="button" data-copy-memo="` + template.HTMLEscapeString(ref.ID) + `" class="memo-copy" title="Copy the memo&#39;s ID"></button>`)
}

// memoChipTitle returns what a chip shows on hover: the memo's whole title,
// and its ID, which tells apart memos with similar titles.
func memoChipTitle(ref memoRef) string {
	title := ref.Title + " (" + ref.ID
	if ref.Archived {
		title += ", archived"
	}
	title += ")"
	if name, ok := ref.chapters.name(ref.Chapter); ok {
		title += " › " + name
	}
	return title
}

// memoChipLabel returns what a chip shows: the start of the memo's title, and
// the chapter if the link is to one.
func memoChipLabel(ref memoRef) template.HTML {
	if name, ok := ref.chapters.name(ref.Chapter); ok {
		return template.HTML(`<span class="memo-ref-title">` + template.HTMLEscapeString(shortTitle(ref.Title)) + `</span>` +
			`<span class="memo-ref-sep"> › </span><span class="memo-ref-heading">` + template.HTMLEscapeString(name) + `</span>`)
	}
	return template.HTML(template.HTMLEscapeString(shortTitle(ref.Title)))
}

// shortTitle returns title cut to refTitleLen characters.
func shortTitle(title string) string {
	runes := []rune(title)
	if len(runes) <= refTitleLen {
		return title
	}
	return string(runes[:refTitleLen-1]) + "…"
}

// renderMarkdownRefs is renderMarkdown, with references to the memos and files in
// refs shown as chips.
func renderMarkdownRefs(src string, refs textRefs) template.HTML {
	ctx := parser.NewContext()
	ctx.Set(refsKey, refs.memos)
	ctx.Set(filesKey, refs.files)
	return render(src, refs.fileLinks, parser.WithContext(ctx))
}
