package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

func TestHighlights(t *testing.T) {
	b := houseBackend()
	text := `a </script> "b"`
	b.highlights = store.Highlights{"m1": {{ID: "h1", Text: text}}, "gone": {{ID: "h2", Text: "x"}}}
	h := Handler(b)
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest("GET", "/ideas/i1", nil))
	m := regexp.MustCompile(`(?s)<script type="application/json" id="highlights" data-live>(.*?)</script>`).FindSubmatch(r.Body.Bytes())
	if m == nil {
		t.Fatal("the page has no highlights")
	}
	var got store.Highlights
	if err := json.Unmarshal(m[1], &got); err != nil {
		t.Fatalf("%s: %v", m[1], err)
	}
	if len(got) != 1 || len(got["m1"]) != 1 || got["m1"][0].Text != text {
		t.Errorf("the page has %+v; want only those of its memos", got)
	}

	for _, tt := range []struct {
		form url.Values
		code int
	}{
		{url.Values{"add": {`{"text": "one"}`}}, http.StatusNoContent},
		{url.Values{"add": {`{"text": "two"}`}, "remove": {"h1", "h2"}}, http.StatusNoContent},
		{url.Values{"remove": {"h1"}}, http.StatusNoContent},
		{url.Values{"add": {"one"}}, http.StatusBadRequest},
		{nil, http.StatusBadRequest},
	} {
		if w := post(t, h, "/ideas/i1/memos/m1/highlights", tt.form); w.Code != tt.code {
			t.Errorf("%v: got %d; want %d", tt.form, w.Code, tt.code)
		}
	}
	if want := []string{"i1/m1/one-", "i1/m1/two-h1,h2", "i1/m1/-h1"}; !slices.Equal(b.highlighted, want) {
		t.Errorf("changed %q; want %q", b.highlighted, want)
	}
}
