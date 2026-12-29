package app

import (
	"errors"
	"log"
	"slices"
	"strings"

	"github.com/severinraez/thoughttree/layout"
	"github.com/severinraez/thoughttree/store"
)

// User memos, which the user writes for themselves; see store.UserMemo. Agents
// get nothing of them: what is for agents reads the memos with store.Memos or
// store.Memo, which don't have them.

// CanvasMemos returns all memos on the idea's canvas, with the user memos,
// oldest first. It is for the web UI only.
func (a *App) CanvasMemos(ideaID string) ([]store.Memo, error) { return a.st.CanvasMemos(ideaID) }

// UserMemo returns a user memo.
func (a *App) UserMemo(ideaID, memoID string) (store.UserMemo, error) {
	return a.st.UserMemo(ideaID, memoID)
}

// The size of a new user memo: enough room to write in.
const (
	userMemoWidth  = 400
	userMemoHeight = 360
)

// CreateUserMemo adds an empty user memo to the idea, centred at p on the
// canvas or at the free place nearest to that.
func (a *App) CreateUserMemo(ideaID string, p store.Position) (store.UserMemo, error) {
	a.layoutMu.Lock()
	defer a.layoutMu.Unlock()
	l, err := a.st.Layout(ideaID)
	if err != nil {
		return store.UserMemo{}, err
	}
	memos, err := a.st.CanvasMemos(ideaID)
	if err != nil {
		return store.UserMemo{}, err
	}
	d, err := a.st.Drawn(ideaID)
	if err != nil {
		return store.UserMemo{}, err
	}
	heights, _ := drawn(d, memos)
	u, err := a.st.CreateUserMemo(ideaID)
	if err != nil {
		return store.UserMemo{}, err
	}
	f := store.Frame{X: p.X - userMemoWidth/2, Y: p.Y - userMemoHeight/2, W: userMemoWidth, H: userMemoHeight}
	l[u.ID] = layout.PlaceNear(l, withPlaceholders(memos, l), f, heights)
	if err := a.st.SetLayout(ideaID, l); err != nil {
		return store.UserMemo{}, err
	}
	a.events.publish(ideaID)
	return u, nil
}

// SaveUserMemo changes a user memo's title and content. If version is no longer
// its version, nothing changes and the error wraps store.ErrConflict.
func (a *App) SaveUserMemo(ideaID, memoID string, version int, title, content string) (store.UserMemo, error) {
	u, err := a.st.SaveUserMemo(ideaID, memoID, version, title, content)
	if err != nil {
		return store.UserMemo{}, err
	}
	if u.Version != version {
		a.events.publish(ideaID)
	}
	return u, nil
}

// AddUpload stores a file that the user adds to a user memo, and returns its
// URL. One without a name is an image to show in the text.
func (a *App) AddUpload(ideaID string, f store.Attachment) (url string, err error) {
	if f.Name == "" {
		name, err := a.st.AddImage(ideaID, f.Data)
		if err != nil {
			return "", err
		}
		return imageURL(ideaID, name), nil
	}
	name, err := a.st.AddFile(ideaID, f.Name, f.Data)
	if err != nil {
		return "", err
	}
	return fileURL(ideaID, name), nil
}

// archiveUserMemo archives a user memo or restores it. It reports whether the
// memo is a user memo at all.
func (a *App) archiveUserMemo(ideaID, memoID string, on bool) (bool, error) {
	changed, err := a.st.SetUserMemoArchived(ideaID, memoID, on)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil || !changed {
		return true, err
	}
	if on {
		if _, err := a.st.SetLook(ideaID, memoID, false); err != nil {
			log.Printf("app: remove the mark to have a look at archived memo %s: %v", memoID, err)
		}
	} else if err := a.placeAnew(ideaID, memoID); err != nil {
		log.Printf("app: place unarchived memo %s: %v", memoID, err)
	}
	a.events.publish(ideaID)
	return true, nil
}

// linkUserMemo links two memos or removes their link if one of them is a user
// memo. It reports whether that is so. The control agent is not told.
func (a *App) linkUserMemo(ideaID, x, y string, on bool) (bool, error) {
	changed, err := a.st.LinkUserMemo(ideaID, x, y, on)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if changed {
		a.events.publish(ideaID)
	}
	return true, err
}

// onlyInUserMemos reports whether user memos link to the attached file and
// nothing that agents can read does. Agents then don't know of the file.
func (a *App) onlyInUserMemos(ideaID, name string) (bool, error) {
	idea, err := a.st.Idea(ideaID)
	if err != nil {
		return false, err
	}
	memos, err := a.st.CanvasMemos(ideaID)
	if err != nil {
		return false, err
	}
	url := fileURL(ideaID, name)
	links := func(text string) bool { return strings.Contains(text, url) }
	inInput := func(in store.Input) bool { return links(in.Text) }
	if slices.ContainsFunc(idea.Inputs, inInput) {
		return false, nil
	}
	found := false
	for _, m := range memos {
		switch {
		case m.User:
			found = found || links(m.Content)
		case links(m.Content) || slices.ContainsFunc(m.Questions, links) || slices.ContainsFunc(m.Inputs, inInput):
			return false, nil
		}
	}
	return found, nil
}
