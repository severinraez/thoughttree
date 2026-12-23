package web

import (
	"strings"
	"testing"
)

// TestLogo checks that the header has the logo, and that the favicon is linked
// and served as an SVG image.
func TestLogo(t *testing.T) {
	h := Handler(houseBackend())
	body := get(t, h, "/ideas/i1").Body.String()
	for _, want := range []string{
		`<link rel="icon" type="image/svg+xml" href="/static/logo.svg">`,
		`<a href="/" title="thoughttree" aria-label="thoughttree"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	w := get(t, h, "/static/logo.svg")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" {
		t.Errorf("favicon: status %d, type %q", w.Code, w.Header().Get("Content-Type"))
	}
}
