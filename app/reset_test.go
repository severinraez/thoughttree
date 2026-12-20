package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

// noNewTurn fails if an agent starts a turn within a short time.
func noNewTurn(t *testing.T, f *fakeStarter) {
	t.Helper()
	select {
	case tr := <-f.turns:
		t.Fatalf("unexpected turn: %q", tr.prompt)
	case <-time.After(50 * time.Millisecond):
	}
}

func waitResetDone(t *testing.T, a *App, ideaID string) {
	t.Helper()
	waitFor(t, "reset to end", func() bool { _, ok := a.Resetting(ideaID); return !ok })
}

// archived returns the files in the idea's archive folders.
func archived(t *testing.T, st *store.Store, dir, ideaID string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, ideaID, "dropped", "*", "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestResetWaitsForTurnsAndArchives(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a, f := newApp(t, Options{Store: st})
	idea, err := a.StartIdea("What does a house need?", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	sub, err := a.SpawnAgent(c, Spawn{Task: "parts", Note: "List the parts."})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("Spawned.")
	str := f.next(t) // the subagent's turn

	if err := a.ResetAgents(idea.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.ResetAgents(idea.ID); err != nil { // a double click
		t.Fatal(err)
	}
	if n, ok := a.Resetting(idea.ID); !ok || n != 1 {
		t.Errorf("Resetting = %d, %v; want 1, true", n, ok)
	}
	if i, _ := a.st.Idea(idea.ID); !i.Resetting {
		t.Error("idea.json does not record the reset")
	}
	if err := a.Input(idea.ID, "", "", "more", nil); !errors.Is(err, ErrResetting) {
		t.Errorf("input during reset: %v", err)
	}

	// The subagent finishes its turn, and the old control agent gets the result.
	str.answer("door, window")
	ctl = f.next(t)
	if ctl.session != "session-1" || !strings.Contains(ctl.prompt, "door, window") || !strings.Contains(ctl.prompt, "resetting the agents") {
		t.Errorf("control turn during reset: session %s, prompt %q", ctl.session, ctl.prompt)
	}
	if _, err := a.SpawnAgent(c, Spawn{Task: "x", Note: "y"}); err == nil || !strings.Contains(err.Error(), "resetting") {
		t.Errorf("spawn during reset: %v", err)
	}
	if err := a.SendToAgent(c, sub, nil, "more", false); err == nil || !strings.Contains(err.Error(), "resetting") {
		t.Errorf("send_to_agent during reset: %v", err)
	}
	if _, ok := a.Resetting(idea.ID); !ok {
		t.Error("reset ended before the control agent's last turn")
	}
	ctl.answer("Put it in a memo.")
	waitResetDone(t, a, idea.ID)

	recs, err := a.Agents(idea.ID)
	if err != nil || len(recs) != 0 {
		t.Errorf("agents after reset: %v, %v", recs, err)
	}
	if i, _ := a.st.Idea(idea.ID); i.Resetting {
		t.Error("idea.json still records the reset")
	}
	files := archived(t, st, dir, idea.ID)
	var names []string
	for _, f := range files {
		names = append(names, filepath.Base(filepath.Dir(f))+"/"+filepath.Base(f))
	}
	if len(files) != 4 { // two records, two transcripts
		t.Errorf("archived %v", names)
	}
	if _, ok := a.Authenticate(ctl.callerToken(t)); ok {
		t.Error("the old control agent's token still works")
	}

	// The next input starts a new control agent with its first prompt.
	if err := a.Input(idea.ID, "", "", "again", nil); err != nil {
		t.Fatal(err)
	}
	ctl = f.next(t)
	if !ctl.isNew || anonInputs(ctl.prompt) != "[input ID on the idea]\nagain" {
		t.Errorf("new control agent: new=%v prompt=%q", ctl.isNew, ctl.prompt)
	}
	ctl.answer("ok")
}

func TestResetDropsQueuedInputs(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	if err := a.Input(idea.ID, "", "", "queued", nil); err != nil {
		t.Fatal(err)
	}
	if err := a.ResetAgents(idea.ID); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	waitResetDone(t, a, idea.ID)
	noNewTurn(t, f)
}

func TestResetWithoutAgentsEndsAtOnce(t *testing.T) {
	a, _ := newApp(t, Options{})
	idea, err := a.st.CreateIdea("empty")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ResetAgents(idea.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.Resetting(idea.ID); ok {
		t.Error("still resetting")
	}
}

func TestForceCancel(t *testing.T) {
	a, f := newApp(t, Options{})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	sub, err := a.SpawnAgent(c, Spawn{Task: "slow", Note: "take long"})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ForceCancelAgent(idea.ID, sub); err == nil {
		t.Error("force cancel outside a reset succeeded")
	}
	ctl.answer("Spawned.")
	str := f.next(t)
	waitStatus(t, a, idea.ID, c.AgentID, store.StatusIdle)

	if err := a.ResetAgents(idea.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.ForceCancelAgent(idea.ID, sub); err != nil {
		t.Fatal(err)
	}
	select {
	case <-str.ctx.Done():
	case <-time.After(timeout):
		t.Fatal("the subagent's turn was not interrupted")
	}
	waitResetDone(t, a, idea.ID)
	noNewTurn(t, f) // the control agent was not told
}

func TestResetContinuesAfterRestart(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a, f := newApp(t, Options{Store: st})
	idea, err := a.StartIdea("idea", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	sub, err := a.SpawnAgent(c, Spawn{Task: "slow", Note: "take long"})
	if err != nil {
		t.Fatal(err)
	}
	ctl.answer("Spawned.")
	f.next(t) // the subagent works
	waitStatus(t, a, idea.ID, c.AgentID, store.StatusIdle)
	if err := a.ResetAgents(idea.ID); err != nil {
		t.Fatal(err)
	}
	a.Close() // cuts off the subagent

	a, f = newApp(t, Options{Store: st})
	if n, ok := a.Resetting(idea.ID); !ok || n != 1 {
		t.Fatalf("after restart: Resetting = %d, %v; want 1, true", n, ok)
	}
	if err := a.LeaveStopped(idea.ID, sub); err != nil {
		t.Fatal(err)
	}
	ctl = f.next(t) // told that the subagent was left stopped
	if !strings.Contains(ctl.prompt, "left stopped") || !strings.Contains(ctl.prompt, "resetting the agents") {
		t.Errorf("control prompt = %q", ctl.prompt)
	}
	ctl.answer("ok")
	waitResetDone(t, a, idea.ID)
	if _, err := os.Stat(filepath.Join(dir, idea.ID, "agents")); err != nil {
		t.Errorf("agents folder after reset: %v", err)
	}
}

// callerToken returns the MCP token in the turn's configuration.
func (tr turn) callerToken(t *testing.T) string {
	t.Helper()
	var cfg struct {
		MCPServers map[string]struct {
			Headers map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(tr.cfg.MCPConfig), &cfg); err != nil {
		t.Fatalf("mcp config: %v", err)
	}
	return strings.TrimPrefix(cfg.MCPServers["thoughttree"].Headers["Authorization"], "Bearer ")
}
