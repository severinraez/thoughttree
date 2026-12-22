package web

import (
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

func (f *fakeBackend) IdeaEffort(ideaID string) (store.IdeaEffort, error) {
	return store.IdeaEffort{Control: "medium", Subagent: "high"}, nil
}

func (f *fakeBackend) SetIdeaEffort(ideaID, role, level string) error {
	f.efforts = append(f.efforts, fmt.Sprintf("%s/%s=%s", ideaID, role, level))
	return nil
}

func (f *fakeBackend) SetAgentEffort(ideaID, agentID, level string) error {
	f.efforts = append(f.efforts, fmt.Sprintf("%s/agent %s=%s", ideaID, agentID, level))
	return nil
}

func TestSetEffort(t *testing.T) {
	b := runnersBackend(t)
	h := Handler(b)
	page := get(t, h, "/ideas/i1").Body.String()
	for _, want := range []string{`name="subagent" value="high" checked`, `name="control" value="medium" checked`} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, tc := range []struct {
		path string
		form url.Values
		code int
		want string // what is set
	}{
		{"/ideas/i1/settings/effort", url.Values{"role": {"subagent"}, "effort": {"max"}}, http.StatusNoContent, "i1/subagent=max"},
		{"/ideas/i1/settings/effort", url.Values{"role": {"control"}, "effort": {"low"}}, http.StatusNoContent, "i1/control=low"},
		{"/ideas/i1/settings/effort", url.Values{"role": {"control"}, "effort": {"huge"}}, http.StatusBadRequest, ""},
		{"/ideas/i1/settings/effort", url.Values{"effort": {"low"}}, http.StatusBadRequest, ""},
		{"/ideas/i1/agents/a2/effort", url.Values{"effort": {"xhigh"}}, http.StatusSeeOther, "i1/agent a2=xhigh"},
		{"/ideas/i1/agents/a2/effort", url.Values{"effort": {""}}, http.StatusSeeOther, "i1/agent a2="},
		{"/ideas/i1/agents/a2/effort", url.Values{"effort": {"huge"}}, http.StatusBadRequest, ""},
	} {
		b.efforts = nil
		if w := post(t, h, tc.path, tc.form); w.Code != tc.code {
			t.Errorf("%s %v: status %d, want %d", tc.path, tc.form, w.Code, tc.code)
		}
		if got := strings.Join(b.efforts, " "); got != tc.want {
			t.Errorf("%s %v set %q, want %q", tc.path, tc.form, got, tc.want)
		}
	}
}

// The tooltip shows the level that counts, and marks it in the menu if it is
// the agent's own. A control agent that has handed over has no menu.
func TestSessionHeadEffort(t *testing.T) {
	s := &server{tmpl: template.Must(template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html"))}
	for _, tc := range []struct {
		name       string
		rec        store.AgentRecord
		has, lacks []string
	}{
		{"own", store.AgentRecord{Role: store.RoleSubagent, Effort: "xhigh", DefaultEffort: "high"},
			[]string{`aria-label="Effort: xhigh"`, `value="xhigh" aria-pressed="true"`, `value="" aria-pressed="false"`, "(high)"}, nil},
		{"the idea's", store.AgentRecord{Role: store.RoleSubagent, DefaultEffort: "high"},
			[]string{`aria-label="Effort: high"`, `value="high" aria-pressed="false"`, `value="" aria-pressed="true"`}, nil},
		{"control", store.AgentRecord{Role: store.RoleControl, Status: store.StatusIdle, DefaultEffort: "low"},
			[]string{`value="low" aria-pressed="true"`}, []string{"Use the idea's setting"}},
		{"former control", store.AgentRecord{Role: store.RoleControl, Status: store.StatusFinished, DefaultEffort: "low"},
			[]string{">low</span>"}, []string{"data-effort-menu"}},
	} {
		tc.rec.ID = "a1"
		head, err := s.execute("session-head", sessionHead{Agent: newAgentView(tc.rec, 1000), IdeaID: "i1"})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range tc.has {
			if !strings.Contains(head, want) {
				t.Errorf("%s: head lacks %q:\n%s", tc.name, want, head)
			}
		}
		for _, no := range tc.lacks {
			if strings.Contains(head, no) {
				t.Errorf("%s: head has %q", tc.name, no)
			}
		}
	}
}
