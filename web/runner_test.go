package web

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// twoRunners configures host and devvm (pink) and an unused lab runner.
func twoRunners(t *testing.T) *runners.Config {
	t.Helper()
	cfg, err := runners.Parse([]byte(`{"runners": {
		"devvm": {"type": "ssh", "color": "pink", "start": ["/bin/true"], "connect": ["/bin/true"]},
		"lab":   {"type": "ssh", "color": "lime", "start": ["/bin/true"], "connect": ["/bin/true"]}
	}}`), "/home/u")
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// runnerBackend is houseBackend with runners: the idea allows host and devvm,
// default devvm, and memo m2 was written on devvm.
func runnerBackend(t *testing.T) *fakeBackend {
	b := houseBackend()
	b.runners = twoRunners(t)
	b.ideas[0].Runners = store.IdeaRunners{Allowed: []string{"host", "devvm"}, Default: "devvm"}
	b.memos["i1"][1].Runner = "devvm"
	return b
}

// selectOf returns the runner select with the given id in the page, from its
// tag to its end.
func selectOf(t *testing.T, page, id string) string {
	t.Helper()
	m := regexp.MustCompile(`(?s)<select id="` + id + `-select".*?</select>`).FindString(page)
	if m == "" {
		t.Fatalf("no select %s in the page", id)
	}
	return m
}

func selected(sel string) string {
	m := regexp.MustCompile(`<option value="([^"]+)"[^>]*\sselected>`).FindStringSubmatch(sel)
	if m == nil {
		return ""
	}
	return m[1]
}

func TestRunnerSelects(t *testing.T) {
	page := get(t, Handler(runnerBackend(t)), "/ideas/i1").Body.String()

	// Memo m1 was written by the control agent: host.
	m1 := selectOf(t, page, "runner-m1")
	if got := selected(m1); got != "host" {
		t.Errorf("m1 preset = %q, want host", got)
	}
	// Not data-once: the choice stays after sending.
	if !strings.Contains(m1, `name="runner"`) || strings.Contains(m1, "data-once") || strings.Contains(m1, "form=") {
		t.Errorf("m1 select = %s", m1)
	}
	// Only the allowed runners, in the configuration's order, with their colours.
	if !strings.Contains(m1, `<option value="host" data-color="text-sky-700"`) || !strings.Contains(m1, `<option value="devvm" data-color="text-pink-700"`) || strings.Contains(m1, `value="lab"`) {
		t.Errorf("m1 options = %s", m1)
	}
	if got := selected(selectOf(t, page, "runner-m2")); got != "devvm" {
		t.Errorf("m2 preset = %q, want devvm", got)
	}
	if tag, _, _ := strings.Cut(selectOf(t, page, "runner-m2"), ">"); !strings.Contains(tag, " text-pink-700\"") {
		t.Errorf("m2 is not pink: %s", tag)
	}

	// The idea composer's, in the session bar, is for one message.
	idea := selectOf(t, page, "runner-idea")
	if got := selected(idea); got != "devvm" {
		t.Errorf("idea preset = %q, want the default devvm", got)
	}
	if !strings.Contains(idea, "data-once") {
		t.Errorf("idea select = %s", idea)
	}
	// It must stand in its form to be sent with the message.
	_, form, _ := strings.Cut(page, `<form id="idea-composer"`)
	if form, _, _ = strings.Cut(form, "</form>"); !strings.Contains(form, `<select id="runner-idea-select"`) {
		t.Error("the idea select is not in the idea composer")
	}
	// Without a visible label, the selects explain themselves.
	for _, sel := range []string{m1, idea} {
		if !strings.Contains(sel, `aria-label="Runner"`) || !strings.Contains(sel, `title="Runner: `) {
			t.Errorf("no name or explanation: %s", sel)
		}
	}
}

func TestRunnerSelectsHiddenWithOneRunner(t *testing.T) {
	for name, b := range map[string]*fakeBackend{
		"no runners.json": houseBackend(),
		"one allowed": func() *fakeBackend {
			b := runnerBackend(t)
			b.ideas[0].Runners = store.IdeaRunners{Allowed: []string{"devvm"}, Default: "devvm"}
			return b
		}(),
	} {
		page := get(t, Handler(b), "/ideas/i1").Body.String()
		if strings.Contains(page, "data-runner ") || strings.Contains(page, `name="runner"`) {
			t.Errorf("%s: the page has a runner select", name)
		}
		// The rows are there, empty, so that a live update can fill them.
		for _, id := range []string{"runner-m1", "runner-idea"} {
			if !strings.Contains(page, `id="`+id+`" data-live`) {
				t.Errorf("%s: no row %s", name, id)
			}
		}
	}
}

func TestRunnerSelectMemoRunnerNoLongerAllowed(t *testing.T) {
	b := runnerBackend(t)
	b.ideas[0].Runners = store.IdeaRunners{Allowed: []string{"host", "lab"}, Default: "lab"}
	page := get(t, Handler(b), "/ideas/i1").Body.String()
	if got := selected(selectOf(t, page, "runner-m2")); got != "lab" {
		t.Errorf("m2 preset = %q, want the default lab", got)
	}
}

func TestInputRunner(t *testing.T) {
	b := runnerBackend(t)
	h := Handler(b)
	for _, form := range []url.Values{
		{"text": {"build it"}, "memo": {"m1"}, "runner": {"devvm"}},
		{"text": {"look it up"}, "runner": {"host"}, "handover": {"1"}},
		{"text": {"no choice"}, "memo": {"m3"}},
	} {
		if w := post(t, h, "/ideas/i1/inputs", form); w.Code != http.StatusNoContent {
			t.Errorf("%v: %d %s", form, w.Code, w.Body)
		}
	}
	if want := []string{"devvm", "host", ""}; !slices.Equal(b.inputRunners, want) {
		t.Errorf("runners = %q, want %q", b.inputRunners, want)
	}
	if b.inputs[1] != "i1//handover/look it up" {
		t.Errorf("handover input = %q", b.inputs[1])
	}

	// A runner the idea does not allow is refused, with a notice for the box.
	w := post(t, h, "/ideas/i1/inputs", url.Values{"text": {"x"}, "memo": {"m1"}, "runner": {"lab"}})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("lab: %d %s", w.Code, w.Body)
	}
	body := w.Body.String()
	if !strings.HasPrefix(body, `Not sent: runner "lab" is not one of the runners this idea allows: host, devvm.`) || !strings.Contains(body, "Reload the page") {
		t.Errorf("notice = %q", body)
	}
	if len(b.inputs) != 3 {
		t.Errorf("inputs = %q", b.inputs)
	}
}

func TestRunnerChoices(t *testing.T) {
	cfg := twoRunners(t)
	c := newRunnerChoices(cfg, []string{"host", "devvm"}, "")
	// The default is not configured: the idea's work goes to the first.
	if s := c.forIdea(); s.Preset != "host" || !s.Once {
		t.Errorf("forIdea = %+v", s)
	}
	if s := c.forMemo("m", "lab"); s.Preset != "host" {
		t.Errorf("forMemo(lab) = %+v", s)
	}
	if s := c.forMemo("m", ""); s.Preset != "host" || s.Text() != "text-sky-700" {
		t.Errorf("forMemo(host) = %+v", s)
	}
	if c := newRunnerChoices(cfg, []string{"devvm"}, "devvm"); c.forMemo("m", "devvm").Options != nil {
		t.Error("one runner: there should be nothing to choose")
	}
}

// The agent chips name the runner of a subagent, also once its record is
// gone, and stay in a memo's reply when the agent is done.
func TestChipRunner(t *testing.T) {
	cfg := twoRunners(t)
	agents := map[string]store.AgentRecord{
		"c":  {ID: "c", Role: store.RoleControl, Status: store.StatusRunning},
		"s":  {ID: "s", Role: store.RoleSubagent, Task: "Doors", Runner: "devvm", Status: store.StatusRunning},
		"h":  {ID: "h", Role: store.RoleSubagent, Task: "Windows"},
		"tt": {ID: "tt", Role: store.RoleCLI, Task: "shop"},
	}
	sub := func(id string) run { return run{agentID: id, role: store.RoleSubagent} }
	pruned, unlisted, helper := sub("gone"), sub("gone"), sub("s")
	pruned.task, pruned.runner = "Roof", "devvm"
	unlisted.task, unlisted.runner = "Roof", "old"
	helper.helper, helper.helperTask = "h1", "Prices"
	for _, tt := range []struct {
		name                     string
		run                      run
		label, runner, text, dot string
	}{
		{"working", sub("s"), "Doors", "devvm", "text-pink-700", "bg-pink-500"},
		{"on host", sub("h"), "Windows", "host", "text-sky-700", "bg-sky-500"},
		{"helper", helper, "Doors", "devvm", "text-pink-700", "bg-pink-500"},
		{"pruned", pruned, "Roof", "devvm", "text-pink-700", "bg-pink-500"},
		{"runner not configured", unlisted, "Roof", "old", unconfigured.Text, unconfigured.Active},
		{"from before", sub("gone"), "Former agent", "", "", "bg-sky-500"},
		{"control agent", run{agentID: "c", role: store.RoleControl}, "Control agent", "", "", "bg-sky-500"},
		{"CLI session", run{agentID: "tt", role: store.RoleCLI}, "shop", "", "", "bg-sky-500"},
	} {
		c := chipOf(tt.run, agents, cfg)
		var l runnerLabel
		if c.Runner != nil {
			l = *c.Runner
		}
		if c.Label != tt.label || l.Name != tt.runner || l.Color.Text != tt.text || c.Dot != tt.dot {
			t.Errorf("%s: %q on %q (%s), dot %s", tt.name, c.Label, l.Name, l.Color.Text, c.Dot)
		}
	}
	if c := chipOf(sub("s"), agents, runners.Default()); c.Runner != nil || c.Dot != "bg-sky-500" {
		t.Errorf("only host configured: %+v", c)
	}
}

func TestChipStaysInMemo(t *testing.T) {
	b := runnerBackend(t)
	m := &b.memos["i1"][0]
	m.Inputs = []store.Input{{ID: "in1", Text: "which doors?", Time: time.Now().Add(-time.Hour)}}
	b.activities = []store.Activity{{Time: time.Now(), MemoID: m.ID, Kind: store.ActivityUpdated, AgentID: "gone", Role: store.RoleSubagent,
		Task: "Doors", Runner: "devvm", Inputs: []string{"in1"}, Notes: []store.ChangeNote{{Note: "Oak"}}}}
	page := get(t, Handler(b), "/ideas/i1").Body.String()
	_, card, _ := strings.Cut(page, `<article id="`+m.ID+`"`)
	card, _, _ = strings.Cut(card, "</article>")
	for _, want := range []string{`<span class="truncate">Doors</span>`, `class="shrink-0 font-medium text-pink-700">devvm</span>`} {
		if !strings.Contains(card, want) {
			t.Errorf("the memo has no %s", want)
		}
		if n := strings.Count(page, want); n != 3 { // the memo, and the input and the change in the sidebar
			t.Errorf("%d× %s, want 3", n, want)
		}
	}
}
