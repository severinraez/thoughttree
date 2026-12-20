package web

import (
	"bytes"
	"html/template"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

// Syntax highlighting of code blocks in Markdown. A fenced code block with a
// language that Chroma knows has its tokens wrapped in spans with a class of
// our own, hl-…, which input.css colours. The block itself stays as goldmark
// renders it, <pre><code class="language-…">, so diagram.ts still finds
// diagrams and copying code still copies its text.
//
// A block without a language is not highlighted: guessing it goes wrong too
// often.

// maxHighlight is the size of the largest code block highlighted; larger ones
// are shown plain, as lexing them would take long.
const maxHighlight = 64 << 10

// noHighlight are languages that are shown otherwise than as code.
var noHighlight = map[string]bool{
	"mermaid": true, // diagram.ts
}

// codeRenderer renders fenced code blocks, with highlighting.
type codeRenderer struct{}

func (codeRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindFencedCodeBlock, renderFencedCode)
}

func renderFencedCode(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		_, _ = w.WriteString("</code></pre>\n")
		return ast.WalkContinue, nil
	}
	n := node.(*ast.FencedCodeBlock)
	var code bytes.Buffer
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		code.Write(seg.Value(source))
	}
	_, _ = w.WriteString("<pre><code")
	lang := string(n.Language(source))
	if lang != "" {
		// The sanitizer drops a class with characters it doesn't expect.
		_, _ = w.WriteString(` class="language-` + template.HTMLEscapeString(lang) + `"`)
	}
	_ = w.WriteByte('>')
	if !highlight(w, lang, code.String()) {
		_, _ = w.WriteString(template.HTMLEscapeString(code.String()))
	}
	return ast.WalkContinue, nil
}

// highlight writes code as HTML with its tokens in lang highlighted. It
// reports false, having written nothing, if it can't highlight lang.
func highlight(w util.BufWriter, lang, code string) bool {
	if lang == "" || noHighlight[strings.ToLower(lang)] || len(code) > maxHighlight {
		return false
	}
	lexer := lexers.Get(lang)
	if lexer == nil {
		return false
	}
	it, err := chroma.Coalesce(lexer).Tokenise(nil, code)
	if err != nil {
		return false
	}
	var out bytes.Buffer
	for t := it(); t != chroma.EOF; t = it() {
		text := template.HTMLEscapeString(t.Value)
		if c := tokenClass(t.Type); c != "" {
			out.WriteString(`<span class="` + c + `">` + text + `</span>`)
		} else {
			out.WriteString(text)
		}
	}
	_, _ = w.Write(out.Bytes())
	return true
}

// tokenClass returns the class that input.css colours tokens of type t with,
// or "" for those left plain. The classes are few, so that a code block
// doesn't look like a fairground.
func tokenClass(t chroma.TokenType) string {
	switch {
	case t == chroma.CommentPreproc || t == chroma.CommentPreprocFile || t == chroma.NameDecorator:
		return "hl-p" // preprocessor, decorators, annotations
	case t.InCategory(chroma.Comment):
		return "hl-c"
	case t == chroma.KeywordConstant || t == chroma.NameConstant || t.InSubCategory(chroma.LiteralNumber) || t == chroma.LiteralDate:
		return "hl-n" // numbers and constants: true, nil, …
	case t == chroma.KeywordType || t == chroma.NameClass:
		return "hl-y" // types
	case t.InCategory(chroma.Keyword):
		return "hl-k"
	case t.InSubCategory(chroma.LiteralString):
		return "hl-s"
	case t.InSubCategory(chroma.NameBuiltin):
		return "hl-b"
	case t.InSubCategory(chroma.NameFunction):
		return "hl-f"
	case t == chroma.NameTag:
		return "hl-t" // HTML and XML elements, keys in YAML and JSON
	case t == chroma.NameAttribute:
		return "hl-a"
	case t == chroma.GenericInserted:
		return "hl-i"
	case t == chroma.GenericDeleted:
		return "hl-d"
	case t == chroma.GenericHeading || t == chroma.GenericSubheading:
		return "hl-h"
	}
	return ""
}
