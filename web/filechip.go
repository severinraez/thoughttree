package web

import (
	"errors"
	"fmt"
	"html/template"
	"path"
	"regexp"
	"slices"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/severinraez/thoughttree/store"
)

// File chips: a link to a file that an agent attached,
// [test.log](/ideas/<idea>/files/<id>-test.log), is shown as a chip with the
// file's name and size, whatever its own text is, like the chips of memos
// (memoref.go). The button at its right end downloads the file.

// fileNameLen is how many characters of a file's name a chip shows.
const fileNameLen = 40

// fileInfo looks up a file of an idea. The error of a file that doesn't exist
// wraps store.ErrNotFound.
type fileInfo func(ideaID, name string) (store.FileInfo, error)

var (
	filesKey = parser.NewContextKey()
	// linkedKey holds a *[]*fileNode, to which the files that a text links to
	// are added, each once.
	linkedKey = parser.NewContextKey()

	// fileURL matches the URL of a file: the idea's ID, the name it is stored
	// under, and in it the file's own name. FileInfo checks them.
	fileURL = regexp.MustCompile(`^/ideas/([0-9a-f]+)/files/([0-9a-f]{8}-([\w.-]+))$`)

	kindFile = ast.NewNodeKind("File")
)

// fileNode is a link to a file, in place of the link in the text.
type fileNode struct {
	ast.BaseInline
	URL, Name string
	Info      store.FileInfo
}

func (n *fileNode) Kind() ast.NodeKind { return kindFile }

func (n *fileNode) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"URL": n.URL}, nil)
}

// fileTransformer puts fileNodes in the place of links to files, and leaves
// only the text of links to files that don't exist. Without a fileInfo in the
// parser's context it does nothing.
type fileTransformer struct{}

func (fileTransformer) Transform(doc *ast.Document, _ text.Reader, pc parser.Context) {
	info, _ := pc.Get(filesKey).(fileInfo)
	if info == nil {
		return
	}
	linked, _ := pc.Get(linkedKey).(*[]*fileNode)
	var links []*ast.Link
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if l, ok := n.(*ast.Link); ok && entering {
			links = append(links, l)
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	for _, l := range links {
		m := fileURL.FindStringSubmatch(string(l.Destination))
		if m == nil {
			continue
		}
		i, err := info(m[1], m[2])
		switch {
		case err == nil:
			f := &fileNode{URL: m[0], Name: m[3], Info: i}
			l.Parent().ReplaceChild(l.Parent(), l, f)
			if linked != nil && !slices.ContainsFunc(*linked, func(o *fileNode) bool { return o.URL == f.URL }) {
				*linked = append(*linked, f)
			}
		case errors.Is(err, store.ErrNotFound):
			unlink(l)
		}
		// After any other error the link stays, and shows the error if clicked.
	}
}

// fileRenderer renders fileNodes as chips.
type fileRenderer struct{}

func (fileRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindFile, func(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			f := n.(*fileNode)
			_, _ = w.WriteString(string(fileChip(f.URL, f.Name, f.Info)))
		}
		return ast.WalkSkipChildren, nil
	})
}

// fileChip returns the chip that links to a file. A click opens text in a new
// tab and downloads anything else, as the server has it (file.go). The icons
// and the size come from input.css.
func fileChip(url, name string, info store.FileInfo) template.HTML {
	url, name = template.HTMLEscapeString(url), template.HTMLEscapeString(name)
	// Without the download attribute, the browser would save the file with its
	// ID in the name.
	save := `download="` + name + `"`
	size := fileSize(info.Size)
	how, does := save, "Click to download"
	if _, ok := shownType(info.Start); ok {
		how, does = `target="_blank"`, "Click to open in a new tab"
	}
	start, end := fileChipName(name)
	return template.HTML(`<span class="memo-chip"><a href="` + url + `" ` + how + ` class="memo-ref memo-ref-file" data-size="` + size +
		`" title="` + name + ` (` + size + `). ` + does + `."><span class="memo-ref-title">` + start + `</span><span class="memo-ref-end">` + end + `</span></a>` +
		`<a href="` + url + `" ` + save + ` class="memo-copy memo-download" title="Download ` + name + `"></a></span>`)
}

// fileChipName returns the name in two parts, of which the second is always
// shown: its extension. A long name loses its middle.
func fileChipName(name string) (start, end string) {
	ext := path.Ext(name)
	if len(ext) > 10 || ext == name {
		ext = ""
	}
	start, end = name[:len(name)-len(ext)], ext
	if len(name) > fileNameLen {
		const tail = 8 // of the start, kept as names often differ only there
		cut := len(start) - tail
		start, end = start[:fileNameLen-1-len(ext)-tail]+"…", start[cut:]+ext
	}
	return start, end
}

// fileSize returns a size in bytes for people, such as "412 KB" or "3.1 MB".
func fileSize(n int64) string {
	const kb, mb = 1 << 10, 1 << 20
	switch {
	case n < kb:
		return fmt.Sprintf("%d B", n)
	case n < mb-kb/2: // what would round to 1024 KB is 1.0 MB
		return fmt.Sprintf("%.0f KB", float64(n)/kb)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/mb)
}
