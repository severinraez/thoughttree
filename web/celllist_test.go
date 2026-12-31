package web

import (
	"strings"
	"testing"
)

func TestListsInTables(t *testing.T) {
	const ul = "<ul>\n<li>a</li>\n<li>b</li>\n</ul>\n"
	for _, tt := range []struct{ name, cell, html string }{
		{"hyphens", "- a<br>- b", ul},
		{"asterisks", "* a<br/>* b", ul},
		{"bullets", "• a<BR />• b", ul},
		{"space after the break", "- a <br> - b", "<ul>\n<li>a </li>\n<li>b</li>\n</ul>\n"},
		{"numbers", "1. a<br>2. b", "<ol>\n<li>a</li>\n<li>b</li>\n</ol>\n"},
		{"text around", "Two:<br>- a<br>- b<br>Done", "Two:" + ul + "Done"},
		{"markup in items", "- **a** x<br>- `b` [c](https://example.com)",
			"<ul>\n<li><strong>a</strong> x</li>\n<li><code>b</code> <a href=\"https://example.com\" rel=\"nofollow\">c</a></li>\n</ul>\n"},
		{"one item", "- a", "<ul>\n<li>a</li>\n</ul>\n"},
		{"HTML", "<ul><li>a</li><li>b</li></ul>", "<ul>\n<li>\na</li>\n<li>\nb</li>\n</ul>\n"},
		{"lines", "a<br>b", "a<br>\nb"},

		{"no value", "-", "-"},
		{"negative number", "- 5 %", "- 5 %"},
		{"date", "31. December", "31. December"},
		{"dates", "31. December<br>1. January", "31. December<br>\n1. January"},
		{"for and against", "+ fast<br>- dear", "+ fast<br>\n- dear"},
		{"numbers from 2", "2. a<br>3. b", "2. a<br>\n3. b"},
		{"empty items", "- <br>- b", "<ul>\n<li></li>\n<li>b</li>\n</ul>\n"},
		{"escaped", `\- a<br>\- b`, "- a<br>\n- b"},
		{"code", "`- a<br>- b`", "<code>- a&lt;br&gt;- b</code>"},
		{"other HTML", "<b>a</b><script>b</script><br onclick=x>", "ab"},
	} {
		got := string(renderMarkdown("| h |\n|---|\n| " + tt.cell + " |\n"))
		_, got, _ = strings.Cut(got, "<td>")
		got, _, _ = strings.Cut(got, "</td>")
		if got != tt.html {
			t.Errorf("%s: %s\n got %q\nwant %q", tt.name, tt.cell, got, tt.html)
		}
	}
	if got := string(renderMarkdown("a<br>b")); got != "<p>ab</p>\n" {
		t.Errorf("outside a table: %q", got)
	}
}
