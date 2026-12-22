package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

func openCLI(t *testing.T, a *App, ideaID string) (Caller, string) {
	t.Helper()
	cmd, err := a.AddCLIKey(ideaID)
	if err != nil {
		t.Fatal(err)
	}
	_, key, _ := strings.Cut(strings.TrimSuffix(cmd, `"`), "Bearer ")
	c, ok := a.Authenticate(key)
	if !ok || c.Role != store.RoleCLI || c.IdeaID != ideaID || c.AgentID != "" {
		t.Fatalf("Authenticate = %+v, %v", c, ok)
	}
	if c, err = a.OpenCLISession(c, "claude-code 1", func() {}); err != nil || c.AgentID == "" {
		t.Fatalf("OpenCLISession = %+v, %v", c, err)
	}
	return c, key
}

// The control agent is told once, with its next message, what CLI sessions
// changed.
func TestCLINote(t *testing.T) {
	w := startWork(t, Options{})
	c, _ := openCLI(t, w.a, w.idea)
	m, err := w.a.CreateMemo(c, "Doors", "oak", nil, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.a.EditMemo(c, m.ID, nil, []Replacement{{"oak", "ash"}}, MemoReport{Minor: true}); err != nil {
		t.Fatal(err)
	}
	w.ctl.answer("ok")
	if err := w.a.Input(w.idea, "", "", "go on", nil); err != nil {
		t.Fatal(err)
	}
	next := w.f.next(t)
	if want := "\n- created " + m.ID + ` "Doors"` + "\n"; !strings.Contains(next.prompt, "[note from the app: CLI sessions]") || !strings.Contains(next.prompt, want) {
		t.Errorf("prompt = %q, want %q", next.prompt, want)
	}
	next.answer("ok")
	if err := w.a.Input(w.idea, "", "", "and on", nil); err != nil {
		t.Fatal(err)
	}
	if next = w.f.next(t); strings.Contains(next.prompt, "CLI sessions") {
		t.Errorf("told again: %q", next.prompt)
	}
	next.answer("ok")
	w.job.answer("done")
}

// Keys and names outlive a restart, connections do not.
func TestCLIAfterRestart(t *testing.T) {
	w := startWork(t, Options{})
	c, key := openCLI(t, w.a, w.idea)
	idle, _ := openCLI(t, w.a, w.idea)
	w.a.SetCLIDir(c, "/src/house")
	if err := w.a.RenameCLISession(w.idea, c.AgentID, " my  IDE "); err != nil {
		t.Fatal(err)
	}
	if err := w.a.RemoveCLISession(w.idea, c.AgentID); err == nil {
		t.Error("removed a connected session")
	}
	m, err := w.a.CreateMemo(c, "Doors", "", nil, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := reopen(t, w.crash(t), Options{})
	cs, err := a.CLISessions(w.idea)
	if err != nil || len(cs) != 1 || cs[0].ID != c.AgentID || cs[0].Connected() || cs[0].DisplayName() != "my IDE" || cs[0].Dir != "/src/house" {
		t.Errorf("sessions = %+v, %v; want %s closed, and %s gone", cs, err, c.AgentID, idle.AgentID)
	}
	if got, ok := a.Authenticate(key); !ok || got.CLIKey != c.CLIKey {
		t.Errorf("the key after a restart: %+v, %v", got, ok)
	}
	if err := a.RemoveCLISession(w.idea, c.AgentID); err != nil {
		t.Fatal(err)
	}
	if err := a.RenameCLISession(w.idea, c.AgentID, "x"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("rename a removed session: %v", err)
	}
	mustMemo(t, a, m.ID)
	w.ctl.answer("ok")
	w.job.answer("done")
}
