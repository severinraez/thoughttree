package web

import (
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func TestResetAgentsRoute(t *testing.T) {
	b := houseBackend()
	w := post(t, Handler(b), "/ideas/i1/agents/reset", nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/ideas/i1" {
		t.Errorf("got %d to %q", w.Code, w.Header().Get("Location"))
	}
	if len(b.resetAgts) != 1 || b.resetAgts[0] != "i1" {
		t.Errorf("reset %q", b.resetAgts)
	}
	w = post(t, Handler(b), "/ideas/i1/agents/a3/force-cancel", nil)
	if w.Code != http.StatusSeeOther || len(b.forced) != 1 || b.forced[0] != "i1/a3" {
		t.Errorf("force cancel: %d, %q", w.Code, b.forced)
	}
}

func TestResetButtonAndIndicator(t *testing.T) {
	b := houseBackend()
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	if !strings.Contains(body, `action="/ideas/i1/agents/reset"`) || strings.Contains(body, "data-resetting") || strings.Contains(body, "Pruning all…") {
		t.Error("idle page: no button to prune all, or it shows a reset")
	}

	b.resetting = map[string]int{"i1": 2}
	body = get(t, Handler(b), "/ideas/i1").Body.String()
	if strings.Contains(body, `action="/ideas/i1/agents/reset"`) {
		t.Error("the reset button is there during a reset")
	}
	for _, want := range []string{`id="sessions" data-live data-resetting`, "Pruning all…", "waiting for 2 agents"} {
		if !strings.Contains(body, want) {
			t.Errorf("page during reset lacks %q", want)
		}
	}

	// No agents, nothing to reset.
	b = houseBackend()
	b.agents = nil
	if body := get(t, Handler(b), "/ideas/i1").Body.String(); strings.Contains(body, "/agents/reset") {
		t.Error("reset button without agents")
	}
}

func TestPruneButtonAndRoute(t *testing.T) {
	b := houseBackend()
	if body := get(t, Handler(b), "/ideas/i1").Body.String(); strings.Contains(body, "/agents/prune") {
		t.Error("prune form with nothing to prune")
	} else if !strings.Contains(body, `id="prune-idle" disabled`) {
		t.Error("prune button not disabled with nothing to prune")
	}
	b.prunable = map[string][]string{"i1": {"a2", "a4"}}
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	for _, want := range []string{`action="/ideas/i1/agents/prune"`, "the 2 idle agents", `id="prune-idle" aria-describedby="prune-idle-list"`, `id="prune-all" aria-describedby="prune-all-list"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	b.resetting = map[string]int{"i1": 1}
	if body := get(t, Handler(b), "/ideas/i1").Body.String(); strings.Contains(body, "/agents/prune") {
		t.Error("prune button during a reset")
	}

	w := post(t, Handler(b), "/ideas/i1/agents/prune", nil)
	if w.Code != http.StatusSeeOther || len(b.pruned) != 1 || b.pruned[0] != "i1" {
		t.Errorf("prune: %d, %q", w.Code, b.pruned)
	}
	w = post(t, Handler(b), "/ideas/i1/agents/a2/prune", nil)
	if w.Code != http.StatusSeeOther || len(b.pruned) != 2 || b.pruned[1] != "i1/a2" {
		t.Errorf("prune one: %d, %q", w.Code, b.pruned)
	}
}

func TestSessionHeadPrune(t *testing.T) {
	b := houseBackend()
	b.prunable = map[string][]string{"i1": {"a2"}}
	s := &server{b: b, now: time.Now, tmpl: template.Must(template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html"))}
	h, err := s.sessionHead("i1", "a2", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h, `action="/ideas/i1/agents/a2/prune"`) {
		t.Errorf("idle agent without Prune:\n%s", h)
	}
	h, err = s.sessionHead("i1", "a3", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(h, "/prune") {
		t.Errorf("running agent with Prune:\n%s", h)
	}
}

func TestInputDuringReset(t *testing.T) {
	b := houseBackend()
	b.err = fmt.Errorf("app: input: %w", store.ErrResetting)
	w := postMessage(t, Handler(b), "/ideas/i1/inputs", "hello")
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "being pruned") {
		t.Errorf("got %d %q", w.Code, w.Body.String())
	}
}

func TestSessionHeadForceCancel(t *testing.T) {
	b := houseBackend()
	b.agents["i1"] = append(b.agents["i1"], store.AgentRecord{ID: "a5", IdeaID: "i1", Role: store.RoleSubagent, Status: store.StatusSuspended, Task: "Cut off"})
	s := &server{b: b, now: time.Now, tmpl: template.Must(template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html"))}
	head := func(agent string) string {
		t.Helper()
		h, err := s.sessionHead("i1", agent, nil)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	if h := head("a3"); !strings.Contains(h, "/agents/a3/cancel") || strings.Contains(h, "force-cancel") {
		t.Errorf("running agent outside a reset:\n%s", h)
	}
	b.resetting = map[string]int{"i1": 2}
	for _, agent := range []string{"a3", "a5"} {
		if h := head(agent); !strings.Contains(h, "/agents/"+agent+"/force-cancel") || strings.Contains(h, "/cancel\"") {
			t.Errorf("agent %s during a reset:\n%s", agent, h)
		}
	}
	if h := head("a2"); strings.Contains(h, "cancel") {
		t.Errorf("finished agent during a reset:\n%s", h)
	}
}
