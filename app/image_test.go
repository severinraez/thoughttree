package app

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"regexp"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

func testPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestTitle(t *testing.T) {
	for _, tt := range []struct{ text, want string }{
		{"What does a house need?", "What does a house need?"},
		{"What does a house need?\\\nA door?", "What does a house need?"},
		{"**What** does a *house* `need`?\n\nA door?", "What does a house need?"},
		{"- a door\n- a window", "a door"},
		{"1. a door", "a door"},
		{"> a door\\\n> a window", "a door"},
		{"# Plans", "Plans"},
		{"```\n\nfunc main() {\n}\n```", "func main() {"},
		{`1 < 2 \& 3 \*4\* &#97;b \&amp; "c"`, `1 < 2 & 3 *4* ab &amp; "c"`},
		{"See <https://example.com/a_b> and [the plans](https://example.com)", "See https://example.com/a_b and the plans"},
		{"![sketch](/ideas/1/images/2.png)\n\nWhat is this?", "What is this?"},
		{"![sketch](/ideas/1/images/2.png) What is this?", "What is this?"},
		{"![sketch](/ideas/1/images/2.png)", "Image"},
		{strings.Repeat("ä", 81), strings.Repeat("ä", 79) + "…"},
	} {
		if got := title(tt.text); got != tt.want {
			t.Errorf("title(%q) = %q, want %q", tt.text, got, tt.want)
		}
	}
}

// Images are stored with the idea, and the text that is stored and sent to the
// agent has their URLs in place of the placeholders.
func TestImagesWithMessages(t *testing.T) {
	a, f := newApp(t, Options{})
	data := testPNG(t)
	idea, err := a.StartIdea("Two doors: ![a](ref1) ![b](ref2)", map[string]store.Attachment{"ref1": {Data: data}, "ref2": {Data: data}})
	if err != nil {
		t.Fatal(err)
	}
	check := func(text, prompt string, images int) {
		t.Helper()
		if !strings.HasSuffix(prompt, "\n"+text) {
			t.Errorf("prompt %q does not end in the stored text %q", prompt, text)
		}
		urls := regexp.MustCompile(`/ideas/`+idea.ID+`/images/([0-9a-f]{8}\.png)\)`).FindAllStringSubmatch(text, -1)
		if len(urls) != images || strings.Contains(text, "ref") {
			t.Fatalf("text %q, want %d image URLs", text, images)
		}
		for _, u := range urls {
			if img, err := a.Image(idea.ID, u[1]); err != nil || !bytes.Equal(img.Data, data) {
				t.Errorf("image %s: %d bytes, %v", u[1], len(img.Data), err)
			}
		}
	}
	if idea.Title != "Two doors:" {
		t.Errorf("title %q", idea.Title)
	}
	tr := f.next(t)
	check(idea.Inputs[0].Text, tr.prompt, 2)
	tr.answer("ok")

	if err := a.Input(idea.ID, "", "", "![c](ref3)", map[string]store.Attachment{"ref3": {Data: data}}); err != nil {
		t.Fatal(err)
	}
	if idea, err = a.Idea(idea.ID); err != nil {
		t.Fatal(err)
	}
	tr = f.next(t)
	check(idea.Inputs[1].Text, tr.prompt, 1)
	tr.answer("ok")
}

// A message with a bad image is refused as a whole.
func TestBadImageStoresNothing(t *testing.T) {
	a, f := newApp(t, Options{})
	bad := map[string]store.Attachment{"ref1": {Data: testPNG(t)}, "ref2": {Data: []byte("<svg/>")}}
	if _, err := a.StartIdea("![a](ref1) ![b](ref2)", bad); !errors.Is(err, store.ErrImageType) {
		t.Errorf("start idea: %v, want ErrImageType", err)
	}
	if ideas, _ := a.Ideas(); len(ideas) != 1 || len(ideas[0].Inputs) > 0 || !ideas[0].Untitled {
		t.Errorf("stored %+v, want only an empty idea", ideas)
	}

	idea, err := a.StartIdea("House", nil)
	if err != nil {
		t.Fatal(err)
	}
	f.next(t).answer("ok")
	large := map[string]store.Attachment{"ref1": {Data: append(testPNG(t), make([]byte, store.MaxImageSize)...)}}
	if err := a.Input(idea.ID, "", "", "![a](ref1)", large); !errors.Is(err, store.ErrImageSize) {
		t.Errorf("input: %v, want ErrImageSize", err)
	}
	if idea, err = a.Idea(idea.ID); err != nil || len(idea.Inputs) != 1 {
		t.Errorf("inputs after a refused one: %+v, %v", idea.Inputs, err)
	}
}
