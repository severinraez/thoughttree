package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// Whatever the user does with a user memo, the control agent's next prompt says
// nothing about it.
func TestControlAgentNotToldOfUserMemos(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	roof, err := a.CreateMemo(c, "Roof", "", nil, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")

	events, cancel := a.Subscribe(idea.ID)
	defer cancel()
	changed := func(what string) {
		t.Helper()
		select {
		case <-events:
		default:
			t.Errorf("no event for: %s", what)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for len(events) > 0 {
		<-events
	}
	u, err := a.CreateUserMemo(idea.ID, store.Position{X: 500, Y: 300})
	must(err)
	changed("create")
	l, err := a.st.Layout(idea.ID)
	must(err)
	if got := l[u.ID]; got.W != userMemoWidth || got.H != userMemoHeight {
		t.Errorf("placed at %+v", got)
	}
	url, err := a.AddUpload(idea.ID, store.Attachment{Name: "secret.log", Data: []byte("x")})
	must(err)
	u, err = a.SaveUserMemo(idea.ID, u.ID, u.Version, "Zebra", "See [secret.log]("+url+")")
	must(err)
	changed("save")
	if _, err := a.SaveUserMemo(idea.ID, u.ID, 1, "Old", ""); !errors.Is(err, store.ErrConflict) {
		t.Errorf("save over a newer version: %v", err)
	}
	must(a.Link(idea.ID, roof.ID, u.ID))
	changed("link")
	must(a.Unlink(idea.ID, roof.ID, u.ID))
	changed("unlink")
	must(a.Link(idea.ID, u.ID, roof.ID))
	must(a.ArchiveMemo(idea.ID, u.ID))
	must(a.UnarchiveMemo(idea.ID, u.ID))
	must(a.DeleteFile(idea.ID, url[strings.LastIndex(url, "/")+1:]))
	if err := a.Input(idea.ID, u.ID, "", "hello", nil); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a message on a user memo: %v", err)
	}

	must(a.Input(idea.ID, "", "", "And now?", nil))
	tr := f.next(t)
	for _, s := range []string{u.ID, "Zebra", "secret", "note from the app"} {
		if strings.Contains(tr.prompt, s) {
			t.Errorf("the prompt has %q: %s", s, tr.prompt)
		}
	}
	tr.answer("ok")
}

// A deleted file that an agent's memo has too is still told.
func TestDeletedFileInBothSorts(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	url, err := a.AddUpload(idea.ID, store.Attachment{Name: "test.log", Data: []byte("x")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateMemo(c, "Tests", "[test.log]("+url+")", nil, MemoReport{Minor: true}); err != nil {
		t.Fatal(err)
	}
	u, err := a.CreateUserMemo(idea.ID, store.Position{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveUserMemo(idea.ID, u.ID, u.Version, "", "[test.log]("+url+")"); err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteFile(idea.ID, url[strings.LastIndex(url, "/")+1:]); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	if err := a.Input(idea.ID, "", "", "And now?", nil); err != nil {
		t.Fatal(err)
	}
	tr := f.next(t)
	if !strings.Contains(tr.prompt, "test.log") {
		t.Errorf("not told of the file: %s", tr.prompt)
	}
	tr.answer("ok")
}
