package web

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

func TestFileChips(t *testing.T) {
	const dir = "/ideas/ab12cd34/files/"
	refs := textRefs{files: func(ideaID, name string) (store.FileInfo, error) {
		switch {
		case ideaID != "ab12cd34" || strings.HasPrefix(name, "00000000"):
			return store.FileInfo{}, store.ErrNotFound
		case strings.HasPrefix(name, "eeeeeeee"):
			return store.FileInfo{}, errors.New("disk")
		case strings.HasSuffix(name, ".zip"):
			return store.FileInfo{Size: 3250586, Start: []byte("PK\x03\x04\x00")}, nil
		}
		return store.FileInfo{Size: 421888, Start: []byte("ok\n")}, nil
	}}
	log := `<span class="memo-chip"><a href="` + dir + `1f3a9c07-e2e.log" target="_blank" class="memo-ref memo-ref-file" data-size="412 KB" title="e2e.log (412 KB). Click to open in a new tab." rel="nofollow noopener"><span class="memo-ref-title">e2e</span><span class="memo-ref-end">.log</span></a>` +
		`<a href="` + dir + `1f3a9c07-e2e.log" download="e2e.log" class="memo-copy memo-download" title="Download e2e.log" rel="nofollow"></a></span>`
	zip := `<span class="memo-chip"><a href="` + dir + `3c5d9e20-t.zip" download="t.zip" class="memo-ref memo-ref-file" data-size="3.1 MB" title="t.zip (3.1 MB). Click to download." rel="nofollow"><span class="memo-ref-title">t</span><span class="memo-ref-end">.zip</span></a>` +
		`<a href="` + dir + `3c5d9e20-t.zip" download="t.zip" class="memo-copy memo-download" title="Download t.zip" rel="nofollow"></a></span>`
	for _, tt := range []struct{ name, markdown, html string }{
		{"text", "see [e2e.log](" + dir + "1f3a9c07-e2e.log), then", "see " + log + ", then"},
		{"other text in the link", "[the *output*](" + dir + "1f3a9c07-e2e.log)", log},
		{"download", "**[t.zip](" + dir + "3c5d9e20-t.zip)**", "<strong>" + zip + "</strong>"},
		{"the name before it was cleaned", "[Grüße & \\<b>.log](" + dir + "1f3a9c07-Gr__e____b_.log)", strings.NewReplacer(
			"1f3a9c07-e2e.log", "1f3a9c07-Gr__e____b_.log", ">e2e<", ">Grüße &amp; &lt;b&gt;<", "e2e.log", "Grüße &amp; &lt;b&gt;.log").Replace(log)},
		{"missing", "[a *b*](" + dir + "00000000-a.log)", "a <em>b</em>"},
		{"other error", "[a](" + dir + "eeeeeeee-a.log)", `<a href="` + dir + `eeeeeeee-a.log" rel="nofollow">a</a>`},
		{"no file", "[a](/ideas/ab12cd34/images/1f3a9c07.png)", `<a href="/ideas/ab12cd34/images/1f3a9c07.png" rel="nofollow">a</a>`},
		{"code", "`" + dir + "1f3a9c07-e2e.log`", "<code>" + dir + "1f3a9c07-e2e.log</code>"},
	} {
		if got := string(renderMarkdownRefs(tt.markdown, refs)); got != "<p>"+tt.html+"</p>\n" {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, got, "<p>"+tt.html+"</p>\n")
		}
		if c, q, _ := renderMemo("be42a04b", tt.markdown, []string{tt.markdown}, refs); string(c) != "<p>"+tt.html+"</p>\n" || q[0] != c {
			t.Errorf("%s: in a memo: %q, questions %q", tt.name, c, q)
		}
	}
}

// The files that a memo or its questions link to are listed once each, those
// that don't exist not at all.
func TestMemoFiles(t *testing.T) {
	refs := textRefs{files: func(_, name string) (store.FileInfo, error) {
		if strings.HasPrefix(name, "00000000") {
			return store.FileInfo{}, store.ErrNotFound
		}
		return store.FileInfo{}, nil
	}}
	link := func(name string) string { return "[x](/ideas/ab12cd34/files/" + name + ") " }
	_, _, files := renderMemo("be42a04b", link("aaaaaaaa-a.log")+link("bbbbbbbb-a.log")+link("aaaaaaaa-a.log")+link("00000000-gone.log"), []string{link("bbbbbbbb-a.log"), link("cccccccc-c.log")}, refs)
	var got []string
	for _, f := range files {
		got = append(got, fileURL.FindStringSubmatch(strings.Split(string(f), `"`)[3])[2])
	}
	if want := []string{"aaaaaaaa-a.log", "bbbbbbbb-a.log", "cccccccc-c.log"}; !slices.Equal(got, want) {
		t.Errorf("files %v, want %v", got, want)
	}
}

func TestFileChipName(t *testing.T) {
	for _, tt := range []struct{ name, start, end string }{
		{"e2e-run.log", "e2e-run", ".log"},
		{"Makefile", "Makefile", ""},
		{".env", ".env", ""},
		{"a.tar.gz", "a.tar", ".gz"},
		{"playwright-report-login-after-restart-2026-12-22.json", "playwright-report-login-af…", "26-12-22.json"},
		{strings.Repeat("ä", 50) + ".log", strings.Repeat("ä", 27) + "…", "ääääääää.log"},
		{strings.Repeat("a", 50), strings.Repeat("a", 31) + "…", "aaaaaaaa"},
	} {
		if start, end := fileChipName(tt.name); start != tt.start || end != tt.end {
			t.Errorf("fileChipName(%q) = %q, %q; want %q, %q", tt.name, start, end, tt.start, tt.end)
		}
	}
}

func TestFileSize(t *testing.T) {
	for n, want := range map[int64]string{0: "0 B", 1023: "1023 B", 1024: "1 KB", 421888: "412 KB", 1<<20 - 1: "1.0 MB", 20 << 20: "20.0 MB"} {
		if got := fileSize(n); got != want {
			t.Errorf("fileSize(%d) = %q, want %q", n, got, want)
		}
	}
}
