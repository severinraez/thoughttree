package web

import "testing"

// Links to source code open the file in Zed. No other link to Zed gets through.
func TestSourceLinks(t *testing.T) {
	for _, tt := range []struct{ name, markdown, html string }{
		{"line and column", "[app/title.go:12](zed://file/home/me/shop/app/title.go:12:6)",
			`<a href="zed://file/home/me/shop/app/title.go:12:6" rel="nofollow">app/title.go:12</a>`},
		{"code as text", "[`a.go:1`](zed://file/a.go:1:2)", `<a href="zed://file/a.go:1:2" rel="nofollow"><code>a.go:1</code></a>`},
		{"whole file", "[a.go](zed://file/a.go)", `<a href="zed://file/a.go" rel="nofollow">a.go</a>`},
		{"encoded path", "[a](zed://file/my%20dir/%28x%29%23.go:3:1)", `<a href="zed://file/my%20dir/%28x%29%23.go:3:1" rel="nofollow">a</a>`},
		{"address alone", "<zed://file/a.go:1:2>", `<a href="zed://file/a.go:1:2" rel="nofollow">zed://file/a.go:1:2</a>`},
		{"ssh", "[a](zed://ssh/host/a.go)", "a"},
		{"extension", "[a](zed://extension/x)", "a"},
		{"no path", "[a](zed://file)", "a"},
	} {
		if got, want := string(renderMarkdown(tt.markdown)), "<p>"+tt.html+"</p>\n"; got != want {
			t.Errorf("%s: %s\n got %q\nwant %q", tt.name, tt.markdown, got, want)
		}
	}
}
