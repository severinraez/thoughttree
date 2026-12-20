package web

import "testing"

// Code blocks in a language that Chroma knows are highlighted; the others,
// diagrams among them, stay as they are.
func TestRenderMarkdownHighlight(t *testing.T) {
	for _, tt := range []struct{ name, markdown, html string }{
		{"go", "```go\nfunc f() int { return 1 } // x\n```",
			`<pre><code class="language-go"><span class="hl-k">func</span> <span class="hl-f">f</span>() <span class="hl-y">int</span> { <span class="hl-k">return</span> <span class="hl-n">1</span> } <span class="hl-c">// x</span>` + "\n</code></pre>\n"},
		{"escaped", "```js\nlet s = \"<b>&\"\n```",
			`<pre><code class="language-js"><span class="hl-k">let</span> s = <span class="hl-s">&#34;&lt;b&gt;&amp;&#34;</span>` + "\n</code></pre>\n"},
		{"diff", "```diff\n-a\n+b\n```",
			`<pre><code class="language-diff"><span class="hl-d">-a` + "\n" + `</span><span class="hl-i">+b` + "\n</span></code></pre>\n"},
		{"no language", "```\nfunc f() {}\n```", "<pre><code>func f() {}\n</code></pre>\n"},
		{"unknown language", "```nosuchlang\na <b>\n```", "<pre><code class=\"language-nosuchlang\">a &lt;b&gt;\n</code></pre>\n"},
		{"mermaid", "```mermaid\nflowchart LR\n  a --> b\n```", "<pre><code class=\"language-mermaid\">flowchart LR\n  a --&gt; b\n</code></pre>\n"},
		{"indented code", "    func f() {}\n", "<pre><code>func f() {}\n</code></pre>\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(renderMarkdown(tt.markdown)); got != tt.html {
				t.Errorf("renderMarkdown(%q) =\n%s\nwant\n%s", tt.markdown, got, tt.html)
			}
		})
	}
}

// The sanitizer keeps only the classes of highlighted tokens on spans.
func TestSanitizerSpanClass(t *testing.T) {
	got := sanitizer.Sanitize(`<span class="hl-k">a</span> <span class="evil">b</span>`)
	want := `<span class="hl-k">a</span> <span>b</span>`
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
