package web

import "testing"

// Links to source code open the file in Zed. No other link to Zed gets through.
func TestSourceLinks(t *testing.T) {
	for _, tt := range []struct{ name, markdown, html string }{
		{"path", "[app/title.go:12](/home/me/shop/app/title.go:12:6)",
			`<a href="zed://file/home/me/shop/app/title.go:12:6" rel="nofollow">app/title.go:12</a>`},
		{"path of a whole file", "[`a.go`](/src/a.go)", `<a href="zed://file/src/a.go" rel="nofollow"><code>a.go</code></a>`},
		{"path with spaces and signs", "[a](</my dir/(x)#1?/100%.go:3:1>)", `<a href="zed://file/my%20dir/%28x%29%231%3F/100%25.go:3:1" rel="nofollow">a</a>`},
		{"encoded path without scheme", "[a](/my%20dir/%28x%29%23.go:3:1)", `<a href="zed://file/my%20dir/%28x%29%23.go:3:1" rel="nofollow">a</a>`},
		{"path like one of the app", "[a](/ideas-old/a.go)", `<a href="zed://file/ideas-old/a.go" rel="nofollow">a</a>`},
		{"page of the app", "[a](/ideas/132f3894)", `<a href="/ideas/132f3894" rel="nofollow">a</a>`},
		{"start page", "[a](/)", `<a href="/" rel="nofollow">a</a>`},
		{"address without scheme", "[a](//example.com/a.go)", `<a href="//example.com/a.go" rel="nofollow">a</a>`},
		{"relative path", "[a](app/a.go:1:2)", `<a href="app/a.go:1:2" rel="nofollow">a</a>`},
		{"path in text", "/home/me/a.go:1:2", "/home/me/a.go:1:2"},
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
