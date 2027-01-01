package store

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// MaxWallpaperSize is how many bytes a wallpaper may have: more than an
	// image in a memo, as large photos exceed that.
	MaxWallpaperSize = 10 << 20
	// MaxWallpaperBrightness is the most a wallpaper can be brightened or, if
	// negative, darkened, in percent.
	MaxWallpaperBrightness = 80
)

var (
	// ErrWallpaperType is returned for data that is no image of a type a
	// wallpaper may have. It may not be a GIF, as those can move.
	ErrWallpaperType = errors.New("not a PNG, JPEG or WebP image")
	// ErrWallpaperSize is returned for more than MaxWallpaperSize bytes.
	ErrWallpaperSize = fmt.Errorf("wallpaper larger than %d MB", MaxWallpaperSize>>20)
)

// WallpaperTypes returns the media types a wallpaper may have, sorted.
func WallpaperTypes() []string {
	return slices.DeleteFunc(ImageTypes(), func(t string) bool { return t == "image/gif" })
}

//go:embed wallpapers/fox.svg
var foxSVG []byte

// builtInWallpapers are the wallpapers that come with the app. They are SVGs,
// which uploads may not be, as those can hold scripts. Their names can't be
// those of uploads, which start with an ID.
var builtInWallpapers = []Wallpaper{{Name: "fox.svg", Title: "Fox"}}

// Wallpapers are the images to show behind the memos, and the choice among
// them. They are the same for all ideas.
type Wallpapers struct {
	Current string `json:"current,omitempty"` // name of the one shown; empty for the dots
	// Brightness is how much it is brightened or, if negative, darkened, in
	// percent; 0 leaves it as it is.
	Brightness int         `json:"brightness,omitempty"`
	Images     []Wallpaper `json:"images"` // those the user uploaded, the oldest first
}

// Wallpaper is an image to show behind the memos.
type Wallpaper struct {
	Name  string `json:"name"`  // of its file: random, with the extension for its type
	Title string `json:"title"` // what the user's file was called, or the name of a built-in one
	// Repeat shows it at its own size, over and over, for patterns. Otherwise
	// it fills the window. Each image keeps its own choice.
	Repeat bool `json:"repeat,omitempty"`
}

// BuiltIn reports whether the wallpaper comes with the app. Such a wallpaper
// always fills the window and can't be deleted.
func (w Wallpaper) BuiltIn() bool {
	return slices.ContainsFunc(builtInWallpapers, func(b Wallpaper) bool { return b.Name == w.Name })
}

// All returns the wallpapers to choose from: the built-in ones, then the
// uploaded ones.
func (w Wallpapers) All() []Wallpaper { return slices.Concat(builtInWallpapers, w.Images) }

// Repeats reports whether the wallpaper shown is repeated.
func (w Wallpapers) Repeats() bool {
	img, _ := w.Get(w.Current)
	return img.Repeat
}

// Get returns the wallpaper with the given name, built-in or uploaded.
func (w Wallpapers) Get(name string) (Wallpaper, bool) {
	all := w.All()
	i := slices.IndexFunc(all, func(img Wallpaper) bool { return img.Name == name })
	if i < 0 {
		return Wallpaper{}, false
	}
	return all[i], true
}

// Wallpapers returns the wallpapers and which one is shown.
func (s *Store) Wallpapers() (Wallpapers, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.wallpapers()
}

// AddWallpaper stores an image as a wallpaper and shows it from now on.
func (s *Store) AddWallpaper(title string, data []byte) (Wallpaper, error) {
	if len(data) > MaxWallpaperSize {
		return Wallpaper{}, ErrWallpaperSize
	}
	ext, err := imageFormat(data)
	if err != nil || ext == "gif" {
		return Wallpaper{}, ErrWallpaperType
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := s.wallpapers()
	if err != nil {
		return Wallpaper{}, err
	}
	id, err := s.unusedID(func(id string) string { return s.wallpaperFile(id + "." + ext) })
	if err != nil {
		return Wallpaper{}, err
	}
	img := Wallpaper{Name: id + "." + ext, Title: title}
	if err := writeFile(s.wallpaperFile(img.Name), data); err != nil {
		return Wallpaper{}, err
	}
	w.Images = append(w.Images, img)
	w.Current = img.Name
	return img, writeJSON(s.wallpapersFile(), w)
}

// SetWallpaper chooses the wallpaper to show, "" for the dots, and how much it
// is brightened (see Wallpapers.Brightness). It reports whether anything changed.
func (s *Store) SetWallpaper(name string, brightness int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := s.wallpapers()
	if err != nil {
		return false, err
	}
	if _, ok := w.Get(name); !ok && name != "" {
		return false, notFound("wallpaper", name, fs.ErrNotExist)
	}
	brightness = min(max(brightness, -MaxWallpaperBrightness), MaxWallpaperBrightness)
	if w.Current == name && w.Brightness == brightness {
		return false, nil
	}
	w.Current, w.Brightness = name, brightness
	return true, writeJSON(s.wallpapersFile(), w)
}

// RepeatWallpaper sets whether an uploaded wallpaper is repeated at its own size or fills
// the window. It reports whether that changed.
func (s *Store) RepeatWallpaper(name string, on bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := s.wallpapers()
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(w.Images, func(img Wallpaper) bool { return img.Name == name })
	if i < 0 {
		return false, notFound("wallpaper", name, fs.ErrNotExist)
	}
	if w.Images[i].Repeat == on {
		return false, nil
	}
	w.Images[i].Repeat = on
	return true, writeJSON(s.wallpapersFile(), w)
}

// DeleteWallpaper removes an uploaded wallpaper. If it is the one shown, the
// dots come back.
func (s *Store) DeleteWallpaper(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := s.wallpapers()
	if err != nil {
		return err
	}
	if img, ok := w.Get(name); !ok || img.BuiltIn() {
		return notFound("wallpaper", name, fs.ErrNotExist)
	}
	w.Images = slices.DeleteFunc(w.Images, func(img Wallpaper) bool { return img.Name == name })
	if w.Current == name {
		w.Current = ""
	}
	// First the list, so that it never names an image that is gone.
	if err := writeJSON(s.wallpapersFile(), w); err != nil {
		return err
	}
	if err := os.Remove(s.wallpaperFile(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("delete wallpaper: %w", err)
	}
	return nil
}

// WallpaperImage returns the image of the wallpaper with the given name.
func (s *Store) WallpaperImage(name string) (Image, error) {
	if name == "fox.svg" {
		return Image{Type: "image/svg+xml", Data: foxSVG}, nil
	}
	// Only names of the form AddWallpaper makes get through, so none leads out
	// of the folder.
	id, ext, _ := strings.Cut(name, ".")
	if !validID(id) || imageTypes[ext] == "" {
		return Image{}, invalidID("wallpaper", name)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	data, err := os.ReadFile(s.wallpaperFile(name))
	if err != nil {
		return Image{}, notFound("wallpaper", name, err)
	}
	return Image{Type: imageTypes[ext], Data: data}, nil
}

// wallpapers reads the wallpapers. The caller holds s.mu.
func (s *Store) wallpapers() (Wallpapers, error) {
	var w struct {
		Wallpapers
		// Until a wallpaper could be brightened too, the file had this instead
		// of the brightness: how much it is darkened. The next change to the
		// wallpapers replaces it.
		Dim int `json:"dim"`
	}
	if err := readJSON(s.wallpapersFile(), &w); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Wallpapers{}, err
	}
	if w.Dim != 0 {
		w.Brightness = -w.Dim
	}
	return w.Wallpapers, nil
}

func (s *Store) wallpapersFile() string { return filepath.Join(s.dir, "wallpapers.json") }

func (s *Store) wallpaperFile(name string) string {
	return filepath.Join(s.dir, "wallpapers", name)
}
