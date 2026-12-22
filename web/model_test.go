package web

import (
	"html/template"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// The tooltip names the model that answered an agent, or the one it is set to
// use until then.
func TestSessionHeadModel(t *testing.T) {
	tmpl := template.Must(template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html"))
	for _, tc := range []struct{ model, used, want string }{
		{"haiku", "", ">haiku</span>"},
		{"haiku", "claude-haiku-5-5", "(set to use haiku)\" class=\"shrink-0\">claude-haiku-5-5</span>"},
	} {
		var b strings.Builder
		v := newAgentView(store.AgentRecord{ID: "a1", Role: store.RoleSubagent, Task: "t", Model: tc.model, UsedModel: tc.used}, nil, 1000)
		if err := tmpl.ExecuteTemplate(&b, "session-head", sessionHead{Agent: v, IdeaID: "i1"}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(b.String(), tc.want) {
			t.Errorf("head of %+v lacks %q:\n%s", tc, tc.want, b.String())
		}
	}
}
