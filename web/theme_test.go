package web

import (
	"strings"
	"testing"
)

// Every page loads the script that sets light or dark mode, before the
// stylesheets and not as a module, so that a dark page doesn't flash up white.
func TestThemeScript(t *testing.T) {
	for _, path := range []string{"/ideas/i1", "/ideas/new"} {
		body := get(t, Handler(houseBackend()), path).Body.String()
		script := strings.Index(body, `<script src="/static/theme.js"></script>`)
		if css := strings.Index(body, `rel="stylesheet"`); script < 0 || script > css {
			t.Errorf("%s: theme script at %d, first stylesheet at %d", path, script, css)
		}
	}
	if w := get(t, Handler(houseBackend()), "/static/theme.js"); w.Code != 200 || strings.Contains(w.Body.String(), "export") {
		t.Errorf("theme.js: status %d, or it is a module", w.Code)
	}
}

func TestThemeSwitch(t *testing.T) {
	body := get(t, Handler(houseBackend()), "/ideas/i1").Body.String()
	for _, v := range []string{"System", "Light", "Dark"} {
		if !strings.Contains(body, `name="theme" value="`+v+`" data-theme-option`) {
			t.Errorf("the settings lack the choice %s", v)
		}
	}
}
