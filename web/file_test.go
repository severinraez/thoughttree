package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// Text is shown; whatever could run scripts, and everything else, downloads.
func TestServeFile(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idea, err := st.CreateIdea("House")
	if err != nil {
		t.Fatal(err)
	}
	b := houseBackend()
	b.st = st
	h := Handler(b)
	for _, tt := range []struct {
		name, data string
		show       bool
	}{
		{"test.log", "\x1b[32mok\x1b[0m Grüße\n", true},
		{"empty.log", "", true},
		{"data.json", `{"a": "<script>"}`, true},
		{"page.html", "<!DOCTYPE html><script>alert(1)</script>", false},
		{"page.log", "<script>alert(1)</script>", false},
		{"drawing.svg", `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`, false},
		{"dump.bin", "\x00\x01\x02", false},
	} {
		name, err := st.AddFile(idea.ID, tt.name, []byte(tt.data))
		if err != nil {
			t.Fatal(err)
		}
		w := get(t, h, "/ideas/"+idea.ID+"/files/"+name)
		if w.Code != http.StatusOK || w.Body.String() != tt.data {
			t.Errorf("%s: %d %q", tt.name, w.Code, w.Body)
		}
		typ, disp := w.Header().Get("Content-Type"), w.Header().Get("Content-Disposition")
		if show := strings.HasPrefix(typ, "text/plain") && disp == ""; show != tt.show || !show && (typ != "application/octet-stream" || disp != "attachment") {
			t.Errorf("%s: type %q, disposition %q; want shown: %v", tt.name, typ, disp, tt.show)
		}
		if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options %q", tt.name, got)
		}
	}
	for _, name := range []string{"00000000-a.log", "..%2Fidea.json", "idea.json"} {
		if w := get(t, h, "/ideas/"+idea.ID+"/files/"+name); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", name, w.Code)
		}
	}
}
