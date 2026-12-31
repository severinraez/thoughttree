package app

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

const testRunnersJSON = `{
  "runners": {
    "devvm": {
      "type": "ssh",
      "description": "the VM",
      "use_for": "code",
      "claude": ["/home/dev/.local/bin/claude", "--dangerously-skip-permissions"],
      "start": ["/bin/true"],
      "connect": ["ssh", "dev@vm"]
    },
    "other": {"type": "ssh", "start": ["/bin/true"], "connect": ["ssh", "x"]}
  }
}`

func testRunners(t *testing.T) *runners.Config {
	t.Helper()
	cfg, err := runners.Parse([]byte(testRunnersJSON), "/home/u")
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// fakeExecutor stands in for a runner's executor. Connect waits for a value
// on connect if it is set, and returns it.
type fakeExecutor struct {
	connect chan error
	mu      sync.Mutex
	exists  int        // calls to SessionExists
	stops   int        // calls to Stop
	stop    chan error // if set, Stop waits for its error
	check   error      // what CheckMCP returns
	checked []string   // the URL and token of each CheckMCP
}

func (f *fakeExecutor) CheckMCP(ctx context.Context, url, token string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checked = append(f.checked, url+" "+token)
	return f.check
}

func (f *fakeExecutor) Connect(ctx context.Context) error {
	if f.connect == nil {
		return nil
	}
	select {
	case err := <-f.connect:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *fakeExecutor) Run(ctx context.Context, p agents.Proc) error {
	return errors.New("fake executor runs nothing")
}

func (f *fakeExecutor) SessionExists(dir, id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exists++
	return false
}

func (f *fakeExecutor) SessionCost(dir, id string) (float64, error) { return 0, nil }

func (f *fakeExecutor) Stop(ctx context.Context) error {
	f.mu.Lock()
	f.stops++
	stop := f.stop
	f.mu.Unlock()
	if stop != nil {
		select {
		case err := <-stop:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// runnerApp returns an app with the test runners and the executor ex for
// devvm, and an idea that allows host and devvm, with devvm as default; its
// control agent's first turn is running.
func runnerApp(t *testing.T, st *store.Store, ex RunnerExecutor) (*App, *fakeStarter, string, turn) {
	t.Helper()
	if st == nil {
		var err error
		if st, err = store.Open(t.TempDir()); err != nil {
			t.Fatal(err)
		}
	}
	a, f := newApp(t, Options{
		Store: st, WorkDir: "/work", Launcher: []string{"/bin/nagent", "/work"}, ReadDirs: []string{"/lib"},
		Runners: testRunners(t), Executors: map[string]RunnerExecutor{"devvm": ex},
	})
	idea, err := st.CreateIdea("idea")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetIdeaRunners(idea.ID, []string{"host", "devvm"}, "devvm"); err != nil {
		t.Fatal(err)
	}
	if err := a.Input(idea.ID, "", "", "go", nil); err != nil {
		t.Fatal(err)
	}
	return a, f, idea.ID, f.next(t)
}

func mcpURLOf(t *testing.T, cfg agents.Config) string {
	t.Helper()
	var c struct {
		MCPServers map[string]struct {
			URL string `json:"url"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(cfg.MCPConfig), &c); err != nil {
		t.Fatal(err)
	}
	return c.MCPServers["thoughttree"].URL
}

func TestSpawnOnRunner(t *testing.T) {
	ex := &fakeExecutor{}
	a, f, ideaID, ctl := runnerApp(t, nil, ex)
	c := ctl.caller(t, a)

	if _, err := a.SpawnAgent(c, Spawn{Task: "x", Note: "y", Runner: "other"}); !errors.Is(err, ErrRunnerNotAllowed) {
		t.Errorf("spawn on a runner the idea does not allow: %v", err)
	}
	if _, err := a.SpawnAgent(c, Spawn{Task: "x", Note: "y", Runner: "nope"}); !errors.Is(err, ErrRunnerNotAllowed) {
		t.Errorf("spawn on an unknown runner: %v", err)
	}
	vm, err := a.SpawnAgent(c, Spawn{Task: "code", Note: "build it", Tools: []string{"Bash"}})
	if err != nil {
		t.Fatal(err)
	}
	if rec := agentStatus(t, a, ideaID, vm); rec.Runner != "devvm" {
		t.Errorf("runner of an agent spawned without one = %q, want the default devvm", rec.Runner)
	}
	ctl.answer("ok")
	sub := f.next(t)
	if sub.cfg.Exec != RunnerExecutor(ex) {
		t.Errorf("devvm agent executor = %v", sub.cfg.Exec)
	}
	if !slices.Equal(sub.cfg.Command, []string{"/home/dev/.local/bin/claude", "--dangerously-skip-permissions"}) {
		t.Errorf("devvm agent command = %v", sub.cfg.Command)
	}
	if cmd, err := a.UploadCommand(sub.caller(t, a), "/tmp/a.log", false, ""); err != nil || !strings.Contains(cmd, " http://127.0.0.1:8080/mcp/files/") {
		t.Errorf("devvm agent's upload command = %q, %v", cmd, err)
	}
	if got := mcpURLOf(t, sub.cfg); got != "http://127.0.0.1:8080/mcp" {
		t.Errorf("devvm agent MCP URL = %s", got)
	}
	if len(sub.cfg.AddDirs) != 0 || len(sub.cfg.Env) != 0 || strings.Contains(sub.cfg.AppendSystemPrompt, "/lib") {
		t.Errorf("devvm agent gets the host's read-dirs: add dirs %v, env %v", sub.cfg.AddDirs, sub.cfg.Env)
	}
	sub.answer("built")
	ctl = f.next(t)

	host, err := a.SpawnAgent(c, Spawn{Task: "research", Note: "look it up", Runner: "host"})
	if err != nil {
		t.Fatal(err)
	}
	if rec := agentStatus(t, a, ideaID, host); rec.Runner != "" {
		t.Errorf("host agent stored runner %q, want empty", rec.Runner)
	}
	ctl.answer("ok")
	sub = f.next(t)
	if sub.cfg.Exec != nil || !slices.Equal(sub.cfg.Command, []string{"/bin/nagent", "/work"}) ||
		mcpURLOf(t, sub.cfg) != "http://localhost:8080/mcp" || !slices.Equal(sub.cfg.AddDirs, []string{"/lib"}) {
		t.Errorf("host agent config = %+v", sub.cfg)
	}
	sub.answer("found")
	f.next(t).answer("ok")
}

// An agent keeps its runner across a restart of the app, and the app does
// not ask the runner about its session while it starts.
func TestRunnerKeptOnRestart(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ex := &fakeExecutor{}
	a, f, ideaID, ctl := runnerApp(t, st, ex)
	id, err := a.SpawnAgent(ctl.caller(t, a), Spawn{Task: "t", Note: "p", Tools: []string{"Bash"}})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	sub := f.next(t)
	sub.answer("done")
	f.next(t).answer("ok")
	waitStatus(t, a, ideaID, id, store.StatusFinished)
	a.Close()

	// Suspended mid-turn, with no tokens yet: on host the app would check
	// whether the session exists.
	rec := agentStatus(t, a, ideaID, id)
	rec.Status, rec.Tokens = store.StatusRunning, 0
	rec.Current = &store.Message{Text: "p"}
	if _, err := st.SaveAgent(rec); err != nil {
		t.Fatal(err)
	}
	ex2 := &fakeExecutor{}
	a2, f2 := newApp(t, Options{Store: st, Runners: testRunners(t), Executors: map[string]RunnerExecutor{"devvm": ex2}})
	if ex2.exists != 0 {
		t.Errorf("restore asked the runner %d times whether a session exists", ex2.exists)
	}
	if got := agentStatus(t, a2, ideaID, id); got.Status != store.StatusSuspended || got.SessionID != sub.session || got.Runner != "devvm" {
		t.Errorf("after restart: %+v", got)
	}
	if err := a2.ResumeAgents(ideaID, id); err != nil {
		t.Fatal(err)
	}
	sub = f2.next(t)
	if sub.isNew || sub.session != rec.SessionID || sub.cfg.Exec != RunnerExecutor(ex2) {
		t.Errorf("resumed turn: new=%v session=%s exec=%v", sub.isNew, sub.session, sub.cfg.Exec)
	}
	sub.answer("done")
	f2.next(t).answer("ok")
}

func TestSendRefusedWhenRunnerNoLongerAllowed(t *testing.T) {
	a, f, ideaID, ctl := runnerApp(t, nil, &fakeExecutor{})
	c := ctl.caller(t, a)
	id, err := a.SpawnAgent(c, Spawn{Task: "t", Note: "p", Tools: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	f.next(t).answer("done")
	ctl = f.next(t)
	waitStatus(t, a, ideaID, id, store.StatusFinished)
	if err := a.SetIdeaRunners(ideaID, []string{"host"}, "host"); err != nil {
		t.Fatal(err)
	}
	err = a.SendToAgent(c, id, nil, "more", false)
	if err == nil || !strings.Contains(err.Error(), "devvm") {
		t.Errorf("send to an agent on a runner no longer allowed: %v", err)
	}
	if _, err := a.SpawnAgent(c, Spawn{Task: "t", Note: "p", Runner: "devvm"}); !errors.Is(err, ErrRunnerNotAllowed) {
		t.Errorf("spawn on devvm after it was disallowed: %v", err)
	}
	ctl.answer("ok")
}

func TestMemoRunner(t *testing.T) {
	a, f, ideaID, ctl := runnerApp(t, nil, &fakeExecutor{})
	c := ctl.caller(t, a)
	cm, err := a.CreateMemo(c, "by control", "x", nil, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	if cm.Runner != "" {
		t.Errorf("control agent's memo has runner %q", cm.Runner)
	}
	if _, err := a.SpawnAgent(c, Spawn{Task: "t", Note: "p"}); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	sub := f.next(t)
	m, err := a.CreateMemo(sub.caller(t, a), "by devvm", "y", nil, MemoReport{Minor: true, Status: "answer", Summary: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if stored, _ := a.st.Memo(ideaID, m.ID); stored.Runner != "devvm" {
		t.Errorf("devvm agent's memo has runner %q", stored.Runner)
	}
	sub.answer("done")
	f.next(t).answer("ok")
}

func TestInputRunnerHeader(t *testing.T) {
	a, f, ideaID, ctl := runnerApp(t, nil, &fakeExecutor{})
	m, err := a.st.CreateMemo(ideaID, store.Memo{Title: "Code", Runner: "devvm"})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")

	if err := a.InputWith(ideaID, m.ID, "", "same runner", nil, InputOptions{Runner: "devvm"}); err != nil {
		t.Fatal(err)
	}
	tr := f.next(t)
	if strings.Contains(tr.prompt, ", runner") {
		t.Errorf("input with the memo's runner: %q", tr.prompt)
	}
	tr.answer("ok")

	if err := a.InputWith(ideaID, m.ID, "", "on host", nil, InputOptions{Runner: "host"}); err != nil {
		t.Fatal(err)
	}
	tr = f.next(t)
	if want := `"Code", runner host]` + "\non host"; !strings.Contains(tr.prompt, want) {
		t.Errorf("input with another runner: %q, want it to contain %q", tr.prompt, want)
	}
	tr.answer("ok")
	stored, _ := a.st.Memo(ideaID, m.ID)
	if got := stored.Inputs[len(stored.Inputs)-1].Runner; got != "host" {
		t.Errorf("stored input runner = %q", got)
	}

	// On the idea, the default (devvm) is the base.
	if err := a.InputWith(ideaID, "", "", "idea input", nil, InputOptions{Runner: "host"}); err != nil {
		t.Fatal(err)
	}
	tr = f.next(t)
	if !strings.Contains(tr.prompt, "on the idea, runner host]") {
		t.Errorf("idea input with another runner: %q", tr.prompt)
	}
	tr.answer("ok")

	if err := a.InputWith(ideaID, m.ID, "", "x", nil, InputOptions{Runner: "other"}); !errors.Is(err, ErrRunnerNotAllowed) {
		t.Errorf("input with a runner the idea does not allow: %v", err)
	}
}

func TestIdeaSettings(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, f := newApp(t, Options{Store: st, Runners: testRunners(t), Executors: map[string]RunnerExecutor{"devvm": &fakeExecutor{}}})
	idea, err := st.CreateIdea("idea")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		allowed []string
		def     string
	}{
		{nil, "host"},
		{[]string{"host"}, "devvm"},
		{[]string{"host", "gone"}, "host"},
		{[]string{"host", "devvm"}, ""},
	} {
		if err := a.SetIdeaRunners(idea.ID, tc.allowed, tc.def); !errors.Is(err, ErrRunnerNotAllowed) {
			t.Errorf("SetIdeaRunners(%v, %q) = %v", tc.allowed, tc.def, err)
		}
	}
	if err := a.SetIdeaRunners(idea.ID, []string{"devvm", "host"}, "devvm"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetIdeaInstructions(idea.ID, "Code goes to **devvm**."); err != nil {
		t.Fatal(err)
	}

	// A new control session gets both in full, and no note about the change.
	if err := a.Input(idea.ID, "", "", "go", nil); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	for _, want := range []string{"[idea settings]\n**Runners.**", "- `devvm` (default): the VM. For: code.", "- `host`", "## Instructions for this idea\n\nCode goes to **devvm**."} {
		if !strings.Contains(ctl.prompt, want) {
			t.Errorf("first control prompt lacks %q:\n%s", want, ctl.prompt)
		}
	}
	if strings.Contains(ctl.prompt, "[note from the app: idea settings]") {
		t.Errorf("first control prompt has a settings note:\n%s", ctl.prompt)
	}
	ctl.answer("ok")

	// Changes reach the running control agent with its next message.
	if err := a.SetIdeaRunners(idea.ID, []string{"host"}, "host"); err != nil {
		t.Fatal(err)
	}
	if err := a.SetIdeaInstructions(idea.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := a.Input(idea.ID, "", "", "more", nil); err != nil {
		t.Fatal(err)
	}
	ctl = f.next(t)
	for _, want := range []string{"[note from the app: idea settings]", "The user changed the allowed runners: host (default host).", "The user removed this idea's instructions."} {
		if !strings.Contains(ctl.prompt, want) {
			t.Errorf("control prompt lacks %q:\n%s", want, ctl.prompt)
		}
	}
	if strings.Contains(ctl.prompt, "[idea settings]") {
		t.Errorf("resumed control session got the settings in full:\n%s", ctl.prompt)
	}
	ctl.answer("ok")
	if got, _ := st.Idea(idea.ID); len(got.SettingsChanged) != 0 || got.Runners.Allowed != nil {
		t.Errorf("idea after the changes were told: %+v", got)
	}

	// Setting them unchanged tells nobody.
	if err := a.SetIdeaRunners(idea.ID, []string{"host"}, "host"); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Idea(idea.ID); len(got.SettingsChanged) != 0 {
		t.Errorf("unchanged runners noted as changed: %v", got.SettingsChanged)
	}
}

// Without a runners.json nothing about runners reaches the agents.
func TestNoRunnersConfigured(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	if strings.Contains(ctl.prompt, "Runners") || strings.Contains(ctl.prompt, "[idea settings]") {
		t.Errorf("control prompt without runners.json:\n%s", ctl.prompt)
	}
	id, err := a.SpawnAgent(ctl.caller(t, a), Spawn{Task: "t", Note: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SpawnAgent(ctl.caller(t, a), Spawn{Task: "t", Note: "p", Runner: "devvm"}); !errors.Is(err, ErrRunnerNotAllowed) {
		t.Errorf("spawn on devvm without runners.json: %v", err)
	}
	ctl.answer("ok")
	sub := f.next(t)
	if sub.cfg.Exec != nil {
		t.Errorf("subagent executor = %v", sub.cfg.Exec)
	}
	if rec := agentStatus(t, a, idea.ID, id); rec.Runner != "" {
		t.Errorf("runner = %q", rec.Runner)
	}
	sub.answer("done")
	f.next(t).answer("ok")
}

func TestWaitingForRunner(t *testing.T) {
	ex := &fakeExecutor{connect: make(chan error)}
	a, f, ideaID, ctl := runnerApp(t, nil, ex)
	id, err := a.SpawnAgent(ctl.caller(t, a), Spawn{Task: "t", Note: "p"})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	waiting := func() bool {
		recs, err := a.Agents(ideaID)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			if r.ID == id {
				return r.Waiting && r.Status == store.StatusRunning
			}
		}
		return false
	}
	waitFor(t, "agent waiting for its runner", waiting)
	ex.connect <- nil
	sub := f.next(t)
	if waiting() {
		t.Error("agent still waiting during its turn")
	}
	sub.answer("done")
	f.next(t).answer("ok")
}

func TestRunnerStartFails(t *testing.T) {
	ex := &fakeExecutor{connect: make(chan error, 1)}
	ex.connect <- errors.New("devvm-start: VM not found")
	a, f, ideaID, ctl := runnerApp(t, nil, ex)
	id, err := a.SpawnAgent(ctl.caller(t, a), Spawn{Task: "t", Note: "p"})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	ctl = f.next(t)
	if !strings.HasPrefix(ctl.prompt, "[agent "+id+" failed") || !strings.Contains(ctl.prompt, "runner devvm did not start: devvm-start: VM not found") {
		t.Errorf("control agent told %q", ctl.prompt)
	}
	ctl.answer("ok")
	rec := waitStatus(t, a, ideaID, id, store.StatusFailed)
	if !strings.Contains(rec.Error, "VM not found") || rec.Waiting {
		t.Errorf("failed record = %+v", rec)
	}
}

func TestCancelWhileWaitingForRunner(t *testing.T) {
	ex := &fakeExecutor{connect: make(chan error)}
	a, f, ideaID, ctl := runnerApp(t, nil, ex)
	c := ctl.caller(t, a)
	id, err := a.SpawnAgent(c, Spawn{Task: "t", Note: "p"})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	waitFor(t, "agent waiting", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		ag, _ := a.lookupLocked(ideaID, id)
		return ag.waiting
	})
	if _, err := a.CancelSubagent(c, id); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, a, ideaID, id, store.StatusCancelled)
	_ = f
}

// An agent whose runner has no executor fails rather than running claude on
// the host.
func TestRunnerWithoutExecutor(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, f := newApp(t, Options{Store: st, Runners: testRunners(t)})
	idea, err := st.CreateIdea("idea")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetIdeaRunners(idea.ID, []string{"devvm"}, "devvm"); err != nil {
		t.Fatal(err)
	}
	if err := a.Input(idea.ID, "", "", "go", nil); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	id, err := a.SpawnAgent(ctl.caller(t, a), Spawn{Task: "t", Note: "p"})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	ctl = f.next(t)
	if !strings.Contains(ctl.prompt, "no executor") {
		t.Errorf("control agent told %q", ctl.prompt)
	}
	ctl.answer("ok")
	waitStatus(t, a, idea.ID, id, store.StatusFailed)
}

// A new idea starts with the runners new_idea in runners.json names.
func TestStartIdeaTakesNewIdeaRunners(t *testing.T) {
	cfg, err := runners.Parse([]byte(`{
  "runners": {"devvm": {"type": "ssh", "start": ["/bin/true"], "connect": ["ssh", "vm"]}},
  "new_idea": {"allowed": ["host", "devvm"], "default": "devvm"}
}`), "/home/u")
	if err != nil {
		t.Fatal(err)
	}
	a, f := newApp(t, Options{Runners: cfg, Executors: map[string]RunnerExecutor{"devvm": &fakeExecutor{}}})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(idea.Runners.Allowed, []string{"host", "devvm"}) || idea.Runners.Default != "devvm" || len(idea.SettingsChanged) != 0 {
		t.Errorf("new idea: runners %+v, settings changed %v", idea.Runners, idea.SettingsChanged)
	}
	ctl := f.next(t)
	if !strings.Contains(ctl.prompt, "otherwise `devvm` is used") {
		t.Errorf("first control prompt:\n%s", ctl.prompt)
	}
	ctl.answer("ok")
}

// The new-idea form's choice of runners overrides new_idea, by the rules of
// SetIdeaRunners, and a refused choice creates no idea.
func TestStartIdeaWithRunners(t *testing.T) {
	a, f := newApp(t, Options{Runners: testRunners(t), Executors: map[string]RunnerExecutor{"devvm": &fakeExecutor{}}})
	for _, tc := range []struct {
		allowed []string
		def     string
	}{
		{nil, "host"},
		{[]string{"host"}, "devvm"},
		{[]string{"host", "gone"}, "host"},
	} {
		if _, err := a.StartIdeaWithRunners("idea", nil, store.IdeaRunners{Allowed: tc.allowed, Default: tc.def}); !errors.Is(err, ErrRunnerNotAllowed) {
			t.Errorf("%v, default %q: err %v, want ErrRunnerNotAllowed", tc.allowed, tc.def, err)
		}
	}
	if ideas, _ := a.Ideas(); len(ideas) != 0 {
		t.Fatalf("refused choices created %d ideas", len(ideas))
	}

	idea, err := a.StartIdeaWithRunners("idea", nil, store.IdeaRunners{Allowed: []string{"other", "host", "other"}, Default: "other"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(idea.Runners.Allowed, []string{"other", "host"}) || idea.Runners.Default != "other" {
		t.Errorf("runners %+v", idea.Runners)
	}
	f.next(t).answer("ok")

	// Host alone is stored as nothing, as before runners existed.
	idea, err = a.StartIdeaWithRunners("idea 2", nil, store.IdeaRunners{Allowed: []string{"host"}, Default: "host"})
	if err != nil {
		t.Fatal(err)
	}
	if idea.Runners.Allowed != nil || idea.Runners.Default != "" {
		t.Errorf("host only: runners %+v", idea.Runners)
	}
	f.next(t).answer("ok")
}

// statusExecutor is a fakeExecutor that reports a state.
type statusExecutor struct {
	fakeExecutor
	status runners.Status
}

func (s *statusExecutor) RunnerStatus() runners.Status { return s.status }

func TestRunnerStatus(t *testing.T) {
	want := runners.Status{State: runners.StateConnected, Version: "v1", ClaudeVersion: "2.1"}
	a, _ := newApp(t, Options{Runners: testRunners(t), Executors: map[string]RunnerExecutor{
		"devvm": &statusExecutor{status: want},
		"other": &fakeExecutor{},
	}})
	if got := a.RunnerStatus("devvm"); got != want {
		t.Errorf("devvm: %+v, want %+v", got, want)
	}
	for _, name := range []string{"host", "other", "nope"} {
		if got := a.RunnerStatus(name); got != (runners.Status{}) {
			t.Errorf("%s: %+v, want none", name, got)
		}
	}
	if a.RunnerConfig() != a.opts.Runners {
		t.Error("RunnerConfig is not the configuration")
	}
}

// The legend lists the runners the idea allows, in config order, with their
// state, and runners its agents still run on after being disallowed.
func TestIdeaRunnerStates(t *testing.T) {
	ex := &statusExecutor{status: runners.Status{State: runners.StateConnected, Version: "v1", ClaudeVersion: "2.1.353"}}
	a, f, ideaID, ctl := runnerApp(t, nil, ex)
	c := ctl.caller(t, a)
	if _, err := a.SpawnAgent(c, Spawn{Task: "code", Note: "build it"}); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	sub := f.next(t) // the devvm agent's turn runs

	got, err := a.IdeaRunnerStates(ideaID)
	if err != nil {
		t.Fatal(err)
	}
	want := []runners.IdeaRunner{
		{Name: "host", Description: "the user's machine, in its sandbox", Color: got[0].Color, Host: true, Configured: true, Allowed: true},
		{Name: "devvm", Description: "the VM", Color: got[1].Color, Configured: true, Allowed: true, Default: true,
			Status: ex.status, Stoppable: true, Running: 1},
	}
	if !slices.EqualFunc(got, want, func(a, b runners.IdeaRunner) bool { return a == b }) {
		t.Errorf("runners =\n%+v\nwant\n%+v", got, want)
	}
	if got[0].Color.Hue != "sky" || got[1].Color.Hue != "pink" {
		t.Errorf("colours %s, %s; want sky, pink", got[0].Color.Hue, got[1].Color.Hue)
	}

	sub.answer("built")
	f.next(t).answer("ok")
	if err := a.SetIdeaRunners(ideaID, []string{"host"}, "host"); err != nil {
		t.Fatal(err)
	}
	got, err = a.IdeaRunnerStates(ideaID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "host" || !got[0].Default || got[1].Name != "devvm" || got[1].Allowed || got[1].Running != 0 {
		t.Errorf("after devvm was disallowed: %+v; want host (default), then devvm, not allowed, for its agent", got)
	}
}

func TestIdeaRunnerStatesHostOnly(t *testing.T) {
	a, _ := newApp(t, Options{})
	idea, err := a.st.CreateIdea("idea")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := a.IdeaRunnerStates(idea.ID); err != nil || got != nil {
		t.Errorf("without runners.json: %v, %v; want no legend", got, err)
	}
}

// Stop runner stops only runners with an executor, and marks the runner as
// stopping while its stop command runs.
func TestStopRunner(t *testing.T) {
	ex := &fakeExecutor{stop: make(chan error)}
	a, _, ideaID, ctl := runnerApp(t, nil, ex)
	defer ctl.answer("ok")

	for _, name := range []string{"host", "other", "nope"} {
		if err := a.StopRunner(name); !errors.Is(err, runners.ErrNoSuchRunner) {
			t.Errorf("StopRunner(%s) = %v, want ErrNoSuchRunner", name, err)
		}
	}

	done := make(chan error)
	go func() { done <- a.StopRunner("devvm") }()
	stopping := func() bool {
		rs, err := a.IdeaRunnerStates(ideaID)
		if err != nil {
			t.Fatal(err)
		}
		return rs[1].Stopping
	}
	for !stopping() {
		runtime.Gosched()
	}
	if err := a.StopRunner("devvm"); err != nil { // a second click while it runs
		t.Errorf("second StopRunner: %v", err)
	}
	ex.stop <- errors.New("virsh failed")
	if err := <-done; err == nil || !strings.Contains(err.Error(), "runner devvm: stop: virsh failed") {
		t.Errorf("StopRunner = %v, want the stop command's error", err)
	}
	if stopping() {
		t.Error("still stopping after Stop returned")
	}
	ex.mu.Lock()
	defer ex.mu.Unlock()
	if ex.stops != 1 {
		t.Errorf("Stop called %d times, want 1", ex.stops)
	}
}

// Agents on a runner with a workdir work there; the others in the app's.
func TestRunnerWorkdir(t *testing.T) {
	cfg, err := runners.Parse([]byte(`{"runners": {
		"vm": {"type": "ssh", "start": ["/s"], "connect": ["ssh", "vm"]},
		"pod": {"type": "ssh", "start": ["/s"], "connect": ["ssh", "pod"], "workdir": "/root/melt/"}}}`), "/home/u")
	if err != nil {
		t.Fatal(err)
	}
	a, _ := newApp(t, Options{WorkDir: "/work", Runners: cfg})
	for _, tc := range []struct{ role, runner, want string }{
		{store.RoleSubagent, "pod", "/root/melt"},
		{store.RoleSubagent, "vm", "/work"},
		{store.RoleSubagent, "", "/work"},
		{store.RoleControl, "", "/work"},
	} {
		c, err := a.config(store.AgentRecord{Role: tc.role, Runner: tc.runner}, "token")
		if err != nil || c.Dir != tc.want {
			t.Errorf("%s on %q works in %q, want %q (err %v)", tc.role, tc.runner, c.Dir, tc.want, err)
		}
	}
}

// An agent that could not reach the app from its runner is not started, on its
// first turn or a later one.
func TestRunnerCannotReachApp(t *testing.T) {
	ex := &fakeExecutor{check: errors.New("connection refused")}
	a, f, ideaID, ctl := runnerApp(t, nil, ex)
	c := ctl.caller(t, a)
	id, err := a.SpawnAgent(c, Spawn{Task: "t", Note: "p"})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	ctl = f.next(t) // the control agent's, so no turn of the subagent began
	for _, want := range []string{"[agent " + id + " failed", "runner devvm: claude was not started", "connection refused", noToolsNote} {
		if !strings.Contains(ctl.prompt, want) {
			t.Errorf("control agent told %q, want %q in it", ctl.prompt, want)
		}
	}
	if rec := waitStatus(t, a, ideaID, id, store.StatusFailed); !strings.Contains(rec.Error, "connection refused") || rec.Waiting {
		t.Errorf("record = %+v", rec)
	}

	ex.mu.Lock()
	ex.check = nil
	ex.mu.Unlock()
	if err := a.SendToAgent(c, id, nil, "again", false); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	sub := f.next(t)
	if !sub.isNew || !strings.Contains(sub.prompt, "again") {
		t.Errorf("turn = %+v", sub)
	}
	// It checked what claude gets.
	ex.mu.Lock()
	checked := slices.Clone(ex.checked)
	ex.mu.Unlock()
	url, token, _ := strings.Cut(checked[len(checked)-1], " ")
	if url != mcpURLOf(t, sub.cfg) || !strings.Contains(sub.cfg.MCPConfig, "Bearer "+token+`"`) || len(checked) != 2 {
		t.Errorf("checked %q, config %s", checked, sub.cfg.MCPConfig)
	}
	sub.answer("done")
	f.next(t).answer("ok")
}

func TestCreateMemoFromResult(t *testing.T) {
	a, f, ideaID, ctl := runnerApp(t, nil, &fakeExecutor{})
	c := ctl.caller(t, a)
	id, err := a.SpawnAgent(c, Spawn{Task: "t", Note: "p"})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	sub := f.next(t)
	r := MemoReport{Status: store.MemoAnswer, Minor: true}
	if _, err := a.CreateMemoFromResult(c, "T", id, nil, r); err == nil || !strings.Contains(err.Error(), "no result") {
		t.Errorf("before its first result: %v", err)
	}
	const result = "# Doors\n\n| a | b |\n|---|---|\n| 1 | 2 |"
	sc := sub.caller(t, a)
	sub.answer(result)
	ctl = f.next(t)
	m, err := a.CreateMemoFromResult(c, "T", id, nil, r)
	if err != nil {
		t.Fatal(err)
	}
	if m.Content != result || m.Title != "T" || m.Runner != "devvm" || m.Status != store.MemoAnswer {
		t.Errorf("memo = %+v", m)
	}
	if _, err := a.CreateMemoFromResult(sc, "T", id, nil, r); !errors.Is(err, ErrNotControl) {
		t.Errorf("by a subagent: %v", err)
	}
	for _, other := range []string{"nobody", c.AgentID} {
		if _, err := a.CreateMemoFromResult(c, "T", other, nil, r); err == nil {
			t.Errorf("from the result of %s: no error", other)
		}
	}
	if ms, err := a.Memos(ideaID); err != nil || len(ms) != 1 {
		t.Errorf("%d memos, %v", len(ms), err)
	}
	ctl.answer("ok")
}
