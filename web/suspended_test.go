package web

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

func TestSuspendedBanner(t *testing.T) {
	b := houseBackend()
	if body := get(t, Handler(b), "/ideas/i1").Body.String(); !strings.Contains(body, `id="suspended" data-live`) || strings.Contains(body, "Leave stopped") {
		t.Error("without suspended agents, the banner must be there but empty")
	}
	b.blocked = map[string]string{"s2": "The limit is reached."}
	b.agents["i1"] = []store.AgentRecord{
		{ID: "s1", Role: store.RoleSubagent, Task: "Windows", Status: store.StatusSuspended, Tools: []string{}, Queue: []store.Message{{CutOff: true}}},
		{ID: "s2", Role: store.RoleSubagent, Task: "Doors", Status: store.StatusSuspended, Queue: []store.Message{{CutOff: true}, {Text: "x"}, {Text: "y"}}},
		{ID: "c", Role: store.RoleControl, Task: "control", Status: store.StatusSuspended, Queue: []store.Message{{Text: "x"}}},
		{ID: "r", Role: store.RoleSubagent, Task: "Roof", Status: store.StatusRunning},
	}
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	_, banner, _ := strings.Cut(body, `id="suspended"`)
	banner, _, _ = strings.Cut(banner, "</section>")
	at := 0
	for _, want := range []string{
		"3 agents were not done", "also resumes the control agent", "/ideas/i1/suspended/resume", "/ideas/i1/suspended/leave",
		"Control agent", "1 message waiting", "/ideas/i1/agents/c/resume",
		"Windows", "was working", "/ideas/i1/agents/s1/leave",
		"Doors", "was working, 2 messages waiting", "disabled aria-label=\"Resume Doors\"", "The limit is reached.",
	} {
		i := strings.Index(banner[at:], want)
		if i < 0 {
			t.Fatalf("banner lacks %q after position %d:\n%s", want, at, banner)
		}
		at += i
	}
	if n := strings.Count(banner, "<form"); n != 8 || strings.Count(banner, "<form data-stay") != n {
		t.Errorf("the banner's %d forms must all have data-stay, or using them loses the drafts", n)
	}
	if strings.Contains(banner, "Roof") {
		t.Error("banner shows a running agent")
	}
}

func TestSuspendedActions(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	for _, path := range []string{"/agents/a3/resume", "/suspended/resume", "/agents/a3/leave", "/suspended/leave"} {
		if w := post(t, h, "/ideas/i1"+path, nil); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/ideas/i1" {
			t.Errorf("%s: got %d to %q", path, w.Code, w.Header().Get("Location"))
		}
	}
	want := "[i1/a3 i1/]"
	if fmt.Sprint(b.resumed) != want || fmt.Sprint(b.left) != want {
		t.Errorf("resumed %q, left %q; want %s", b.resumed, b.left, want)
	}
}
