package app

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

var inputIDs = regexp.MustCompile(`\[input [0-9a-f]{8} `)

// anonInputs replaces the random IDs in input headers by "ID".
func anonInputs(s string) string { return inputIDs.ReplaceAllString(s, "[input ID ") }

func TestDelegateInputsByID(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("What does a house need?", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	first := inputIDs.FindString(ctl.prompt)
	if first == "" {
		t.Fatalf("no input ID in %q", ctl.prompt)
	}
	firstID := strings.Fields(first)[1]
	m, err := a.CreateMemo(c, "List", "- balcony", nil, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	if err := a.Input(idea.ID, m.ID, "balcony", "research alternatives\n![door](/x.png)", nil); err != nil {
		t.Fatal(err)
	}
	ctl = f.next(t)
	got, err := a.GetMemo(c, m.ID)
	if err != nil {
		t.Fatal(err)
	}
	secondID := got.Inputs[0].ID
	if !strings.HasPrefix(ctl.prompt, "[input "+secondID+" on memo ") {
		t.Fatalf("header = %q; want input %s", ctl.prompt, secondID)
	}

	for _, s := range []Spawn{{Task: "x"}, {Task: "x", Inputs: []string{"deadbeef"}, Note: "n"}} {
		if _, err := a.SpawnAgent(c, s); err == nil {
			t.Errorf("spawn %+v succeeded", s)
		}
	}
	id, err := a.SpawnAgent(c, Spawn{Task: "t", Inputs: []string{secondID, firstID, secondID}, Note: "Return options.", MemoID: m.ID})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	sub := f.next(t)
	want := fmt.Sprintf("[input %s on memo %s \"List\", about \"balcony\"]\nresearch alternatives\n![door](/x.png)\n\n"+
		"[input %s on the idea]\nWhat does a house need?\n\n"+
		"[note from the control agent]\nReturn options.\n\n"+
		"(This task concerns memo %s \"List\"; read it with get_memo if you need it.)", secondID, m.ID, firstID, m.ID)
	if sub.prompt != want {
		t.Errorf("prompt = %q\nwant %q", sub.prompt, want)
	}
	sub.answer("done")
	ctl = f.next(t)

	if err := a.SendToAgent(c, id, []string{firstID}, "", false); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	sub = f.next(t)
	if want := "[input " + firstID + " on the idea]\nWhat does a house need?"; sub.prompt != want {
		t.Errorf("send prompt = %q, want %q", sub.prompt, want)
	}
	sub.answer("done")
	f.next(t).answer("ok")
	if err := a.SendToAgent(c, id, nil, " ", false); err == nil {
		t.Error("empty send succeeded")
	}
}
