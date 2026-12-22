package web

import (
	"html/template"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// The tooltip names the model chosen for an agent, and nothing without one.
func TestSessionHeadModel(t *testing.T) {
	tmpl := template.Must(template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html"))
	for _, model := range []string{"", "haiku"} {
		var b strings.Builder
		v := newAgentView(store.AgentRecord{ID: "a1", Role: store.RoleSubagent, Task: "t", Model: model}, nil, 1000)
		if err := tmpl.ExecuteTemplate(&b, "session-head", sessionHead{Agent: v, IdeaID: "i1"}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(b.String(), ">haiku</span>"); got != (model != "") {
			t.Errorf("model %q: shown = %v", model, got)
		}
	}
}
