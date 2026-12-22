package app

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func TestTransfersExpire(t *testing.T) {
	var ts transfers
	ts.add("old", Transfer{expires: time.Now().Add(-time.Second)})
	if _, err := ts.take("old", false); !errors.Is(err, ErrNoTransfer) {
		t.Errorf("take an expired transfer: %v", err)
	}
	ts.add("new", Transfer{expires: time.Now().Add(time.Minute)})
	if _, ok := ts.byCode["old"]; ok {
		t.Error("the expired transfer is still there")
	}
	if _, err := ts.take("new", false); err != nil {
		t.Error(err)
	}
}

func TestControlAgentMovesNoFiles(t *testing.T) {
	a, _ := newApp(t, Options{})
	if _, err := a.UploadCommand(Caller{IdeaID: "i", AgentID: "c", Role: store.RoleControl}, "/a.log", false, ""); err == nil {
		t.Error("the control agent got an upload command")
	}
}

// A file sent with a message is stored under its cleaned name, and the text
// links to it.
func TestFilesWithMessages(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("Why? [Grüße.log](ref1)", map[string]store.Attachment{"ref1": {Name: "Grüße.log", Data: []byte("hi")}})
	if err != nil {
		t.Fatal(err)
	}
	if idea.Title != "Why? Grüße.log" {
		t.Errorf("title %q", idea.Title)
	}
	tr := f.next(t)
	text := idea.Inputs[0].Text
	m := regexp.MustCompile(`^Why\? \[Grüße\.log\]\(/ideas/` + idea.ID + `/files/([0-9a-f]{8}-Gr__e\.log)\)$`).FindStringSubmatch(text)
	if m == nil || !strings.HasSuffix(tr.prompt, "\n"+text) {
		t.Fatalf("text %q, prompt %q", text, tr.prompt)
	}
	if data, err := a.File(idea.ID, m[1]); err != nil || string(data) != "hi" {
		t.Errorf("file: %q, %v", data, err)
	}
	tr.answer("ok")

	large := map[string]store.Attachment{"ref1": {Name: "a", Data: make([]byte, store.MaxFileSize+1)}}
	if err := a.Input(idea.ID, "", "", "[a](ref1)", large); !errors.Is(err, store.ErrFileSize) {
		t.Errorf("too large: %v, want ErrFileSize", err)
	}
	if idea, _ = a.Idea(idea.ID); len(idea.Inputs) != 1 {
		t.Errorf("inputs after a refused one: %+v", idea.Inputs)
	}
}

// The control agent is told of the files the user deleted, and of the memos
// that link to them, with its next prompt, once.
func TestControlAgentToldOfDeletedFiles(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	name, err := a.st.AddFile(idea.ID, "test.log", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := a.CreateMemo(c, "Tests", "See [test.log]("+fileURL(idea.ID, name)+").", nil, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	events, cancel := a.Subscribe(idea.ID)
	defer cancel()
	if err := a.DeleteFile(idea.ID, name); err != nil {
		t.Fatal(err)
	}
	select {
	case <-events:
	default:
		t.Error("no event for the deleted file")
	}
	if _, err := a.File(idea.ID, name); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the file is still there: %v", err)
	}
	if err := a.DeleteFile(idea.ID, name); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	ctl.answer("ok")
	for i, want := range []int{1, 0} {
		waitStatus(t, a, idea.ID, c.AgentID, store.StatusIdle)
		if err := a.Input(idea.ID, "", "", "more", nil); err != nil {
			t.Fatal(err)
		}
		ctl = f.next(t)
		if got := strings.Count(ctl.prompt, "\n- "+name+", linked in "+m.ID+` "Tests"`+"\n"); got != want {
			t.Errorf("prompt %d names the file %d times, want %d: %q", i+1, got, want, ctl.prompt)
		}
		ctl.answer("ok")
	}
}
