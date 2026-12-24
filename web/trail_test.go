package web

import (
	"strings"
	"testing"
)

// The idea page has the place for the trail of followed links, hidden until
// trail.ts fills it, and the setting for it, on by default.
func TestTrail(t *testing.T) {
	body := get(t, Handler(houseBackend()), "/ideas/i1").Body.String()
	for _, want := range []string{`<nav id="trail" hidden`, `<input type="checkbox" data-trail-option checked`} {
		if !strings.Contains(body, want) {
			t.Errorf("the idea page lacks %s", want)
		}
	}
	if w := get(t, Handler(houseBackend()), "/static/trail.js"); w.Code != 200 {
		t.Errorf("trail.js: status %d", w.Code)
	}
}
