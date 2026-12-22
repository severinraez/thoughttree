package app

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/store"
)

// work is an app with an idea, whose control agent is in its first turn and
// has started one subagent, which is in its first turn too.
type work struct {
	dir      string
	a        *App
	f        *fakeStarter
	idea     string
	control  string
	sub      string
	ctl, job turn
}

func startWork(t *testing.T, opts Options) work {
	t.Helper()
	w := work{dir: t.TempDir()}
	st, err := store.Open(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	opts.Store = st
	w.a, w.f = newApp(t, opts)
	idea, err := w.a.StartIdea("house", nil)
	if err != nil {
		t.Fatal(err)
	}
	w.idea = idea.ID
	w.ctl = w.f.next(t)
	c := w.ctl.caller(t, w.a)
	w.control = c.AgentID
	if w.sub, err = w.a.SpawnAgent(c, Spawn{Task: "doors", Note: "List doors.", Tools: []string{"Read"}}); err != nil {
		t.Fatal(err)
	}
	w.job = w.f.next(t)
	return w
}

// reopen starts a new app on the ideas in dir.
func reopen(t *testing.T, dir string, opts Options) (*App, *fakeStarter) {
	t.Helper()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	opts.Store = st
	return newApp(t, opts)
}

// crash returns a copy of the ideas as they are on disk at the moment, which
// is what a new app finds if this one dies.
func (w work) crash(t *testing.T) string {
	t.Helper()
	w.a.mu.Lock()
	defer w.a.mu.Unlock()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(w.dir)); err != nil {
		t.Fatal(err)
	}
	return dir
}

func wantStatus(t *testing.T, a *App, idea, agent, status string) store.AgentRecord {
	t.Helper()
	rec := agentStatus(t, a, idea, agent)
	if rec.Status != status {
		t.Errorf("agent %s (%s) is %s; want %s", agent, rec.Task, rec.Status, status)
	}
	return rec
}

func wantContains(t *testing.T, what, s string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(s, want) {
			t.Errorf("%s lacks %q:\n%s", what, want, s)
		}
	}
}

// noTurn fails if an agent works.
func noTurn(t *testing.T, a *App, f *fakeStarter) {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, ag := range a.agents {
		if ag.active {
			t.Errorf("agent %s (%s) is working", ag.rec.ID, ag.rec.Task)
		}
	}
}

func TestStopMidTurnAndResume(t *testing.T) {
	w := startWork(t, Options{})
	if err := w.a.Input(w.idea, "", "", "and windows", nil); err != nil {
		t.Fatal(err)
	}
	w.a.Close()
	wantStatus(t, w.a, w.idea, w.sub, store.StatusSuspended)
	rec := wantStatus(t, w.a, w.idea, w.control, store.StatusSuspended)
	if working, waiting := rec.Unfinished(); !working || waiting != 1 || rec.Current != nil {
		t.Errorf("control record = %+v", rec)
	}

	a, f := reopen(t, w.dir, Options{})
	noTurn(t, a, f)
	if err := a.ResumeAgents(w.idea, w.sub); err != nil {
		t.Fatal(err)
	}
	job := f.next(t)
	if job.isNew || job.session != w.job.session || !slices.Equal(job.cfg.Tools, []string{"Read", "Agent", "Skill"}) {
		t.Errorf("resumed turn = %+v", job)
	}
	wantContains(t, "resumed prompt", job.prompt, "[continue after a restart", "cut you off", notRejected, "List doors.")
	wantStatus(t, a, w.idea, w.control, store.StatusSuspended)

	// A result does not start the suspended control agent.
	job.answer("oak")
	waitStatus(t, a, w.idea, w.sub, store.StatusFinished)
	noTurn(t, a, f)
	if _, waiting := wantStatus(t, a, w.idea, w.control, store.StatusSuspended).Unfinished(); waiting != 2 {
		t.Errorf("%d messages waiting; want the input and the result", waiting)
	}

	if err := a.ResumeAgents(w.idea, ""); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"house", "and windows", "oak"} {
		ctl := f.next(t)
		wantContains(t, "control prompt", ctl.prompt, want)
		ctl.answer("ok")
	}
	if rec := waitStatus(t, a, w.idea, w.control, store.StatusIdle); rec.Current != nil || len(rec.Queue) > 0 {
		t.Errorf("control record afterwards = %+v", rec)
	}
}

// After a crash, the records on disk are enough to go on, also in an agent's
// first turn.
func TestCrashInFirstTurn(t *testing.T) {
	w := startWork(t, Options{})
	w.job.cfg.OnEvent(agents.Event{Kind: agents.EventSession, Session: w.job.session})
	w.ctl.cfg.OnEvent(agents.Event{Kind: agents.EventSession, Session: "gone"})
	dir := w.crash(t)

	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	f := newFakeStarter()
	f.missing = []string{"gone"}
	a, err := New(Options{Store: st, Starter: f})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	if err := a.ResumeAgents(w.idea, w.sub); err != nil {
		t.Fatal(err)
	}
	if job := f.next(t); job.isNew || job.session != w.job.session || !strings.Contains(job.prompt, "List doors.") {
		t.Errorf("subagent's turn = %+v", job)
	}
	if err := a.ResumeAgents(w.idea, w.control); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	if !ctl.isNew {
		t.Error("resumed a session that has no conversation")
	}
	wantContains(t, "control prompt", ctl.prompt, "was not saved", "house")
}

func TestFinishDuringShutdown(t *testing.T) {
	w := startWork(t, Options{})
	w.ctl.answer("ok")
	waitStatus(t, w.a, w.idea, w.control, store.StatusIdle)
	w.a.mu.Lock()
	w.a.closed = true // as Close does, but the turn gets to its end
	w.a.mu.Unlock()
	w.job.answer("oak")
	waitStatus(t, w.a, w.idea, w.sub, store.StatusFinished)
	w.a.Close()
	if err := w.a.Input(w.idea, "", "", "late", nil); err != nil {
		t.Fatal(err)
	}
	rec := wantStatus(t, w.a, w.idea, w.control, store.StatusSuspended)
	if working, waiting := rec.Unfinished(); working || waiting != 2 {
		t.Errorf("control record = %+v", rec)
	}
	if _, err := w.a.SpawnAgent(Caller{IdeaID: w.idea, AgentID: w.control, Role: store.RoleControl}, Spawn{Task: "x", Note: "x"}); !errors.Is(err, errClosed) {
		t.Errorf("spawn while stopping: %v", err)
	}

	a, f := reopen(t, w.dir, Options{})
	if err := a.ResumeAgents(w.idea, ""); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	if !strings.HasPrefix(ctl.prompt, "[result from agent "+w.sub) {
		t.Errorf("control prompt = %q", ctl.prompt)
	}
	ctl.answer("ok")
	wantContains(t, "control prompt", f.next(t).prompt, "late")
}

func TestCancelThenStop(t *testing.T) {
	w := startWork(t, Options{})
	if err := w.a.CancelAgent(w.idea, w.sub); err != nil {
		t.Fatal(err)
	}
	w.a.Close()
	if rec := wantStatus(t, w.a, w.idea, w.sub, store.StatusCancelled); len(rec.Queue) > 0 || rec.Current != nil {
		t.Errorf("cancelled agent still has work: %+v", rec)
	}
}

func TestResumeOverLimit(t *testing.T) {
	w := startWork(t, Options{})
	c := w.ctl.caller(t, w.a)
	second, err := w.a.SpawnAgent(c, Spawn{Task: "windows", Note: "List windows."})
	if err != nil {
		t.Fatal(err)
	}
	w.f.next(t)
	w.a.Close()

	a, f := reopen(t, w.dir, Options{MaxSubagents: 1})
	if err := a.ResumeAgents(w.idea, ""); err != nil {
		t.Fatal(err)
	}
	var job turn
	for range 2 { // the control agent and one subagent, in any order
		tr := f.next(t)
		if tr.caller(t, a).Role == store.RoleSubagent {
			job = tr
			continue
		}
		wantContains(t, "control prompt", tr.prompt, "[note from the app: suspended agents]", second)
		if strings.Contains(tr.prompt, w.sub) {
			t.Error("the control agent is told that a resumed agent is suspended")
		}
		tr.answer("ok")
	}
	if id := job.caller(t, a).AgentID; id != w.sub {
		t.Errorf("resumed %s; want the oldest, %s", id, w.sub)
	}
	wantStatus(t, a, w.idea, second, store.StatusSuspended)
	if why := a.CannotResume(w.idea, second); !strings.Contains(why, "limit") {
		t.Errorf("CannotResume = %q", why)
	}
	job.answer("oak")
	f.next(t).answer("ok")
	waitFor(t, "the limit to free", func() bool { return a.CannotResume(w.idea, second) == "" })
	if err := a.ResumeAgents(w.idea, second); err != nil {
		t.Fatal(err)
	}
	wantContains(t, "prompt", f.next(t).prompt, "List windows.")
}

// The control agent hears at once that a subagent was left stopped, and can
// continue it later.
func TestLeaveSubagentStopped(t *testing.T) {
	w := startWork(t, Options{})
	w.ctl.answer("ok")
	waitStatus(t, w.a, w.idea, w.control, store.StatusIdle)
	w.a.Close()

	a, f := reopen(t, w.dir, Options{})
	c := Caller{IdeaID: w.idea, AgentID: w.control, Role: store.RoleControl}
	_, cancelErr := a.CancelSubagent(c, w.sub)
	for what, err := range map[string]error{
		"send_to_agent": a.SendToAgent(c, w.sub, nil, "go on", false), "cancel_agent": cancelErr,
	} {
		if err == nil || !strings.Contains(err.Error(), "suspended") {
			t.Errorf("%s to a suspended agent: %v", what, err)
		}
	}
	if err := a.LeaveStopped(w.idea, w.sub); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	wantContains(t, "control prompt", ctl.prompt, "[agents left stopped by the user]", w.sub, `"doors"`, "cut off")
	if strings.Contains(ctl.prompt, "[note from the app: suspended agents]") {
		t.Error("the control agent is told that the agent is still suspended")
	}
	wantStatus(t, a, w.idea, w.sub, store.StatusCancelled)

	// Again does nothing.
	if err := errors.Join(a.LeaveStopped(w.idea, w.sub), a.ResumeAgents(w.idea, w.sub)); err != nil {
		t.Error(err)
	}
	wantStatus(t, a, w.idea, w.sub, store.StatusCancelled)

	if err := a.SendToAgent(c, w.sub, nil, "go on after all", false); err != nil {
		t.Fatal(err)
	}
	job := f.next(t)
	if job.session != w.job.session || !strings.HasSuffix(job.prompt, "go on after all") {
		t.Errorf("continued turn = %+v", job)
	}
	wantContains(t, "continued prompt", job.prompt, "[left stopped", notRejected, "List doors.")
	job.answer("oak")
	waitFor(t, "the note to be dropped", func() bool { return agentStatus(t, a, w.idea, w.sub).Note == "" })
	ctl.answer("ok")
}

// Nothing runs after "leave all stopped", or after leaving the agents one by
// one, if the control agent is among them. It gets its messages when the user
// writes.
func TestLeaveAllStopped(t *testing.T) {
	for _, order := range []string{"all", "control first", "control last"} {
		t.Run(order, func(t *testing.T) {
			w := startWork(t, Options{})
			if err := w.a.Input(w.idea, "", "", "and windows", nil); err != nil {
				t.Fatal(err)
			}
			w.a.Close()
			a, f := reopen(t, w.dir, Options{})
			for _, id := range map[string][]string{
				"all": {""}, "control first": {w.control, w.sub}, "control last": {w.sub, w.control},
			}[order] {
				if err := a.LeaveStopped(w.idea, id); err != nil {
					t.Fatal(err)
				}
			}
			noTurn(t, a, f)
			wantStatus(t, a, w.idea, w.sub, store.StatusCancelled)
			wantStatus(t, a, w.idea, w.control, store.StatusIdle)

			// That also survives a restart.
			a.Close()
			a, f = reopen(t, w.dir, Options{})
			noTurn(t, a, f)
			wantStatus(t, a, w.idea, w.control, store.StatusIdle)

			if err := a.Input(w.idea, "", "", "hello", nil); err != nil {
				t.Fatal(err)
			}
			for i, wants := range [][]string{{"[left stopped", "house", "and windows"}, {"[agents left stopped by the user]"}, {"hello"}} {
				ctl := f.next(t)
				wantContains(t, "control prompt", ctl.prompt, wants...)
				if i > 0 && strings.Contains(ctl.prompt, "[left stopped") {
					t.Error("the note is repeated")
				}
				ctl.answer("ok")
			}
		})
	}
}

// Writing to the idea resumes the control agent, with its waiting messages
// first, but not the subagents.
func TestInputResumesControlAgent(t *testing.T) {
	w := startWork(t, Options{})
	w.a.Close()
	a, f := reopen(t, w.dir, Options{})
	if err := a.Input(w.idea, "", "", "hello", nil); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	wantContains(t, "first prompt", ctl.prompt, "[continue after a restart", "house", "[note from the app: suspended agents]", w.sub)
	ctl.answer("ok")
	ctl = f.next(t)
	wantContains(t, "second prompt", ctl.prompt, "hello")
	if strings.Contains(ctl.prompt, "suspended agents") {
		t.Error("the note about suspended agents is repeated")
	}
	ctl.answer("ok")
	wantStatus(t, a, w.idea, w.sub, store.StatusSuspended)
}

// Records of older versions have neither messages nor, for subagents, tools.
func TestRestoreOldRecords(t *testing.T) {
	w := startWork(t, Options{})
	w.a.Close()
	for id, change := range map[string]func(*store.AgentRecord){
		w.sub:     func(r *store.AgentRecord) { r.Tools = nil },
		w.control: func(r *store.AgentRecord) { r.SessionID = "" },
	} {
		rec := agentStatus(t, w.a, w.idea, id)
		rec.Status, rec.Queue = store.StatusRunning, nil
		change(&rec)
		if _, err := w.a.st.SaveAgent(rec); err != nil {
			t.Fatal(err)
		}
	}
	a, f := reopen(t, w.dir, Options{})
	if why := a.CannotResume(w.idea, w.sub); !strings.Contains(why, "tools") {
		t.Errorf("subagent: CannotResume = %q", why)
	}
	if why := a.CannotResume(w.idea, w.control); !strings.Contains(why, "not saved") {
		t.Errorf("control agent: CannotResume = %q", why)
	}
	if err := a.ResumeAgents(w.idea, ""); err != nil {
		t.Fatal(err)
	}
	noTurn(t, a, f)
	if err := a.LeaveStopped(w.idea, w.control); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, a, w.idea, w.control, store.StatusIdle)
}

// If the app dies while a control agent hands over, its successor still gets
// the messages and the summary.
func TestCrashDuringRotation(t *testing.T) {
	w := startWork(t, Options{})
	w.a.Close()
	rec := agentStatus(t, w.a, w.idea, w.control)
	rec.Status, rec.Result = store.StatusFinished, "Doors are under way."
	rec.Queue = []store.Message{{Text: rotateReason, FinishWork: true, Handover: true}, {Text: "waiting input"}}
	if _, err := w.a.st.SaveAgent(rec); err != nil {
		t.Fatal(err)
	}
	a, f := reopen(t, w.dir, Options{})
	wantStatus(t, a, w.idea, w.control, store.StatusFinished)
	if err := a.Input(w.idea, "", "", "hello", nil); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	if !ctl.isNew || ctl.caller(t, a).AgentID == w.control {
		t.Errorf("turn = %+v", ctl)
	}
	wantContains(t, "successor's prompt", ctl.prompt, "Doors are under way.", "waiting input")
	ctl.answer("ok")
	wantContains(t, "second prompt", f.next(t).prompt, "hello")
	if rec := agentStatus(t, a, w.idea, w.control); len(rec.Queue) > 0 {
		t.Errorf("the retired agent keeps its messages: %+v", rec.Queue)
	}
}
