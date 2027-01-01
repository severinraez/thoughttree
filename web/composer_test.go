package web

import (
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// The composers of the idea and of its memos have a send button with a menu
// that offers to hand over first; the one on the new-idea page, where there is
// no agent yet, has neither.
func TestSendMenu(t *testing.T) {
	h := Handler(runnerBackend(t))
	page := get(t, h, "/ideas/i1").Body.String()
	for _, id := range []string{"send-idea", "send-m1", "send-m2"} {
		if !strings.Contains(page, `popovertarget="`+id+`"`) || !strings.Contains(page, `<div id="`+id+`" popover`) {
			t.Errorf("no send menu %s", id)
		}
	}
	got, want := strings.Count(page, `name="handover" value="1"`), strings.Count(page, `data-composer="message"`)
	if got != want {
		t.Errorf("%d buttons to hand over first, want %d, one for each composer", got, want)
	}
	if strings.Contains(page, "checkbox\" name=\"handover") {
		t.Error("the page still has the checkbox")
	}
	if fresh := get(t, h, "/ideas/new").Body.String(); strings.Contains(fresh, "data-send") || strings.Contains(fresh, "handover") {
		t.Error("the new-idea page offers a handover")
	}
}

// The button to hand over shows only an icon, so it needs a name.
func TestHandOverButtonHasName(t *testing.T) {
	b := houseBackend()
	for i, a := range b.agents["i1"] {
		if a.ID == "a3" {
			b.agents["i1"][i].SessionID, b.agents["i1"][i].Tools = "s3", []string{} // it can hand over
		}
	}
	s := &server{b: b, now: time.Now, tmpl: template.Must(template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html"))}
	head, err := s.sessionHead("i1", "a3", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(head, `/handover"`) || !strings.Contains(head, `aria-label="Hand over"`) {
		t.Errorf("no named button to hand over in the head:\n%s", head)
	}
}

// The menus of the memos offer the quick replies; that of the idea does not,
// as they are about a memo.
func TestQuickReplies(t *testing.T) {
	b := runnerBackend(t)
	h := Handler(b)
	if page := get(t, h, "/ideas/i1").Body.String(); strings.Contains(page, "data-reply=") {
		t.Error("the page offers quick replies, but there are none")
	}
	w := post(t, h, "/settings/quick-replies", url.Values{"replies": {"Merge & archive\nGo on"}})
	if w.Code != http.StatusNoContent || !slices.Equal(b.quickReplies, []string{"Merge & archive", "Go on"}) {
		t.Fatalf("status %d, stored %q", w.Code, b.quickReplies)
	}
	page := get(t, h, "/ideas/i1").Body.String()
	memos := strings.Count(page, `data-composer="message"`) - 2 // the control agent, and a new memo
	if got := strings.Count(page, `data-reply="Merge &amp; archive"`); got != memos || memos == 0 {
		t.Errorf("the reply is offered %d times, want once for each of %d memos", got, memos)
	}
	if strings.Contains(page, `id="replies-idea"`) {
		t.Error("the idea's composer offers quick replies")
	}
	if !strings.Contains(page, ">Merge &amp; archive\nGo on</textarea>") {
		t.Error("the settings don't list the replies one per line")
	}
}
