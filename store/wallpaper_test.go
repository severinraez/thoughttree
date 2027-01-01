package store

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"testing"
)

func TestWallpapers(t *testing.T) {
	s := openTest(t)
	var pngData, gifData bytes.Buffer
	img := image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black})
	if err := errors.Join(png.Encode(&pngData, img), gif.Encode(&gifData, img, nil)); err != nil {
		t.Fatal(err)
	}
	want := func(current string, brightness, images int) {
		t.Helper()
		w, err := s.Wallpapers()
		if err != nil || w.Current != current || w.Brightness != brightness || len(w.Images) != images {
			t.Errorf("Wallpapers = %+v, %v; want current %q, brightness %d, %d images", w, err, current, brightness, images)
		}
	}
	want("", 0, 0)

	a, err := s.AddWallpaper("a.png", pngData.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	want(a.Name, 0, 1)
	b, err := s.AddWallpaper("b.png", pngData.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	want(b.Name, 0, 2) // a new one is shown at once
	if got, err := s.WallpaperImage(a.Name); err != nil || got.Type != "image/png" || !bytes.Equal(got.Data, pngData.Bytes()) {
		t.Errorf("WallpaperImage = %s, %d bytes, %v", got.Type, len(got.Data), err)
	}

	s.SetWallpaper(a.Name, -200)
	want(a.Name, -MaxWallpaperBrightness, 2)
	if changed, err := s.SetWallpaper(a.Name, 200); !changed || err != nil {
		t.Errorf("SetWallpaper = %v, %v", changed, err)
	}
	want(a.Name, MaxWallpaperBrightness, 2)
	if changed, err := s.SetWallpaper(a.Name, MaxWallpaperBrightness); changed || err != nil {
		t.Errorf("SetWallpaper again = %v, %v; want no change", changed, err)
	}
	repeats := func(want bool) {
		t.Helper()
		if w, err := s.Wallpapers(); err != nil || w.Repeats() != want {
			t.Errorf("Repeats = %v, %v; want %v", w.Repeats(), err, want)
		}
	}
	repeats(false)
	for _, want := range []bool{true, false} { // the second time nothing changes
		if changed, err := s.RepeatWallpaper(a.Name, true); changed != want || err != nil {
			t.Errorf("RepeatWallpaper = %v, %v; want %v", changed, err, want)
		}
		repeats(true)
	}
	s.SetWallpaper(b.Name, 0) // each image has its own choice
	repeats(false)
	s.SetWallpaper(a.Name, MaxWallpaperBrightness)
	repeats(true)
	if _, err := s.RepeatWallpaper("00000000.png", true); !errors.Is(err, ErrNotFound) {
		t.Errorf("RepeatWallpaper of an unknown one: %v", err)
	}
	if _, err := s.SetWallpaper("00000000.png", 0); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetWallpaper of an unknown one: %v", err)
	}

	if err := s.DeleteWallpaper(b.Name); err != nil { // not the one shown
		t.Error(err)
	}
	want(a.Name, MaxWallpaperBrightness, 1)
	if err := s.DeleteWallpaper(a.Name); err != nil {
		t.Error(err)
	}
	want("", MaxWallpaperBrightness, 0)
	if _, err := s.WallpaperImage(a.Name); !errors.Is(err, ErrNotFound) {
		t.Errorf("the image of a deleted wallpaper: %v", err)
	}

	for _, name := range []string{"../wallpapers.json", "wallpapers.json", ""} {
		if _, err := s.WallpaperImage(name); !errors.Is(err, ErrNotFound) {
			t.Errorf("WallpaperImage(%q): %v", name, err)
		}
	}
	if err := s.DeleteWallpaper("../schema.json"); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteWallpaper of another file: %v", err)
	}
	for _, data := range [][]byte{gifData.Bytes(), []byte("<svg/>")} {
		if _, err := s.AddWallpaper("x", data); !errors.Is(err, ErrWallpaperType) {
			t.Errorf("AddWallpaper of a wrong type: %v", err)
		}
	}
	// Larger than an image in a memo may be, and then too large.
	if _, err := s.AddWallpaper("x", append(pngData.Bytes(), make([]byte, MaxImageSize)...)); err != nil {
		t.Errorf("AddWallpaper of more than MaxImageSize: %v", err)
	}
	if _, err := s.AddWallpaper("x", make([]byte, MaxWallpaperSize+1)); !errors.Is(err, ErrWallpaperSize) {
		t.Errorf("AddWallpaper of too large an image: %v", err)
	}

	// The files in the ideas directory are not taken for an idea.
	if ideas, err := s.Ideas(); err != nil || len(ideas) != 0 {
		t.Errorf("Ideas = %v, %v; want none", ideas, err)
	}
}

// The built-in wallpaper can be chosen without an upload, but not changed or
// deleted.
func TestBuiltInWallpaper(t *testing.T) {
	s := openTest(t)
	w, err := s.Wallpapers()
	if err != nil || w.Current != "" || len(w.Images) != 0 {
		t.Fatalf("Wallpapers = %+v, %v; want the dots and no uploads", w, err)
	}
	all := w.All()
	if len(all) != 1 || all[0].Title != "Fox" || !all[0].BuiltIn() {
		t.Fatalf("All = %+v; want the fox", all)
	}
	fox := all[0].Name
	if img, err := s.WallpaperImage(fox); err != nil || img.Type != "image/svg+xml" || !bytes.HasPrefix(img.Data, []byte("<svg ")) {
		t.Errorf("WallpaperImage = %s, %d bytes, %v", img.Type, len(img.Data), err)
	}
	if changed, err := s.SetWallpaper(fox, 10); !changed || err != nil {
		t.Errorf("SetWallpaper = %v, %v", changed, err)
	}
	if _, err := s.RepeatWallpaper(fox, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("RepeatWallpaper: %v", err)
	}
	if err := s.DeleteWallpaper(fox); !errors.Is(err, ErrNotFound) {
		t.Errorf("DeleteWallpaper: %v", err)
	}
	if w, err = s.Wallpapers(); err != nil || w.Current != fox || w.Brightness != 10 || len(w.Images) != 0 {
		t.Errorf("Wallpapers = %+v, %v; want the fox, and no uploads", w, err)
	}
	if (Wallpaper{Name: "0000000a.png"}).BuiltIn() {
		t.Error("an upload is taken for a built-in wallpaper")
	}
}

// The file from before wallpapers could be brightened says how much they are
// darkened.
func TestWallpapersDim(t *testing.T) {
	s := openTest(t)
	old := `{"current": "0000000a.png", "dim": 35, "images": [{"name": "0000000a.png", "title": "a", "repeat": true}]}`
	if err := os.WriteFile(s.wallpapersFile(), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	want := func(brightness int) {
		t.Helper()
		if w, err := s.Wallpapers(); err != nil || w.Brightness != brightness || !w.Repeats() {
			t.Errorf("Wallpapers = %+v, %v; want brightness %d, repeated", w, err, brightness)
		}
	}
	want(-35)
	for _, b := range []int{20, 0} { // the old value does not come back
		if _, err := s.SetWallpaper("0000000a.png", b); err != nil {
			t.Fatal(err)
		}
		want(b)
	}
}
