package web

import (
	"strings"
	"testing"
)

// The script of the lock runs before the bar shows, so that a locked one doesn't
// slide in when the page is loaded.
func TestBarLock(t *testing.T) {
	body := get(t, Handler(houseBackend()), "/ideas/i1").Body.String()
	script := strings.Index(body, `<script src="/static/barlock.js"></script>`)
	bar := strings.Index(body, `id="agent-bar"`)
	if script < 0 || bar < script {
		t.Errorf("the script is at %d, the bar at %d", script, bar)
	}
	if !strings.Contains(body, `id="bar-lock" role="switch"`) {
		t.Error("no switch to lock the bar")
	}
	if w := get(t, Handler(houseBackend()), "/static/barlock.js"); w.Code != 200 || strings.Contains(w.Body.String(), "export") {
		t.Errorf("barlock.js: status %d, or it is a module", w.Code)
	}
}
