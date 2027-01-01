package web

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

func uploadWallpaper(t *testing.T, h http.Handler, name string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("image", name)
	if err != nil {
		t.Fatal(err)
	}
	part.Write(data)
	mw.Close()
	r := httptest.NewRequest("POST", "/settings/wallpapers", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestWallpaper(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	const on = `data-on class="wallpaper absolute inset-0"`
	page := get(t, h, "/ideas/i1").Body.String()
	if strings.Contains(page, on) || strings.Contains(page, `id="wallpaper-brightness"`) {
		t.Error("the page shows a wallpaper, but there is none")
	}

	if w := uploadWallpaper(t, h, "sea & sky.png", []byte("pixels")); w.Code != http.StatusNoContent {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	if w := post(t, h, "/settings/wallpaper", url.Values{"name": {"0000000a.png"}, "brightness": {"-25"}}); w.Code != http.StatusNoContent {
		t.Fatalf("choose: %d %s", w.Code, w.Body)
	}
	page = get(t, h, "/ideas/i1").Body.String()
	for _, want := range []string{
		on + ` style="--wallpaper: url('/wallpapers/0000000a.png'); --wallpaper-brightness: -25"`,
		"Delete sea &amp; sky.png",
		`value="0000000a.png" checked`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	const repeated = `data-on data-repeat class="wallpaper`
	if strings.Contains(page, repeated) {
		t.Error("the wallpaper is repeated from the start")
	}
	if w := post(t, h, "/settings/wallpapers/0000000a.png/repeat", url.Values{"repeat": {"true"}}); w.Code != http.StatusNoContent {
		t.Fatalf("repeat: %d %s", w.Code, w.Body)
	}
	if page = get(t, h, "/ideas/i1").Body.String(); !strings.Contains(page, repeated) || !strings.Contains(page, `value="true" checked`) {
		t.Error("the wallpaper is not repeated")
	}
	if w := post(t, h, "/settings/wallpapers/0000000a.png/repeat", nil); w.Code != http.StatusBadRequest {
		t.Errorf("repeat without a choice: %d", w.Code)
	}

	w := get(t, h, "/wallpapers/0000000a.png")
	if w.Body.String() != "pixels" || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("image: %d, %v", w.Code, w.Header())
	}

	if w := uploadWallpaper(t, h, "x", []byte("bad")); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("upload of a wrong type: %d", w.Code)
	}
	for _, more := range []int{1, 1 << 17} { // refused by the store, and before it
		if w := uploadWallpaper(t, h, "x", make([]byte, store.MaxWallpaperSize+more)); w.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("upload of %d bytes too many: %d", more, w.Code)
		}
	}
	if w := post(t, h, "/settings/wallpaper", url.Values{"name": {""}}); w.Code != http.StatusBadRequest {
		t.Errorf("choose without a brightness: %d", w.Code)
	}
	if w := post(t, h, "/settings/wallpapers/0000000a.png/delete", nil); w.Code != http.StatusNoContent {
		t.Errorf("delete: %d", w.Code)
	}
	if w := post(t, h, "/settings/wallpapers/0000000a.png/delete", nil); w.Code != http.StatusNotFound {
		t.Errorf("delete again: %d", w.Code)
	}
}

// The built-in wallpaper can be chosen from the start. It has a brightness, but
// no scaling, and can't be deleted.
func TestBuiltInWallpaper(t *testing.T) {
	h := Handler(houseBackend())
	page := get(t, h, "/ideas/i1").Body.String()
	if !strings.Contains(page, `value="fox.svg"  autocomplete`) || !strings.Contains(page, `id="wallpaper-dots" name="name" value="" checked`) {
		t.Error("the settings lack the fox, or the dots are not chosen")
	}
	if w := post(t, h, "/settings/wallpaper", url.Values{"name": {"fox.svg"}, "brightness": {"0"}}); w.Code != http.StatusNoContent {
		t.Fatalf("choose: %d %s", w.Code, w.Body)
	}
	page = get(t, h, "/ideas/i1").Body.String()
	for _, want := range []string{`value="fox.svg" checked`, `--wallpaper: url('/wallpapers/fox.svg')`, `id="wallpaper-brightness"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	for _, not := range []string{"data-wallpaper-repeat", "data-wallpaper-delete"} {
		if strings.Contains(page, not) {
			t.Errorf("the page has %s", not)
		}
	}
}
