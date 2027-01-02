package web

import (
	"errors"
	"fmt"
	"html/template"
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

// testColors returns the colours runners.json gives host, devvm and lab
// (sky, pink, violet), and a fourth runner's (lime).
func testColors(t *testing.T) []runners.Color {
	t.Helper()
	cfg, err := runners.Parse([]byte(`{"runners": {
		"devvm": {"type": "ssh", "start": ["s"], "connect": ["c"]},
		"lab": {"type": "ssh", "start": ["s"], "connect": ["c"]},
		"fourth": {"type": "ssh", "start": ["s"], "connect": ["c"]}}}`), "/home/u")
	if err != nil {
		t.Fatal(err)
	}
	var cs []runners.Color
	for _, r := range cfg.Runners() {
		cs = append(cs, r.Color)
	}
	return cs
}

// legendBackend returns a fake with three runners: host, devvm (connected)
// and lab (stopped, no agents). The devvm agents are running, waiting for
// their runner, finished and failed; host has a control agent and a running
// subagent.
func legendBackend(t *testing.T) *fakeBackend {
	t.Helper()
	cs := testColors(t)
	now := time.Now()
	agent := func(id, runner, status string, age int) store.AgentRecord {
		return store.AgentRecord{ID: id, IdeaID: "i1", Role: store.RoleSubagent, Status: status, Task: id, Runner: runner,
			Updated: now.Add(-time.Duration(age) * time.Minute)}
	}
	waiting := agent("waiting", "devvm", store.StatusRunning, 1)
	waiting.Waiting = true
	return &fakeBackend{
		ideas: []store.Idea{{ID: "i1", Title: "Idea"}},
		agents: map[string][]store.AgentRecord{"i1": {
			{ID: "control", IdeaID: "i1", Role: store.RoleControl, Status: store.StatusRunning},
			agent("hostrun", "", store.StatusRunning, 2),
			agent("vmrun", "devvm", store.StatusRunning, 3),
			waiting,
			agent("vmdone", "devvm", store.StatusFinished, 4),
			agent("vmfail", "devvm", store.StatusFailed, 5),
			agent("vmidle", "devvm", store.StatusIdle, 6),
		}},
		legend: map[string][]runners.IdeaRunner{"i1": {
			{Name: "host", Color: cs[0], Host: true, Configured: true, Allowed: true, Running: 1},
			{Name: "devvm", Description: "the VM", Color: cs[1], Configured: true, Allowed: true, Default: true, Stoppable: true, Running: 2,
				Status: runners.Status{State: runners.StateConnected, Version: "tt-abc", ClaudeVersion: "2.1.353 (Claude Code)"}},
			{Name: "lab", Color: cs[2], Configured: true, Allowed: true, Stoppable: true, Status: runners.Status{State: runners.StateStopped}},
		}},
	}
}

// circle returns the HTML of an agent's circle in the bar.
func circle(t *testing.T, body, id string) string {
	t.Helper()
	_, c, ok := strings.Cut(body, `id="session-`+id+`"`)
	if !ok {
		t.Fatalf("no circle for %s", id)
	}
	c, _, _ = strings.Cut(c, "</button>")
	return c
}

// count returns the HTML of the circle that counts the inactive agents, with
// only host.
func count(t *testing.T, body string) string {
	t.Helper()
	_, c, ok := strings.Cut(body, `id="inactive-of-"`)
	if !ok {
		t.Fatal("no circle for the inactive agents")
	}
	c, _, _ = strings.Cut(c, "</button>")
	return c
}

// classes returns the class attributes of the circle's arc and of its inner
// circle.
func classes(t *testing.T, c string) (arc, inner string) {
	t.Helper()
	_, a, _ := strings.Cut(c, "data-fill")
	_, a, _ = strings.Cut(a, `class="`)
	arc, _, _ = strings.Cut(a, `"`)
	_, in, _ := strings.Cut(c, `<span class="relative flex size-9 items-center justify-center rounded-full `)
	inner, _, _ = strings.Cut(in, `"`)
	return arc, inner
}

// legend returns the HTML of the agent bar's agents and runners.
func legend(t *testing.T, body string) string {
	t.Helper()
	_, l, ok := strings.Cut(body, `id="sessions"`)
	if !ok {
		t.Fatal("no agents element")
	}
	l, _, _ = strings.Cut(l, `id="agent-tools"`)
	return l
}

// Each agent's circle is in its runner's colour: full while it runs, pale
// otherwise, dashed while it waits for its runner. The arc shows the status:
// in the runner's colour while running, and finished and failed differ only
// by it.
func TestAgentBarByRunner(t *testing.T) {
	b := legendBackend(t)
	for i := range b.agents["i1"] {
		b.agents["i1"][i].Context = 100_000 // every circle gets a filled arc
	}
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	for id, want := range map[string]struct{ arc, inner string }{
		"control": {"stroke-sky-500", "animate-breathe text-white motion-reduce:animate-none bg-sky-500"},
		"hostrun": {"stroke-sky-500", "animate-breathe text-white motion-reduce:animate-none bg-sky-500"},
		"vmrun":   {"stroke-pink-500", "animate-breathe text-white motion-reduce:animate-none bg-pink-500"},
		"waiting": {"stroke-pink-500", "border-2 border-dashed bg-surface border-pink-500 text-pink-700"},
		"vmdone":  {"stroke-emerald-500", "bg-pink-200 text-pink-900"},
		"vmfail":  {"stroke-red-400", "bg-pink-200 text-pink-900"},
		"vmidle":  {"stroke-stone-400", "bg-pink-200 text-pink-900"},
	} {
		arc, inner := classes(t, circle(t, body, id))
		if arc != want.arc || inner != want.inner {
			t.Errorf("%s: arc %q, circle %q; want %q, %q", id, arc, inner, want.arc, want.inner)
		}
	}
	if c := circle(t, body, "waiting"); !strings.Contains(c, "waiting for runner devvm to start, on devvm") {
		t.Errorf("waiting agent's label: %s", c)
	}
	if c := circle(t, body, "vmdone"); strings.Contains(c, "bg-red") || strings.Contains(c, "text-red") || strings.Contains(c, "bg-emerald") {
		t.Errorf("finished agent tinted beyond its arc: %s", c)
	}
}

// The running agents are grouped by runner, followed by a circle that counts the
// runner's other agents, and by the runner's entry. Runners without agents come
// last, and the control agent is in no group. The other agents are in a list of
// their own in the same group, hidden at first.
func TestAgentsGroupedByRunner(t *testing.T) {
	_, all, _ := strings.Cut(get(t, Handler(legendBackend(t)), "/ideas/i1").Body.String(), `id="sessions"`)
	all, _, _ = strings.Cut(all, `id="session-tip"`)
	var got []string
	for _, m := range regexp.MustCompile(`aria-label="(Agents on \w+|Runners without agents|\d+ inactive agents? on \w+|Inactive agents on \w+)"|id="(session-\w+|runner-tip-\w+)"`).FindAllStringSubmatch(all, -1) {
		got = append(got, m[1]+m[2])
	}
	want := []string{
		"Agents on host", "session-hostrun", "runner-tip-host",
		"Agents on devvm", "session-waiting", "session-vmrun", "3 inactive agents on devvm",
		"Inactive agents on devvm", "session-vmdone", "session-vmfail", "session-vmidle", "runner-tip-devvm",
		"Runners without agents", "runner-tip-lab",
	}
	if !slices.Equal(got, want) {
		t.Errorf("bar shows\n%q, want\n%q", got, want)
	}
}

// Without runners other than host, the bar names no runner, and everything is in
// host's colour: full for running agents, pale for the others, for the circle
// that counts them and for their dots in the prune lists.
func TestAgentBarHostOnly(t *testing.T) {
	b := legendBackend(t)
	b.legend = nil
	for i := range b.agents["i1"] {
		b.agents["i1"][i].Runner, b.agents["i1"][i].Waiting = "", false
		b.agents["i1"][i].Context = 100_000
	}
	body := get(t, Handler(b), "/ideas/i1").Body.String()
	if strings.Contains(body, `id="runner-tip-`) || strings.Contains(body, `aria-label="Agents on `) {
		t.Errorf("legend shown without runners:\n%s", legend(t, body))
	}
	for id, want := range map[string]struct{ arc, inner string }{
		"vmrun":  {"stroke-sky-500", "animate-breathe text-white motion-reduce:animate-none bg-sky-500"},
		"vmdone": {"stroke-emerald-500", "bg-sky-200 text-sky-900"},
		"vmfail": {"stroke-red-400", "bg-sky-200 text-sky-900"},
		"vmidle": {"stroke-stone-400", "bg-sky-200 text-sky-900"},
	} {
		arc, inner := classes(t, circle(t, body, id))
		if arc != want.arc || inner != want.inner {
			t.Errorf("%s: arc %q, circle %q; want %q, %q", id, arc, inner, want.arc, want.inner)
		}
	}
	if c := count(t, body); !strings.Contains(c, `<span class="size-9 rounded-full bg-sky-200">`) {
		t.Errorf("the circle that counts the inactive agents:\n%s", c)
	}
	_, lists, _ := strings.Cut(body, `data-prune-list="all"`)
	if !strings.Contains(lists, "rounded-full bg-sky-200") || strings.Contains(lists, "rounded-full bg-stone-300") {
		t.Errorf("dots in the prune list:\n%.2000s", lists)
	}
	if strings.Contains(body, ", on host") {
		t.Error("circles name the runner without runners")
	}
}

// The legend lists every runner it gets, also one without agents, each with
// its name in its colour, state, versions and, except for host, a Stop button that asks
// first.
func TestRunnerLegend(t *testing.T) {
	b := legendBackend(t)
	b.legend["i1"][2].Status = runners.Status{State: runners.StateError, Err: "runner lab: connect: port 8080 in use in the VM: free it, then spawn again"}
	l := legend(t, get(t, Handler(b), "/ideas/i1").Body.String())

	var names []string
	for _, part := range strings.Split(l, `id="runner-tip-`)[1:] {
		name, _, _ := strings.Cut(part, `"`)
		names = append(names, name)
	}
	if fmt.Sprint(names) != "[host devvm lab]" {
		t.Errorf("legend lists %v, want [host devvm lab]", names)
	}
	host, devvm, lab := entry(l, "host"), entry(l, "devvm"), entry(l, "lab")
	for name, e := range map[string]string{"host": host, "devvm": devvm, "lab": lab} {
		col := map[string]string{"host": "sky", "devvm": "pink", "lab": "violet"}[name]
		if !strings.Contains(e, `text-`+col+`-700">`+name) {
			t.Errorf("%s: name not in %s:\n%s", name, col, e)
		}
	}
	if !strings.Contains(host, "this machine") || strings.Contains(host, "Stop runner") {
		t.Errorf("host entry:\n%s", host)
	}
	for _, want := range []string{"connected", "the VM", "default", "tt-abc", "2.1.353 (Claude Code)", "2 agents running",
		`action="/ideas/i1/runners/devvm/stop"`,
		`data-confirm="Stop runner devvm? This runs its stop command (which may shut down its machine) and ends the 2 agents running on it. The next agent on it starts it again."`} {
		if !strings.Contains(devvm, template.HTMLEscapeString(want)) && !strings.Contains(devvm, want) {
			t.Errorf("devvm entry lacks %q:\n%s", want, devvm)
		}
	}
	for _, want := range []string{"error", "port 8080 in use in the VM", "No agents running", "No agents are running on it.", "bg-red-500"} {
		if !strings.Contains(lab, want) {
			t.Errorf("lab entry lacks %q:\n%s", want, lab)
		}
	}

	b.legend["i1"] = append(b.legend["i1"], runners.IdeaRunner{Name: "fourth", Color: testColors(t)[3], Configured: true, Allowed: true})
	if l := legend(t, get(t, Handler(b), "/ideas/i1").Body.String()); !regexp.MustCompile(`text-lime-\d+">fourth`).MatchString(l) {
		t.Error("four runners: name not in lime")
	}

	// While its stop command runs, the runner shows as stopping, without a
	// button; one runners.json no longer lists is grey.
	b.legend["i1"][1].Stopping = true
	b.legend["i1"][2] = runners.IdeaRunner{Name: "lab", Allowed: true}
	l = legend(t, get(t, Handler(b), "/ideas/i1").Body.String())
	if devvm := entry(l, "devvm"); !strings.Contains(devvm, "stopping") || strings.Contains(devvm, "Stop runner") {
		t.Errorf("stopping devvm:\n%s", devvm)
	}
	if lab := entry(l, "lab"); !strings.Contains(lab, "not configured") || !strings.Contains(lab, `text-stone-500">lab`) || !strings.Contains(lab, "line-through") {
		t.Errorf("unconfigured lab:\n%s", lab)
	}
}

// entry returns the HTML of a runner's entry in the legend l.
func entry(l, name string) string {
	_, e, _ := strings.Cut(l, `id="runner-tip-`+name+`"`)
	e, _, _ = strings.Cut(e, "</button>\n</div>")
	return e
}

// The tooltip head names the agent's runner in its colour, and says when the
// agent waits for it.
func TestSessionHeadRunner(t *testing.T) {
	b := legendBackend(t)
	s := &server{b: b, tmpl: template.Must(template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html")), now: time.Now}
	head, err := s.sessionHead("i1", "waiting", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(head, `class="shrink-0 font-medium text-pink-700">devvm</span>`) || !strings.Contains(head, "Starting runner devvm…") {
		t.Errorf("head of a waiting devvm agent:\n%s", head)
	}
	b.legend = nil
	if head, err = s.sessionHead("i1", "vmrun", nil); err != nil || strings.Contains(head, "devvm</span>") {
		t.Errorf("head names the runner without runners (%v):\n%s", err, head)
	}
}

// Actions that were blocked in an agent's last turn mark its circle and are
// listed in its tooltip.
func TestBlockedShown(t *testing.T) {
	b := legendBackend(t)
	for i := range b.agents["i1"] {
		if r := &b.agents["i1"][i]; r.ID == "vmdone" {
			r.Blocked = []store.BlockedAction{{Tool: "Bash", Action: "git push <x>", Reason: "[Git Destructive]"}}
		}
	}
	s := &server{b: b, tmpl: template.Must(template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html")), now: time.Now}
	var bar strings.Builder
	for _, a := range b.agents["i1"] {
		if err := s.tmpl.ExecuteTemplate(&bar, "session", sessionHead{Agent: newAgentView(a, 1000), IdeaID: "i1"}); err != nil {
			t.Fatal(err)
		}
	}
	if c := circle(t, bar.String(), "vmdone"); !strings.Contains(c, "data-blocked") || !strings.Contains(c, "1 blocked") {
		t.Errorf("circle of an agent with a blocked action:\n%s", c)
	}
	if n := strings.Count(bar.String(), "data-blocked"); n != 1 {
		t.Errorf("%d circles are marked, want 1", n)
	}
	head, err := s.sessionHead("i1", "vmdone", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Blocked in its last turn", "git push &lt;x&gt;", "[Git Destructive]"} {
		if !strings.Contains(head, want) {
			t.Errorf("no %q in the tooltip:\n%s", want, head)
		}
	}
}

// Stop runner only takes POST, and passes on what the backend says.
func TestStopRunnerHandler(t *testing.T) {
	b := legendBackend(t)
	h := Handler(b)
	if w := post(t, h, "/ideas/i1/runners/devvm/stop", url.Values{}); w.Code != http.StatusSeeOther {
		t.Errorf("stop: %d %s", w.Code, w.Body)
	}
	if fmt.Sprint(b.stopped) != "[devvm]" {
		t.Errorf("stopped %v", b.stopped)
	}
	if w := get(t, h, "/ideas/i1/runners/devvm/stop"); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET stop: %d, want 405", w.Code)
	}
	if w := post(t, h, "/ideas/nope/runners/devvm/stop", url.Values{}); w.Code != http.StatusNotFound {
		t.Errorf("stop on an unknown idea: %d", w.Code)
	}
	b.stopErr = fmt.Errorf("%w: %q", runners.ErrNoSuchRunner, "host")
	if w := post(t, h, "/ideas/i1/runners/host/stop", url.Values{}); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), `no runner "host" that can be stopped`) {
		t.Errorf("stop host: %d %s", w.Code, w.Body)
	}
	b.stopErr = errors.New("runner devvm: stop: exit status 1: virsh: domain not found")
	if w := post(t, h, "/ideas/i1/runners/devvm/stop", url.Values{}); w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "virsh: domain not found") {
		t.Errorf("failing stop: %d %s", w.Code, w.Body)
	}
	if fmt.Sprint(b.stopped) != "[devvm]" {
		t.Errorf("stopped %v", b.stopped)
	}
}

// While the bar is out of view, badges show what runs: an empty one for the
// control agent, and the number of running agents for each runner that has some,
// those included that wait for it. Without runners, all are counted together.
func TestBarBadges(t *testing.T) {
	badges := func(b *fakeBackend) (got []string) {
		_, all, ok := strings.Cut(get(t, Handler(b), "/ideas/i1").Body.String(), `id="bar-badges"`)
		if !ok {
			t.Fatal("no badges element")
		}
		all, _, _ = strings.Cut(all, "</aside>")
		for _, m := range regexp.MustCompile(`<span ([^>]*?) ?style="--at: var\(--badge-(\d)\)"><span class="([^"]*)">(\d*)</span>`).FindAllStringSubmatch(all, -1) {
			got = append(got, strings.Join(m[1:], "|"))
		}
		return got
	}

	b := legendBackend(t)
	if got, want := badges(b), []string{"|0|bg-sky-500|", `data-badge-of="host"|1|bg-sky-500|1`, `data-badge-of="devvm"|2|bg-pink-500|2`}; !slices.Equal(got, want) {
		t.Errorf("badges %q, want %q", got, want)
	}

	b.legend = nil
	b.agents["i1"][0].Status = store.StatusIdle // the control agent
	if got, want := badges(b), []string{`data-badge-of=""|0|bg-sky-500|3`}; !slices.Equal(got, want) {
		t.Errorf("without runners: badges %q, want %q", got, want)
	}

	for i := range b.agents["i1"] {
		b.agents["i1"][i].Status = store.StatusIdle
	}
	if got := badges(b); got != nil {
		t.Errorf("nothing runs: badges %q", got)
	}
}
