package web

import "testing"

// What markdown.ts makes of typical texts in an editor must come out as it
// looked there. The Markdown is the script's real output, so when markdown.ts
// changes its output, change it here too.
func TestComposerMarkdown(t *testing.T) {
	for _, tt := range []struct{ name, markdown, html string }{
		{"formats",
			"plain **bold**, *italic*, ***both***, ``a`b``, [link](https://example.com/a_%28b%29)",
			`<p>plain <strong>bold</strong>, <em>italic</em>, <em><strong>both</strong></em>, <code>a` + "`" + `b</code>, <a href="https://example.com/a_%28b%29" rel="nofollow">link</a></p>`},
		{"spaces at the ends of bold text", "a **bold** b", "<p>a <strong>bold</strong> b</p>"},
		{"bold punctuation within a word", "&#97;**(b)**&#99;", "<p>a<strong>(b)</strong>c</p>"},
		{"bold next to italic", "**a**<!-- -->*b*", "<p><strong>a</strong><em>b</em></p>"},
		{"lines and paragraphs", "one\\\ntwo\n\nthree", "<p>one<br>\ntwo</p>\n<p>three</p>"},
		{"typed Markdown",
			"\\# a\n\n\\- b\n\n1\\. c\n\n\\> d\n\n\\*e\\* \\_f\\_ \\`g\\` \\[h\\](i) \\<b>j\\</b> \\\\ \\&amp; \\~\\~k\\~\\~ snake_case",
			"<p># a</p>\n<p>- b</p>\n<p>1. c</p>\n<p>&gt; d</p>\n<p>*e* _f_ `g` [h](i) &lt;b&gt;j&lt;/b&gt; \\ &amp;amp; ~~k~~ snake_case</p>"},
		{"addresses",
			"See <https://example.com/a_b>, [www.example.com](http://www.example.com) and <me@example.com>.",
			`<p>See <a href="https://example.com/a_b" rel="nofollow">https://example.com/a_b</a>, <a href="http://www.example.com" rel="nofollow">www.example.com</a> and <a href="mailto:me@example.com" rel="nofollow">me@example.com</a>.</p>`},
		{"nested lists",
			"- a\n  1. b\n  2. c\n- d",
			"<ul>\n<li>a\n<ol>\n<li>b</li>\n<li>c</li>\n</ol>\n</li>\n<li>d</li>\n</ul>"},
		{"quote", "> a\\\n> b\n\nafter", "<blockquote>\n<p>a<br>\nb</p>\n</blockquote>\n<p>after</p>"},
		{"code block with a fence in it",
			"````\n```\n  <b> *x*\n````",
			"<pre><code>```\n  &lt;b&gt; *x*\n</code></pre>"},
		{"image",
			"A ![a \\[door\\]](/ideas/i1/images/1f3a9c07.png)!",
			`<p>A <img src="/ideas/i1/images/1f3a9c07.png" alt="a [door]">!</p>`},
		{"backslash at the end of a line", "C:\\\\&#92;\\\nnext", "<p>C:\\\\<br>\nnext</p>"},
	} {
		if got := string(renderMarkdown(tt.markdown)); got != tt.html+"\n" {
			t.Errorf("%s: %s\n got %q\nwant %q", tt.name, tt.markdown, got, tt.html+"\n")
		}
	}
}
