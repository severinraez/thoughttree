package web

import (
	"strings"
	"testing"
)

func TestRenderMemo(t *testing.T) {
	refs := memoRefs{"be42a04b": {ID: "be42a04b", Title: "T"}}
	c, q := renderMemo("see [below](#größe--x), [*gone* be42a04b](#gone)\n\n## Größe & x\n", "[A](#größe--x) [B](#b)\n\n## B", refs)
	for _, want := range []string{
		`<p>see <span class="memo-chip"><a href="#gr%C3%B6%C3%9Fe--x" data-to-chapter="größe--x" class="memo-ref memo-ref-chapter" title="Größe &amp; x" rel="nofollow">Größe &amp; x</a></span>, <em>`, `<h2 data-chapter="größe--x">Größe &amp; x</h2>`, `<em>gone</em> <span class="memo-chip">`,
	} {
		if !strings.Contains(string(c), want) {
			t.Errorf("content: no %s in\n%s", want, c)
		}
	}
	if strings.Contains(string(c), "#gone") {
		t.Errorf("content still has the broken link:\n%s", c)
	}
	// Questions link to the content's headings, not to their own.
	if !strings.Contains(string(q), `data-to-chapter="größe--x"`) || !strings.Contains(string(q), "</span> B</p>") || !strings.Contains(string(q), "<h2>B</h2>") {
		t.Errorf("questions: %s", q)
	}
	// Only memos have chapters.
	if got := string(renderMarkdown("[a](#a)\n\n# a")); strings.Contains(got, "chapter") {
		t.Errorf("outside of memos: %s", got)
	}
}
