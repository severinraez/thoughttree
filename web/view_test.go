package web

import "testing"

func TestConnect(t *testing.T) {
	card := func(x, y int) box { return box{X: x, Y: y, W: 320, H: 440} }
	tests := []struct {
		name string
		a, b box
		want string
	}{
		{"side by side: right edge to left edge, at the titles", card(0, 0), card(400, 0),
			"M 320 22 C 360 22, 360 22, 400 22"},
		{"the same, the other way round", card(400, 0), card(0, 0),
			"M 320 22 C 360 22, 360 22, 400 22"},
		{"above each other: bottom edge to top edge, in the middle", card(0, 480), card(0, 0),
			"M 160 440 C 160 460, 160 460, 160 480"},
		{"diagonal, further apart sideways: side edges", card(0, 0), card(400, 480),
			"M 320 22 C 360 22, 360 502, 400 502"},
		{"diagonal, further apart above each other: bottom edge to top edge", box{X: 0, Y: 0, W: 320, H: 200}, card(400, 480),
			"M 160 200 C 160 340, 560 340, 560 480"},
		{"overlapping: a bow to the right", card(0, 0), card(100, 100),
			"M 320 22 C 480 22, 480 122, 420 122"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := connect(tt.a, tt.b); got != tt.want {
				t.Errorf("connect = %q; want %q", got, tt.want)
			}
		})
	}
}

// The language of a code block stays, so that diagram.ts finds diagrams, if
// it is one.
func TestRenderMarkdownCodeLanguage(t *testing.T) {
	for _, tt := range []struct{ markdown, html string }{
		{"```mermaid\nflowchart LR\n```", "<pre><code class=\"language-mermaid\">flowchart LR\n</code></pre>\n"},
		{"```c++\nx\n```", "<pre><code class=\"language-c++\">x\n</code></pre>\n"},
		{"```x\"y\nz\n```", "<pre><code>z\n</code></pre>\n"},
	} {
		if got := string(renderMarkdown(tt.markdown)); got != tt.html {
			t.Errorf("renderMarkdown(%q) = %q, want %q", tt.markdown, got, tt.html)
		}
	}
}
