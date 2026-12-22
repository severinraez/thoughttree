package web

import (
	"bytes"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// attachment returns the name of a message's nth image, file that of its nth
// other file.
func attachment(n int) string { return fmt.Sprintf("attachment:%032x", n) }
func file(n int) string       { return fmt.Sprintf("file:%032x", n) }

// upload is a file in a multipart form.
type upload struct{ field, filename, contentType, data string }

// postMessage posts a form like composer.ts does.
func postMessage(t *testing.T, h http.Handler, path, text string, files ...upload) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	form.WriteField("memo", "m1")
	form.WriteField("text", text)
	for _, f := range files {
		part, err := form.CreatePart(map[string][]string{
			"Content-Disposition": {fmt.Sprintf(`form-data; name=%q; filename=%q`, f.field, f.filename)},
			"Content-Type":        {f.contentType},
		})
		if err != nil {
			t.Fatal(err)
		}
		part.Write([]byte(f.data))
	}
	form.Close()
	r := httptest.NewRequest("POST", path, &body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestMessageWithFiles(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	door, window, plan := attachment(1), attachment(2), file(3)
	// What the client says about a file does not matter. Typed text that looks
	// like a reference stays.
	text := "A door:\\\r\n![](" + door + ")\r\n\r\n![](" + window + ") [plan](" + plan + ") attachment:1 file:1"
	files := []upload{
		{door, "../../door.svg", "image/svg+xml", "a door"},
		{window, "w.png", "image/png", "a window"},
		{plan, "../plan ü.png", "image/png", "a plan"},
	}
	want := strings.ReplaceAll(text, "\r\n", "\n")

	for _, tt := range []struct {
		path     string
		status   int
		location string
	}{
		{"/ideas", http.StatusSeeOther, "/ideas/new1"},
		{"/ideas/i1/inputs", http.StatusNoContent, ""},
	} {
		b.files = nil
		w := postMessage(t, h, tt.path, text, files...)
		if w.Code != tt.status || w.Header().Get("Location") != tt.location {
			t.Fatalf("%s: got %d to %q: %s", tt.path, w.Code, w.Header().Get("Location"), w.Body)
		}
		wantFiles := map[string]store.Attachment{
			door: {Data: []byte("a door")}, window: {Data: []byte("a window")},
			plan: {Name: "plan ü.png", Data: []byte("a plan")},
		}
		if !reflect.DeepEqual(b.files, wantFiles) {
			t.Errorf("%s: files %q, want %q", tt.path, b.files, wantFiles)
		}
	}
	if len(b.started) != 1 || b.started[0] != want {
		t.Errorf("started %q, want %q", b.started, want)
	}
	if len(b.inputs) != 1 || b.inputs[0] != "i1/m1//"+want {
		t.Errorf("inputs %q, want %q", b.inputs, want)
	}
}

func TestRefusedMessages(t *testing.T) {
	ref := func(names ...string) string { return "![](" + strings.Join(names, ") ![](") + ")" }
	image := func(name string) upload { return upload{name, "x.png", "image/png", "x"} }
	var manyNames []string
	var many []upload
	for i := range maxAttachments + 1 {
		manyNames = append(manyNames, attachment(i))
		many = append(many, image(attachment(i)))
	}
	large := upload{attachment(1), "x.png", "image/png", strings.Repeat("x", maxMessageSize)}
	for _, tt := range []struct {
		name  string
		text  string
		files []upload
		want  int
	}{
		{"file the text does not refer to", "x", []upload{image(attachment(1))}, http.StatusBadRequest},
		{"file without any text", "", []upload{image(attachment(1))}, http.StatusBadRequest},
		{"other field name", ref("door"), []upload{image("door")}, http.StatusBadRequest},
		{"short file field name", ref("file:1"), []upload{image("file:1")}, http.StatusBadRequest},
		{"short field name", ref("attachment:1"), []upload{image("attachment:1")}, http.StatusBadRequest},
		{"two files with one name", ref(attachment(1)), []upload{image(attachment(1)), image(attachment(1))}, http.StatusBadRequest},
		{"too many images", ref(manyNames...), many, http.StatusBadRequest},
		{"too large request", ref(attachment(1)), []upload{large}, http.StatusRequestEntityTooLarge},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := houseBackend()
			for _, path := range []string{"/ideas", "/ideas/i1/inputs"} {
				w := postMessage(t, Handler(b), path, tt.text, tt.files...)
				if w.Code != tt.want || strings.TrimSpace(w.Body.String()) == "" {
					t.Errorf("%s: got %d %q, want %d and a reason", path, w.Code, w.Body, tt.want)
				}
			}
			if len(b.started)+len(b.inputs) > 0 {
				t.Errorf("sent on: %q %q", b.started, b.inputs)
			}
		})
	}

	// As many as are allowed are fine, a form that is no form is not.
	b := houseBackend()
	if w := postMessage(t, Handler(b), "/ideas", ref(manyNames[1:]...), many[1:]...); w.Code != http.StatusSeeOther {
		t.Errorf("%d images: got %d: %s", maxAttachments, w.Code, w.Body)
	}
	r := httptest.NewRequest("POST", "/ideas", strings.NewReader("--x\r\nnonsense"))
	r.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	w := httptest.NewRecorder()
	Handler(b).ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Errorf("broken form: got %d, want 400", w.Code)
	}
}

// The store's reasons to refuse an image become a 4xx with a text for the user.
func TestImageErrors(t *testing.T) {
	for _, tt := range []struct {
		err    error
		status int
		text   string
	}{
		{store.ErrImageType, http.StatusUnsupportedMediaType, "An image was not a PNG, JPEG, GIF or WebP image."},
		{store.ErrImageSize, http.StatusRequestEntityTooLarge, "An image was larger than 5 MB."},
		{errors.New("disk full"), http.StatusInternalServerError, "app: input: disk full"},
	} {
		b := houseBackend()
		b.err = fmt.Errorf("app: input: %w", tt.err)
		for _, path := range []string{"/ideas", "/ideas/i1/inputs"} {
			w := postMessage(t, Handler(b), path, "x")
			if got := strings.TrimSpace(w.Body.String()); w.Code != tt.status || got != tt.text {
				t.Errorf("%s: %v: got %d %q, want %d %q", path, tt.err, w.Code, got, tt.status, tt.text)
			}
		}
	}
}

// Only images get out of the store, whatever the path.
func TestServeImage(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	idea, err := st.CreateIdea("House")
	if err != nil {
		t.Fatal(err)
	}
	const gif = "GIF89a\x01\x00\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00<script>"
	name, err := st.AddImage(idea.ID, []byte(gif))
	if err != nil {
		t.Fatal(err)
	}
	b := houseBackend()
	b.st = st
	h := Handler(b)
	images := "/ideas/" + idea.ID + "/images/"

	w := get(t, h, images+name)
	if w.Code != http.StatusOK || w.Body.String() != gif {
		t.Errorf("got %d %q", w.Code, w.Body)
	}
	for header, want := range map[string]string{
		"Content-Type":           "image/gif",
		"X-Content-Type-Options": "nosniff",
		"Cache-Control":          "private, max-age=31536000, immutable",
	} {
		if got := w.Header().Get(header); got != want {
			t.Errorf("%s: %q, want %q", header, got, want)
		}
	}

	for _, path := range []string{
		images + "00000000.gif",
		"/ideas/00000000/images/" + name,
		images + "..%2Fidea.json",
		images + "%2e%2e%2fidea.json",
		images + "..%5cidea.json",
		images + "idea.json",
		images + name + "%00",
		"/ideas/..%2F" + idea.ID + "/images/" + name,
	} {
		if w := get(t, h, path); w.Code != http.StatusNotFound {
			t.Errorf("%s: got %d, want 404", path, w.Code)
		}
	}
	// The mux redirects this one to a path without "..".
	if w := get(t, h, images+"../idea.json"); w.Code == http.StatusOK {
		t.Errorf("path with ..: got %d %q", w.Code, w.Body)
	}
}

// Inputs and memos are rendered as Markdown, with images of the idea.
func TestMarkdownInCards(t *testing.T) {
	const image = "![a door](/ideas/i1/images/1f3a9c07.png)"
	b := houseBackend()
	b.memos["i1"][0].Content = "Our " + image
	b.memos["i1"][0].Inputs = []store.Input{{ID: "n1", Text: "**Look:** " + image + "\n\n<script>alert(1)</script>"}}
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	const want = `<img src="/ideas/i1/images/1f3a9c07.png" alt="a door"`
	for _, s := range []string{"<p>Our " + want, "<p><strong>Look:</strong> " + want} {
		if !strings.Contains(body, s) {
			t.Errorf("page lacks %s", s)
		}
	}
	if strings.Contains(body, "alert(1)") {
		t.Error("script in an input was not stripped")
	}
}
