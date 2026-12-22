package app

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// helper reports that a helper of the turn's agent has started, with the
// Agent call that did it.
func (tr turn) helper(id, task string) {
	tr.cfg.OnEvent(agents.Event{Kind: agents.EventToolUse, Tool: "Agent", ToolID: "call-" + id})
	tr.cfg.OnEvent(agents.Event{Kind: agents.EventHelper, Helper: id, About: &agents.Helper{ID: id, Status: agents.HelperRunning, ToolID: "call-" + id, Task: task, Prompt: "Do: " + task}})
}

func (tr turn) helperEnds(id string, s agents.HelperStatus) {
	tr.cfg.OnEvent(agents.Event{Kind: agents.EventHelper, Helper: id, About: &agents.Helper{ID: id, Status: s}})
}

func helpers(t *testing.T, a *App, w work) []store.HelperRecord {
	t.Helper()
	hs, err := a.Helpers(w.idea, w.sub)
	if err != nil {
		t.Fatal(err)
	}
	return hs
}

func helperKinds(t *testing.T, a *App, w work, id string) string {
	t.Helper()
	es, _, err := a.HelperTranscript(w.idea, w.sub, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, e := range es {
		s = append(s, e.Kind+":"+e.Text+e.Tool)
	}
	return strings.Join(s, " | ")
}

// What helpers do goes into transcripts of their own, not into their agent's.
func TestHelpersAreFollowed(t *testing.T) {
	w := startWork(t, Options{})
	w.job.helper("h1", "Licences")
	w.job.helper("h2", "Releases")
	for _, e := range []agents.Event{
		{Kind: agents.EventModel, Helper: "h1", Model: "claude-haiku-5-5"},
		{Kind: agents.EventContext, Helper: "h1", Context: 7000},
		{Kind: agents.EventToolUse, Helper: "h1", Tool: "Read", ToolID: "r1"},
		{Kind: agents.EventText, Helper: "h2", Text: "looking"},
		{Kind: agents.EventCall, Helper: "h1", Call: &agents.Call{End: time.Now(), Usage: agents.Usage{OutputTokens: 50}}},
		{Kind: agents.EventToolResult, Helper: "h1", ToolID: "r1", Text: "MIT"},
	} {
		w.job.cfg.OnEvent(e)
	}
	recs, err := w.a.Agents(w.idea)
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(recs, func(r store.AgentRecord) bool { return r.ID == w.sub }); recs[i].Helpers != 2 || recs[i].Context != 0 || recs[i].UsedModel != "" {
		t.Errorf("agent = %+v; want 2 helpers running, and nothing of theirs", recs[i])
	}
	if calls := w.a.Calls(w.idea); len(calls) != 1 || calls[0].Usage.OutputTokens != 50 || calls[0].Control {
		t.Errorf("calls = %+v", calls)
	}
	w.job.helperEnds("h1", agents.HelperFinished)
	h := helpers(t, w.a, w)[0]
	if h.Task != "Licences" || h.Status != store.StatusFinished || h.UsedModel != "claude-haiku-5-5" || h.Context != 7000 || h.ToolCalls != 1 || h.ToolID != "call-h1" || h.Ended.IsZero() {
		t.Errorf("helper = %+v", h)
	}
	if got, want := helperKinds(t, w.a, w, "h1"), "prompt:Do: Licences | tool_use:Read | tool_result:MIT"; got != want {
		t.Errorf("transcript %q, want %q", got, want)
	}
	es, _, _, err := w.a.Transcript(w.idea, w.sub, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 3 || es[1].Tool != "Agent" || es[2].Tool != "Agent" {
		t.Errorf("the agent's transcript = %+v", es)
	}

	// h2 ends with the turn.
	w.job.answer("done")
	w.ctl.answer("ok")
	w.f.next(t).answer("ok")
	if h := helpers(t, w.a, w)[1]; h.Status != store.StatusStopped {
		t.Errorf("helper after the turn: %+v", h)
	}
	if got := helperKinds(t, w.a, w, "h2"); !strings.HasSuffix(got, "error:Stopped, as its agent's turn ended") {
		t.Errorf("transcript %q", got)
	}
}

func TestStopHelper(t *testing.T) {
	w := startWork(t, Options{})
	w.job.helper("h1", "Licences")
	if err := w.a.StopHelper(w.idea, w.sub, "h1"); err == nil {
		t.Error("stopped a helper of a turn without input")
	}
	in := w.job.open()
	if err := w.a.StopHelper(w.idea, w.sub, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("stop an unknown helper: %v", err)
	}
	for range 2 { // the second does nothing
		if err := w.a.StopHelper(w.idea, w.sub, "h1"); err != nil {
			t.Fatal(err)
		}
	}
	in.want(t, "stop helper h1", stoppedHelperNote("Licences"))
	w.job.helperEnds("h1", agents.HelperStopped)
	if got := helperKinds(t, w.a, w, "h1"); !strings.HasSuffix(got, "error:Stopped by you") {
		t.Errorf("transcript %q", got)
	}
	if err := w.a.StopHelper(w.idea, w.sub, "h1"); err != nil {
		t.Errorf("stop a helper that has ended: %v", err)
	}
	in.want(t, "stop helper h1", stoppedHelperNote("Licences"))
	w.job.answer("done")
}

// A change to a memo is the helper's that made the tool call, and the agent's
// for the control agent.
func TestHelperChanges(t *testing.T) {
	old := helperWait
	helperWait = 200 * time.Millisecond
	defer func() { helperWait = old }()

	w := startWork(t, Options{})
	c := w.job.caller(t, w.a)
	create := func(title, use, kind string) store.Memo {
		t.Helper()
		c.ToolUse = use
		r := MemoReport{Status: store.MemoAnswer, Summary: "About " + title, Minor: true}
		if kind != "" {
			r = MemoReport{}
		}
		m, err := w.a.CreateMemoOfKind(c, title, "text", kind, nil, r)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	w.job.helper("h1", "Licences")
	use := func(id, helper string) {
		w.job.cfg.OnEvent(agents.Event{Kind: agents.EventToolUse, Helper: helper, Tool: "mcp__thoughttree__create_memo", ToolID: id})
	}
	use("t1", "h1")
	mine := create("licences", "t1", "")
	// claude's output can arrive after the call.
	time.AfterFunc(20*time.Millisecond, func() { use("t2", "h1") })
	create("notes", "t2", store.KindNotes)
	use("t3", "")
	create("overview", "t3", "")
	create("lost", "unknown", "")
	create("no ID", "", "")

	hs, err := w.a.ListHelperChanges(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(hs) != 1 || len(hs[0].Changes) != 2 || hs[0].Changes[0].Title != "licences" || !hs[0].Changes[0].Created || hs[0].Changes[0].Summary != "About licences" || hs[0].Changes[1].Title != "notes" {
		t.Errorf("helper changes = %+v", hs)
	}
	acts, err := w.a.Activities(w.idea)
	if err != nil {
		t.Fatal(err)
	}
	for _, act := range acts {
		if want := map[bool]string{true: "h1"}[act.MemoID == mine.ID]; act.Helper != want || act.AgentID != w.sub {
			t.Errorf("activity = %+v, want helper %q", act, want)
		}
	}
	w.job.answer("done")
	w.ctl.answer("ok")
	ctl := w.f.next(t)
	for _, title := range []string{"licences", "overview", "lost", "no ID"} {
		if !strings.Contains(ctl.prompt, `"`+title+`"`) {
			t.Errorf("the control agent was not told of %q: %s", title, ctl.prompt)
		}
	}
	ctl.answer("ok")

	// They are kept after a restart.
	a, _ := reopen(t, w.crash(t), Options{})
	if hs := helpers(t, a, w); len(hs) != 1 || len(hs[0].Changes) != 2 || hs[0].Status != store.StatusStopped {
		t.Errorf("after a restart: %+v", hs)
	}
}

// Helpers that ran when the app died are stopped, and go with their agent.
func TestHelpersAfterCrash(t *testing.T) {
	w := startWork(t, Options{})
	w.job.helper("h1", "Licences")
	dir := w.crash(t)
	w.job.answer("done")
	a, _ := reopen(t, dir, Options{})
	if hs := helpers(t, a, w); len(hs) != 1 || hs[0].Status != store.StatusStopped {
		t.Errorf("after a crash: %+v", hs)
	}
	if err := a.LeaveStopped(w.idea, w.sub); err != nil {
		t.Fatal(err)
	}
	if err := a.PruneAgent(w.idea, w.sub); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Helpers(w.idea, w.sub); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("helpers of a pruned agent: %v", err)
	}
}

func TestHelperTools(t *testing.T) {
	cfg, err := runners.Parse([]byte(`{"runners": {
		"host": {"type": "host", "max_helpers": 2, "max_helper_depth": 3},
		"none": {"type": "host", "claude": ["claude"], "max_helpers": 0},
		"flat": {"type": "host", "claude": ["claude"], "max_helper_depth": 0, "skills": false}
	}}`), "/home/me")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		runner        string
		tools         []string
		report        bool
		helpers, deep int
	}{
		{"host", []string{"Read", "Agent", "Skill"}, true, 2, 3},
		{"none", []string{"Read", "Skill"}, true, 0, 1},
		{"flat", []string{"Read"}, false, 4, 0},
		{"gone", []string{"Read", "Agent", "Skill"}, true, 4, 1},
	} {
		r, _ := cfg.Get(tt.runner)
		given := make([]string, 1, 5) // with room, which must not be written to
		given[0] = "Read"
		c := agents.Config{Tools: given}
		addHelperTools(&c, r)
		if !slices.Equal(c.Tools, tt.tools) || c.ReportHelpers != tt.report || c.MaxHelpers != tt.helpers || c.MaxHelperDepth != tt.deep || given[:2][1] != "" {
			t.Errorf("%s: %+v", tt.runner, c)
		}
		if strings.Contains(c.AppendSystemPrompt, helperPrompt) != slices.Contains(tt.tools, "Agent") || strings.Contains(c.AppendSystemPrompt, skillPrompt) != slices.Contains(tt.tools, "Skill") {
			t.Errorf("%s: prompt %q", tt.runner, c.AppendSystemPrompt)
		}
	}
}
