package web

import (
	"strings"
	"testing"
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
