package app

import (
	"fmt"
	"strings"

	"github.com/severinraez/thoughttree/store"
)

// Image returns an image of the idea.
func (a *App) Image(ideaID, name string) (store.Image, error) { return a.st.Image(ideaID, name) }

// checkImages returns an error if the store would refuse one of the images, so
// that a message with a bad image leaves nothing behind.
func checkImages(images map[string][]byte) error {
	for _, data := range images {
		if err := store.CheckImage(data); err != nil {
			return err
		}
	}
	return nil
}

// addImages stores the images sent with a message and returns the message's
// text with their URLs. The text refers to each image by its key in images.
func (a *App) addImages(ideaID, text string, images map[string][]byte) (string, error) {
	var urls []string // pairs of a key and its URL
	for ref, data := range images {
		name, err := a.st.AddImage(ideaID, data)
		if err != nil {
			return "", err
		}
		urls = append(urls, ref, imageURL(ideaID, name))
	}
	return strings.NewReplacer(urls...).Replace(text), nil
}

// imageURL returns where the web UI serves an image. Memos and inputs refer to
// images by this URL.
func imageURL(ideaID, name string) string {
	return fmt.Sprintf("/ideas/%s/images/%s", ideaID, name)
}
