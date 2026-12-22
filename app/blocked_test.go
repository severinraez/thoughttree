package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

const hostRunnersJSON = `{"runners": {
  "host": {"type": "host", "claude": ["/opt/nagent", "{workdir}"], "approve_tools": true},
  "auto": {"type": "host", "claude": ["claude", "--permission-mode", "auto"]}
}}`

// hostRunnersApp returns an app on st with the runners host and auto, both on
// this machine, and an idea that allows both; its control agent's first turn
// is running.
func hostRunnersApp(t *testing.T, st *store.Store) (*App, *fakeStarter, string, turn) {
	t.Helper()
	cfg, err := runners.Parse([]byte(hostRunnersJSON), "/home/u")
	if err != nil {
		t.Fatal(err)
	}
	a, f := newApp(t, Options{
		Store: st, WorkDir: "/work", Launcher: []string{"/bin/launcher", "/work"}, ReadDirs: []string{"/lib"},
		MCPURL: "http://localhost:8080/mcp", Runners: cfg,
	})
	idea, err := st.CreateIdea("idea")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetIdeaRunners(idea.ID, []string{"host", "auto"}, "host"); err != nil {
		t.Fatal(err)
	}
	if err := a.Input(idea.ID, "", "", "go", nil); err != nil {
		t.Fatal(err)
	}
	return a, f, idea.ID, f.next(t)
}

func testStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// Each runner on this machine has its own command, and only the one with
// approve_tools gets its tools approved in advance.
func TestSpawnOnHostRunners(t *testing.T) {
	a, f, ideaID, ctl := hostRunnersApp(t, testStore(t))
	c := ctl.caller(t, a)
	spawn := func(runner string) agents.Config {
		t.Helper()
		if _, err := a.SpawnAgent(c, Spawn{Task: runner, Note: "n", Tools: []string{"Bash", "Write"}, Runner: runner}); err != nil {
			t.Fatal(err)
		}
		tr := f.next(t)
		t.Cleanup(func() { tr.answer("ok") })
		return tr.cfg
	}
	host, auto := spawn("host"), spawn("auto")
	ctl.answer("ok")

	if !slices.Equal(host.Command, []string{"/opt/nagent", "/work"}) {
		t.Errorf("host command = %q", host.Command)
	}
	if !slices.Contains(host.AllowedTools, "Write") || !slices.Equal(host.AddDirs, []string{"/lib"}) || strings.Contains(host.AppendSystemPrompt, checkedPrompt) {
		t.Errorf("host: allowed %q, add dirs %q", host.AllowedTools, host.AddDirs)
	}

	if !slices.Equal(auto.Command, []string{"claude", "--permission-mode", "auto"}) || auto.Exec != nil {
		t.Errorf("auto command = %q, exec %v", auto.Command, auto.Exec)
	}
	if !slices.Equal(auto.Tools, []string{"Bash", "Write", "Agent", "Skill"}) || !slices.Equal(auto.AllowedTools, subagentMCPTools) {
		t.Errorf("auto: tools %q, allowed %q; want the tools, but only the app's own approved", auto.Tools, auto.AllowedTools)
	}
	// Auto mode does not check writes to --add-dir directories.
	if len(auto.AddDirs) != 0 || !strings.Contains(auto.AppendSystemPrompt, "/lib") || !strings.Contains(auto.AppendSystemPrompt, checkedPrompt) {
		t.Errorf("auto: add dirs %q", auto.AddDirs)
	}
	if u := mcpURLOf(t, auto); u != "http://localhost:8080/mcp" {
		t.Errorf("auto: MCP URL %s", u)
	}

	states, err := a.IdeaRunnerStates(ideaID)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range states {
		if !s.Host || s.Stoppable || s.Running != 1 {
			t.Errorf("state = %+v; want a host runner with 1 agent that cannot be stopped", s)
		}
	}
}

// The control agent stays plain claude, whatever host's command is.
func TestControlIgnoresHostCommand(t *testing.T) {
	_, _, _, ctl := hostRunnersApp(t, testStore(t))
	defer ctl.answer("ok")
	if ctl.cfg.Command != nil || !slices.Equal(ctl.cfg.AllowedTools, []string{controlAllowed}) {
		t.Errorf("command %q, allowed %q", ctl.cfg.Command, ctl.cfg.AllowedTools)
	}
}

// Blocked actions are shown on the agent until its next turn, and the control
// agent is told that they are for the user to decide.
func TestBlockedActions(t *testing.T) {
	a, f, ideaID, ctl := hostRunnersApp(t, testStore(t))
	id, err := a.SpawnAgent(ctl.caller(t, a), Spawn{Task: "deploy", Note: "n", Tools: []string{"Bash"}, Runner: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	sub := f.next(t)
	push := agents.Event{Kind: agents.EventBlocked, Tool: "Bash", ToolID: "t1", Input: json.RawMessage(`{"command":"git push\n  --force","description":"x"}`), Text: "[Git Destructive]"}
	sub.cfg.OnEvent(push)
	sub.cfg.OnEvent(push) // tried again
	sub.cfg.OnEvent(agents.Event{Kind: agents.EventBlocked, Tool: "Odd", Input: json.RawMessage(`{"n":1}`)})
	sub.answer("could not push")

	ctl = f.next(t)
	for _, want := range []string{"- Bash: git push --force (reason: [Git Destructive])\n", `- Odd: {"n":1}` + "\n", "the user's decision", "could not push"} {
		if strings.Count(ctl.prompt, want) != 1 {
			t.Errorf("the report has %q %d times, want once:\n%s", want, strings.Count(ctl.prompt, want), ctl.prompt)
		}
	}
	blocked := func() []store.BlockedAction {
		t.Helper()
		recs, err := a.st.Agents(ideaID)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			if r.ID == id {
				return r.Blocked
			}
		}
		t.Fatal("agent not found")
		return nil
	}
	want := []store.BlockedAction{{Tool: "Bash", Action: "git push --force", Reason: "[Git Destructive]"}, {Tool: "Odd", Action: `{"n":1}`}}
	if got := blocked(); !slices.Equal(got, want) {
		t.Errorf("stored %+v, want %+v", got, want)
	}

	if err := a.SendToAgent(ctl.caller(t, a), id, nil, "try again", false); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	sub = f.next(t)
	if got := blocked(); len(got) != 0 {
		t.Errorf("still blocked in the next turn: %+v", got)
	}
	sub.answer("done")
	ctl = f.next(t)
	if strings.Contains(ctl.prompt, "Blocked by") {
		t.Errorf("told of a block again: %s", ctl.prompt)
	}
	ctl.answer("ok")
}

// An agent on another runner of this machine is restored like one on host: if
// its first turn got nowhere and its session is gone, it starts over.
func TestRestoreOnHostRunner(t *testing.T) {
	st := testStore(t)
	idea, err := st.CreateIdea("idea")
	if err != nil {
		t.Fatal(err)
	}
	rec, err := st.SaveAgent(store.AgentRecord{
		IdeaID: idea.ID, Role: store.RoleSubagent, Runner: "auto", Task: "t", Tools: []string{},
		Status: store.StatusRunning, SessionID: "gone", Current: &store.Message{Text: "go"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := runners.Parse([]byte(hostRunnersJSON), "/home/u")
	if err != nil {
		t.Fatal(err)
	}
	f := newFakeStarter()
	f.missing = []string{"gone"}
	a, err := New(Options{Store: st, Runners: cfg, Starter: f, MCPURL: "http://localhost:8080/mcp"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	a.mu.Lock()
	defer a.mu.Unlock()
	if got := a.agents[key(idea.ID, rec.ID)].rec.SessionID; got != "" {
		t.Errorf("session = %q, want none", got)
	}
}
