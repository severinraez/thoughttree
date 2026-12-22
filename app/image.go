package app

import (
	"fmt"
	"strings"

	"github.com/severinraez/thoughttree/store"
)

// Image returns an image of the idea.
func (a *App) Image(ideaID, name string) (store.Image, error) { return a.st.Image(ideaID, name) }

// checkAttachments returns an error if the store would refuse one of the
// files, so that a message with a bad one leaves nothing behind.
func checkAttachments(files map[string]store.Attachment) error {
	for _, f := range files {
		if f.Name != "" {
			if len(f.Data) > store.MaxFileSize {
				return store.ErrFileSize
			}
		} else if err := store.CheckImage(f.Data); err != nil {
			return err
		}
	}
	return nil
}

// addAttachments stores the files sent with a message and returns the
// message's text with their URLs. The text refers to each by its key in files.
func (a *App) addAttachments(ideaID, text string, files map[string]store.Attachment) (string, error) {
	var urls []string // pairs of a key and its URL
	for ref, f := range files {
		var url string
		if f.Name != "" {
			name, err := a.st.AddFile(ideaID, f.Name, f.Data)
			if err != nil {
				return "", err
			}
			url = fileURL(ideaID, name)
		} else {
			name, err := a.st.AddImage(ideaID, f.Data)
			if err != nil {
				return "", err
			}
			url = imageURL(ideaID, name)
		}
		urls = append(urls, ref, url)
	}
	return strings.NewReplacer(urls...).Replace(text), nil
}

// imageURL returns where the web UI serves an image. Memos and inputs refer to
// images by this URL.
func imageURL(ideaID, name string) string {
	return fmt.Sprintf("/ideas/%s/images/%s", ideaID, name)
}
