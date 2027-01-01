package web

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/severinraez/thoughttree/store"
)

// addWallpaper stores the image in the field "image" as a wallpaper of all
// ideas, and shows it.
func (s *server) addWallpaper(w http.ResponseWriter, r *http.Request) {
	// Some room for the rest of the form.
	r.Body = http.MaxBytesReader(w, r.Body, store.MaxWallpaperSize+1<<16)
	f, head, err := r.FormFile("image")
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			s.failWallpaper(w, store.ErrWallpaperSize)
			return
		}
		http.Error(w, "The image could not be read.", http.StatusBadRequest)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.b.AddWallpaper(head.Filename, data); err != nil {
		s.failWallpaper(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setWallpaper chooses the wallpaper of all ideas (form field "name", empty for
// the dots) and how much it is brightened ("brightness", in percent, negative to
// darken it).
func (s *server) setWallpaper(w http.ResponseWriter, r *http.Request) {
	brightness, err := strconv.Atoi(r.FormValue("brightness"))
	if err != nil {
		http.Error(w, "The brightness is not a number.", http.StatusBadRequest)
		return
	}
	if err := s.b.SetWallpaper(r.FormValue("name"), brightness); err != nil {
		s.failWallpaper(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// repeatWallpaper sets whether a wallpaper is repeated (form field "repeat",
// "true" or "false").
func (s *server) repeatWallpaper(w http.ResponseWriter, r *http.Request) {
	on, err := strconv.ParseBool(r.FormValue("repeat"))
	if err != nil {
		http.Error(w, "The scaling is unknown.", http.StatusBadRequest)
		return
	}
	if err := s.b.RepeatWallpaper(r.PathValue("name"), on); err != nil {
		s.failWallpaper(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) deleteWallpaper(w http.ResponseWriter, r *http.Request) {
	if err := s.b.DeleteWallpaper(r.PathValue("name")); err != nil {
		s.failWallpaper(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) wallpaper(w http.ResponseWriter, r *http.Request) {
	img, err := s.b.WallpaperImage(r.PathValue("name"))
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", img.Type)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// What the name of an upload stands for never changes. A built-in wallpaper
	// may look different in another version of the app.
	cache := "private, max-age=31536000, immutable"
	if (store.Wallpaper{Name: r.PathValue("name")}).BuiltIn() {
		cache = "private, max-age=3600"
	}
	w.Header().Set("Cache-Control", cache)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(img.Data))
}

// failWallpaper answers an error about a wallpaper with a sentence for the
// settings.
func (s *server) failWallpaper(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrWallpaperType):
		http.Error(w, "This is not a PNG, JPEG or WebP image.", http.StatusUnsupportedMediaType)
	case errors.Is(err, store.ErrWallpaperSize):
		http.Error(w, fmt.Sprintf("The image is larger than %d MB.", store.MaxWallpaperSize>>20), http.StatusRequestEntityTooLarge)
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "This image was deleted.", http.StatusNotFound)
	default:
		s.fail(w, err)
	}
}
