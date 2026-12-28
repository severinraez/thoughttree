package app

import (
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

func TestAddWallpaper(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, _ := newApp(t, Options{Store: st})
	idea, err := st.CreateIdea("x")
	if err != nil {
		t.Fatal(err)
	}
	events, cancel := a.Subscribe(idea.ID)
	defer cancel()

	webp := []byte("RIFF\x00\x00\x00\x00WEBPVP8 more")
	if err := a.AddWallpaper(strings.Repeat("ü ", 100), webp); err != nil {
		t.Fatal(err)
	}
	w, err := a.Wallpapers()
	if err != nil || len(w.Images) != 1 || w.Current != w.Images[0].Name {
		t.Fatalf("Wallpapers = %+v, %v", w, err)
	}
	if n := len([]rune(w.Images[0].Title)); n != maxWallpaperTitle {
		t.Errorf("the title has %d characters, want %d", n, maxWallpaperTitle)
	}
	select {
	case <-events:
	default:
		t.Error("the idea's page was not notified")
	}
}
