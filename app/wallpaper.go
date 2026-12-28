package app

import (
	"fmt"

	"github.com/severinraez/thoughttree/store"
)

// maxWallpaperTitle is how many characters of a file's name a wallpaper keeps.
const maxWallpaperTitle = 80

// Wallpapers returns the user's wallpapers, which all ideas share.
func (a *App) Wallpapers() (store.Wallpapers, error) { return a.st.Wallpapers() }

// WallpaperImage returns the image of a wallpaper.
func (a *App) WallpaperImage(name string) (store.Image, error) { return a.st.WallpaperImage(name) }

// AddWallpaper stores an image the user uploaded, with the name of their file,
// and shows it behind the memos of all ideas.
func (a *App) AddWallpaper(title string, data []byte) error {
	r := []rune(oneLine(title))
	if len(r) == 0 {
		r = []rune("Image")
	}
	if _, err := a.st.AddWallpaper(string(r[:min(len(r), maxWallpaperTitle)]), data); err != nil {
		return fmt.Errorf("app: add wallpaper: %w", err)
	}
	a.events.publishAll()
	return nil
}

// SetWallpaper chooses the wallpaper of all ideas, "" for the dots, and how
// much it is brightened or, if negative, darkened, in percent.
func (a *App) SetWallpaper(name string, brightness int) error {
	changed, err := a.st.SetWallpaper(name, brightness)
	if err != nil {
		return fmt.Errorf("app: set wallpaper: %w", err)
	}
	if changed {
		a.events.publishAll()
	}
	return nil
}

// RepeatWallpaper sets whether a wallpaper is repeated at its own size or fills
// the window.
func (a *App) RepeatWallpaper(name string, on bool) error {
	changed, err := a.st.RepeatWallpaper(name, on)
	if err != nil {
		return fmt.Errorf("app: repeat wallpaper: %w", err)
	}
	if changed {
		a.events.publishAll()
	}
	return nil
}

// DeleteWallpaper removes an uploaded wallpaper.
func (a *App) DeleteWallpaper(name string) error {
	if err := a.st.DeleteWallpaper(name); err != nil {
		return fmt.Errorf("app: delete wallpaper: %w", err)
	}
	a.events.publishAll()
	return nil
}
