package web

import (
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func TestRenderMemo(t *testing.T) {
	refs := textRefs{memos: memoRefs{"be42a04b": {ID: "be42a04b", Title: "T"}}}
	c, qs, _ := renderMemo("aaaaaaaa", "see [below](#größe--x), [*gone* be42a04b](#gone)\n\n## Größe & x\n", []string{"Why?", "[A](#größe--x) [B](#b)\n\n## B"}, refs)
	for _, want := range []string{
		`<p>see <span class="memo-chip"><a href="#aaaaaaaa/gr%C3%B6%C3%9Fe--x" data-to-chapter="größe--x" class="memo-ref memo-ref-chapter" title="Größe &amp; x" rel="nofollow">Größe &amp; x</a></span>, <em>`, `<h2 data-chapter="größe--x">Größe &amp; x</h2>`, `<em>gone</em> <span class="memo-chip">`,
	} {
		if !strings.Contains(string(c), want) {
			t.Errorf("content: no %s in\n%s", want, c)
		}
	}
	if strings.Contains(string(c), "#gone") {
		t.Errorf("content still has the broken link:\n%s", c)
	}
	if len(qs) != 2 || qs[0] != "<p>Why?</p>\n" {
		t.Fatalf("questions: %q", qs)
	}
	q := qs[1]
	// Questions link to the content's headings, not to their own.
	if !strings.Contains(string(q), `data-to-chapter="größe--x"`) || !strings.Contains(string(q), "</span> B</p>") || !strings.Contains(string(q), "<h2>B</h2>") {
		t.Errorf("questions: %s", q)
	}
	// Only memos have chapters.
	if got := string(renderMarkdown("[a](#a)\n\n# a")); strings.Contains(got, "chapter") {
		t.Errorf("outside of memos: %s", got)
	}
}

// Links to chapters of other memos, or to a memo's own by its ID.
func TestChapterOfOtherMemo(t *testing.T) {
	refs := textRefs{memos: refsOf([]store.Memo{
		{ID: "be42a04b", Title: "Design", Content: "## Größe & x"},
		{ID: "28efd907", Title: "Old", Content: "# A", ArchivedAt: time.Now()},
	})}
	copyID := func(id string) string {
		return `<button type="button" data-copy-memo="` + id + `" class="memo-copy" title="Copy the memo&#39;s ID"></button></span>`
	}
	for _, tt := range []struct{ name, markdown, html string }{
		{"chapter", "[x](#be42a04b/größe--x)", `<span class="memo-chip"><a href="#be42a04b/gr%C3%B6%C3%9Fe--x" data-jump="be42a04b" data-to-chapter="größe--x" class="memo-ref memo-ref-both" title="Design (be42a04b) › Größe &amp; x" rel="nofollow"><span class="memo-ref-title">Design</span><span class="memo-ref-sep"> › </span><span class="memo-ref-heading">Größe &amp; x</span></a>` + copyID("be42a04b")},
		{"no such chapter", "[x](#be42a04b/gone)", `<span class="memo-chip"><a href="#be42a04b" data-jump="be42a04b" class="memo-ref" title="Design (be42a04b)" rel="nofollow">Design</a>` + copyID("be42a04b")},
		{"archived", "[x](#28efd907/a)", `<span class="memo-chip"><a href="#archive" data-archived-ref="28efd907" class="memo-ref memo-ref-archived memo-ref-both" title="Old (28efd907, archived) › A" rel="nofollow"><span class="memo-ref-title">Old</span><span class="memo-ref-sep"> › </span><span class="memo-ref-heading">A</span></a>` + copyID("28efd907")},
		{"no such memo", "[x *y*](#00000000/a)", `x <em>y</em>`},
	} {
		if got, want := string(renderMarkdownRefs(tt.markdown, refs)), "<p>"+tt.html+"</p>\n"; got != want {
			t.Errorf("%s:\n got %s\nwant %s", tt.name, got, want)
		}
	}
	c, _, _ := renderMemo("be42a04b", "[x](#be42a04b/a)\n\n## A", nil, refs)
	if !strings.Contains(string(c), `class="memo-ref memo-ref-chapter"`) {
		t.Errorf("own chapter by the memo's ID: %s", c)
	}
}
