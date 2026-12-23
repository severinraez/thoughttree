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

// Deleting a file takes its chips off the page, and the file is not served
// from anywhere any more.
func TestDeleteFile(t *testing.T) {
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
	name, err := st.AddFile(idea.ID, "test.log", []byte("ok"))
	if err != nil {
		t.Fatal(err)
	}
	url := "/ideas/" + idea.ID + "/files/" + name
	refs := textRefs{files: st.FileInfo}
	button := `data-delete-file="` + url + `/delete" data-name="test.log"`
	text, _, files := renderMemo("be42a04b", "[x]("+url+")", nil, refs)
	if len(files) != 1 || !strings.Contains(string(files[0]), button) || strings.Contains(string(text), "data-delete-file") {
		t.Errorf("text %s, files %s; want the button %s in the list only", text, files, button)
	}
	if cc := get(t, h, url).Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control %q lets the browser keep the file", cc)
	}
	for _, want := range []int{http.StatusNoContent, http.StatusNotFound} {
		if w := post(t, h, url+"/delete", nil); w.Code != want {
			t.Errorf("delete: %d %s, want %d", w.Code, w.Body, want)
		}
	}
	if w := get(t, h, url); w.Code != http.StatusNotFound {
		t.Errorf("deleted file: %d, want 404", w.Code)
	}
	if text, _, files := renderMemo("be42a04b", "[x]("+url+")", nil, refs); len(files) != 0 || string(text) != "<p>x</p>\n" {
		t.Errorf("text %s, files %s after deleting", text, files)
	}
}
