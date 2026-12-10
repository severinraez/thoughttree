package store

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testImages returns a small image of each type.
func testImages(t *testing.T) map[string][]byte {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.White, color.Black})
	var p, j, g bytes.Buffer
	if err := errors.Join(png.Encode(&p, img), jpeg.Encode(&j, img, nil), gif.Encode(&g, img, nil)); err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{
		"image/png":  p.Bytes(),
		"image/jpeg": j.Bytes(),
		"image/gif":  g.Bytes(),
		"image/webp": []byte("RIFF\x1a\x00\x00\x00WEBPVP8L\x0d\x00\x00\x00\x2f\x00\x00\x00\x10\x07\x10\x11\x11\x88\x88\xfe\x07\x00"),
	}
}

func TestImages(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "House")
	for typ, data := range testImages(t) {
		name, err := s.AddImage(idea.ID, data)
		if err != nil {
			t.Errorf("add %s: %v", typ, err)
			continue
		}
		if want := "." + strings.TrimPrefix(typ, "image/"); filepath.Ext(name) != want {
			t.Errorf("%s is stored as %s, want extension %s", typ, name, want)
		}
		img, err := s.Image(idea.ID, name)
		if err != nil || img.Type != typ || !bytes.Equal(img.Data, data) {
			t.Errorf("image %s: type %q, %d bytes, err %v; want %s, %d bytes", name, img.Type, len(img.Data), err, typ, len(data))
		}
	}
}

func TestAddImageRefuses(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "House")
	large := append(testImages(t)["image/png"], make([]byte, MaxImageSize)...)
	for _, tt := range []struct {
		name string
		data []byte
		want error
	}{
		{"nothing", nil, ErrImageType},
		{"text", []byte("hello"), ErrImageType},
		{"SVG", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), ErrImageType},
		{"only a PNG signature", []byte("\x89PNG\r\n\x1a\nhello"), ErrImageType},
		{"too large", large, ErrImageSize},
	} {
		if err := CheckImage(tt.data); !errors.Is(err, tt.want) {
			t.Errorf("check %s: %v, want %v", tt.name, err, tt.want)
		}
		if _, err := s.AddImage(idea.ID, tt.data); !errors.Is(err, tt.want) {
			t.Errorf("add %s: %v, want %v", tt.name, err, tt.want)
		}
	}
	if files, _ := os.ReadDir(filepath.Join(s.ideaDir(idea.ID), "images")); len(files) > 0 {
		t.Errorf("stored %v", files)
	}
	if _, err := s.AddImage("00000000", testImages(t)["image/png"]); !errors.Is(err, ErrNotFound) {
		t.Errorf("add to a missing idea: %v", err)
	}
}

// No name reaches a file that is not an image of the idea.
func TestImageNotFound(t *testing.T) {
	s := openTest(t)
	idea := mustIdea(t, s, "House")
	name, err := s.AddImage(idea.ID, testImages(t)["image/png"])
	if err != nil {
		t.Fatal(err)
	}
	other := mustIdea(t, s, "Other")
	for _, at := range [][2]string{
		{idea.ID, ""}, {idea.ID, "."}, {idea.ID, "00000000.png"}, {idea.ID, "../idea.json"},
		{idea.ID, "../images/" + name}, {idea.ID, "/etc/passwd"}, {idea.ID, name + "/"}, {idea.ID, name + ".png"},
		{other.ID, name}, {"..", name}, {"00000000", name},
	} {
		if _, err := s.Image(at[0], at[1]); !errors.Is(err, ErrNotFound) {
			t.Errorf("image %q of idea %q: %v, want ErrNotFound", at[1], at[0], err)
		}
	}
}
