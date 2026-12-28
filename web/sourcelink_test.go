package web

import (
	"html"
	"regexp"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// Links to source code open the file in Zed by default. Links that a text has to
// Zed itself stay as they are.
func TestSourceLinks(t *testing.T) {
	for _, tt := range []struct{ name, markdown, html string }{
		{"path", "[app/title.go:12](/home/me/shop/app/title.go:12:6)",
			`<a href="zed://file/home/me/shop/app/title.go:12:6" data-file-path="/home/me/shop/app/title.go:12:6" rel="nofollow">app/title.go:12</a>`},
		{"path of a whole file", "[`a.go`](/src/a.go)", `<a href="zed://file/src/a.go" data-file-path="/src/a.go" rel="nofollow"><code>a.go</code></a>`},
		{"path with spaces and signs", "[a](</my dir/(x)#1?/100%.go:3:1>)", `<a href="zed://file/my%20dir/%28x%29%231%3F/100%25.go:3:1" data-file-path="/my%20dir/%28x%29%231%3F/100%25.go:3:1" rel="nofollow">a</a>`},
		{"encoded path without scheme", "[a](/my%20dir/%28x%29%23.go:3:1)", `<a href="zed://file/my%20dir/%28x%29%23.go:3:1" data-file-path="/my%20dir/%28x%29%23.go:3:1" rel="nofollow">a</a>`},
		{"path like one of the app", "[a](/ideas-old/a.go)", `<a href="zed://file/ideas-old/a.go" data-file-path="/ideas-old/a.go" rel="nofollow">a</a>`},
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
		{"ssh", "[a](zed://ssh/root@host/a.go:1:2)", `<a href="zed://ssh/root@host/a.go:1:2" rel="nofollow">a</a>`},
		{"extension", "[a](zed://extension/x)", `<a href="zed://extension/x" rel="nofollow">a</a>`},
		{"script", "[a](javascript:x)", "a"},
	} {
		if got, want := string(renderMarkdown(tt.markdown)), "<p>"+tt.html+"</p>\n"; got != want {
			t.Errorf("%s: %s\n got %q\nwant %q", tt.name, tt.markdown, got, want)
		}
	}
}

func TestFileLinkTransform(t *testing.T) {
	const pod runners.FileLinkTransform = `my-editor://pod?a=1&b="$1"&file={path}`
	for _, tt := range []struct{ name, markdown, html string }{
		{"path", "[a](/src/a.go:1:2)",
			`<a href="my-editor://pod?a=1&amp;b=&#34;$1&#34;&amp;file=/src/a.go:1:2" data-file-path="/src/a.go:1:2" rel="nofollow">a</a>`},
		{"title", `[a](/src/a.go "the <file>")`,
			`<a href="my-editor://pod?a=1&amp;b=&#34;$1&#34;&amp;file=/src/a.go" title="the &lt;file&gt;" data-file-path="/src/a.go" rel="nofollow">a</a>`},
		{"signs", "[a](</a&b\"{path}'.go>)",
			`<a href="my-editor://pod?a=1&amp;b=&#34;$1&#34;&amp;file=/a&amp;b%22%7Bpath%7D%27.go" data-file-path="/a&amp;b%22%7Bpath%7D%27.go" rel="nofollow">a</a>`},
		{"link to Zed", "[a](zed://file/a.go:1:2)", `<a href="zed://file/a.go:1:2" rel="nofollow">a</a>`},
		{"page of the app", "[a](/ideas/132f3894)", `<a href="/ideas/132f3894" rel="nofollow">a</a>`},
		{"web page", "[a](https://example.com/a.go)", `<a href="https://example.com/a.go" rel="nofollow">a</a>`},
		{"HTML in code", "`<a href=\"/x\" data-file-path=\"/x\">`", `<code>&lt;a href=&#34;/x&#34; data-file-path=&#34;/x&#34;&gt;</code>`},
	} {
		if got, want := string(renderMarkdownRefs(tt.markdown, textRefs{fileLinks: pod})), "<p>"+tt.html+"</p>\n"; got != want {
			t.Errorf("%s: %s\n got %q\nwant %q", tt.name, tt.markdown, got, want)
		}
	}
}

// The page has the global transform in its links, and lists the places for the
// menu: this machine, and the allowed runners with a transform of their own.
func TestFilePlaces(t *testing.T) {
	cfg, err := runners.Parse([]byte(`{"fileLinkTransform": "vscode://file{path}", "runners": {
		"plain": {"type": "ssh", "start": ["a"], "connect": ["b"]},
		"pod":   {"type": "ssh", "color": "violet", "start": ["a"], "connect": ["b"], "fileLinkTransform": "zed://ssh/root@pod{path}"},
		"other": {"type": "ssh", "start": ["a"], "connect": ["b"], "fileLinkTransform": "zed://ssh/root@other{path}"}
	}}`), "/home/u")
	if err != nil {
		t.Fatal(err)
	}
	page := func(allowed ...string) string {
		b := houseBackend()
		b.runners = cfg
		b.ideas[0].Runners = store.IdeaRunners{Allowed: allowed, Default: allowed[0]}
		b.memos["i1"][0].Content = "[a](/src/a.go:1:2)"
		b.memos["i1"][0].Questions = []string{"Is [b](/src/b.go) right?"}
		return get(t, Handler(b), "/ideas/i1").Body.String()
	}
	place := regexp.MustCompile(`data-place="([^"]*)" data-transform="([^"]*)" data-hue="([^"]*)" data-dot="([^"]*)">([^<]*)<`)
	places := func(page string) (got []string) {
		for _, m := range place.FindAllStringSubmatch(page, -1) {
			got = append(got, html.UnescapeString(strings.Join(m[1:], " ")))
		}
		return got
	}

	p := page("host", "plain", "pod")
	for _, want := range []string{`href="vscode://file/src/a.go:1:2" data-file-path="/src/a.go:1:2"`, `href="vscode://file/src/b.go"`} {
		if !strings.Contains(p, want) {
			t.Errorf("the page has no %s", want)
		}
	}
	want := " vscode://file{path} sky bg-sky-500 this machine\npod zed://ssh/root@pod{path} violet bg-violet-500 pod"
	if got := strings.Join(places(p), "\n"); got != want {
		t.Errorf("places:\n%s\nwant\n%s", got, want)
	}
	if got := places(page("host", "plain")); got != nil {
		t.Errorf("places without a runner that has a transform: %q", got)
	}
}
