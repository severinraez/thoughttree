package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

// startSubagent starts an idea and a subagent, and returns the control agent's
// caller, the subagent's first turn and its caller. The control agent's turn
// is answered.
func startSubagent(t *testing.T, a *App, f *fakeStarter) (Caller, turn, Caller) {
	t.Helper()
	if _, err := a.StartIdea("idea", nil); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	c := ctl.caller(t, a)
	if _, err := a.SpawnAgent(c, Spawn{Task: "work", Note: "do it"}); err != nil {
		t.Fatal(err)
	}
	ctl.answer("ok")
	sub := f.next(t)
	return c, sub, sub.caller(t, a)
}

func TestSubagentMemoChangesReachControlAgentAtEndOfTurn(t *testing.T) {
	a, f := newApp(t, Options{})
	c, sub, sc := startSubagent(t, a, f)
	root, err := a.CreateMemo(c, "Root", "question", nil, MemoReport{Minor: true})
	if err != nil {
		t.Fatal(err)
	}

	// A report is required, with a known status.
	if _, err := a.CreateMemo(sc, "x", "y", nil, MemoReport{Minor: true, Status: "done", Summary: "s"}); err == nil {
		t.Error("unknown status accepted")
	}
	if _, err := a.CreateMemo(sc, "x", "y", nil, MemoReport{Minor: true, Status: store.MemoAnswer, Summary: " "}); err == nil {
		t.Error("empty summary accepted")
	}

	created, err := a.CreateMemo(sc, "Answer", "draft", []string{root.ID}, MemoReport{Minor: true, Status: store.MemoOptions, Summary: "first"})
	if err != nil {
		t.Fatal(err)
	}
	text := "final"
	if _, err := a.UpdateMemo(sc, created.ID, created.Version, nil, &text, MemoReport{Minor: true, Status: store.MemoWaitingForUser, Summary: "Two options.\nPick one.", Questions: []string{" Which one?\n", " "}}); err != nil {
		t.Fatal(err)
	}
	// The status and the questions are stored on the memo.
	if m := mustMemo(t, a, created.ID); m.Status != store.MemoWaitingForUser || !slices.Equal(m.Questions, []string{"Which one?"}) {
		t.Errorf("memo status %q, questions %q", m.Status, m.Questions)
	}
	r := mustMemo(t, a, root.ID)
	if _, err := a.UpdateMemo(sc, root.ID, r.Version, nil, &text, MemoReport{Minor: true, Status: store.MemoAnswer, Summary: "Answered."}); err != nil {
		t.Fatal(err)
	}
	sub.answer("Nothing else.")

	ctl := f.next(t)
	want := fmt.Sprintf(`[result from agent %s, task "work"]
Memos changed:
- created %s "Answer" (linked to %s), waiting for user, with questions for the user: Two options. Pick one.
- updated %s "Root", answer: Answered.

Nothing else.`, sc.AgentID, created.ID, root.ID, root.ID)
	if ctl.prompt != want {
		t.Errorf("control prompt:\n%s\nwant:\n%s", ctl.prompt, want)
	}
	ctl.answer("ok")
	if rec := waitStatus(t, a, sc.IdeaID, sc.AgentID, store.StatusFinished); len(rec.Changes) != 0 {
		t.Errorf("changes kept after the report: %+v", rec.Changes)
	}

	// After its turn it may not write.
	if _, err := a.CreateMemo(sc, "late", "", nil, MemoReport{Minor: true, Status: store.MemoAnswer, Summary: "s"}); !errors.Is(err, errNotWorking) {
		t.Errorf("write after the turn: %v", err)
	}

	// A follow-up reports only its own changes.
	if err := a.SendToAgent(c, sc.AgentID, nil, "more", false); err != nil {
		t.Fatal(err)
	}
	f.next(t).answer("No changes needed.")
	ctl = f.next(t)
	if !strings.HasSuffix(ctl.prompt, "]\nMemos changed: none\n\nNo changes needed.") {
		t.Errorf("follow-up report: %q", ctl.prompt)
	}
	ctl.answer("ok")
}

func mustMemo(t *testing.T, a *App, id string) store.Memo {
	t.Helper()
	ideas, err := a.Ideas()
	if err != nil || len(ideas) != 1 {
		t.Fatalf("ideas: %v, %v", ideas, err)
	}
	m, err := a.st.Memo(ideas[0].ID, id)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestFailedSubagentReportsMemoChanges(t *testing.T) {
	a, f := newApp(t, Options{})
	_, sub, sc := startSubagent(t, a, f)
	m, err := a.CreateMemo(sc, "Half", "", nil, MemoReport{Minor: true, Status: store.MemoAnswer, Summary: "Half done."})
	if err != nil {
		t.Fatal(err)
	}
	sub.reply <- reply{err: errors.New("boom")}
	ctl := f.next(t)
	if !strings.HasPrefix(ctl.prompt, "[agent "+sc.AgentID+" failed") || !strings.Contains(ctl.prompt, "boom\nMemos changed:\n- created "+m.ID) {
		t.Errorf("failure report: %q", ctl.prompt)
	}
	ctl.answer("ok")
}

func TestUserCancelReportsMemoChanges(t *testing.T) {
	a, f := newApp(t, Options{})
	_, _, sc := startSubagent(t, a, f)
	m, err := a.CreateMemo(sc, "Half", "", nil, MemoReport{Minor: true, Status: store.MemoAnswer, Summary: "Half done."})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.CancelAgent(sc.IdeaID, sc.AgentID); err != nil {
		t.Fatal(err)
	}
	ctl := f.next(t)
	want := fmt.Sprintf("[agent %s was cancelled by the user, task \"work\"]\nMemos changed:\n- created %s \"Half\", answer: Half done.", sc.AgentID, m.ID)
	if ctl.prompt != want {
		t.Errorf("cancel report:\n%s\nwant:\n%s", ctl.prompt, want)
	}
	ctl.answer("ok")
	if _, err := a.CreateMemo(sc, "late", "", nil, MemoReport{Minor: true, Status: store.MemoAnswer, Summary: "s"}); !errors.Is(err, errNotWorking) {
		t.Errorf("write after cancel: %v", err)
	}
	waitFor(t, "subagent to stop", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return !a.agents[key(sc.IdeaID, sc.AgentID)].active
	})
}

func TestCancelSubagentReturnsMemoChanges(t *testing.T) {
	a, f := newApp(t, Options{})
	c, _, sc := startSubagent(t, a, f)
	m, err := a.CreateMemo(sc, "Half", "", nil, MemoReport{Minor: true, Status: store.MemoAnswer, Summary: "Half done."})
	if err != nil {
		t.Fatal(err)
	}
	changes, err := a.CancelSubagent(c, sc.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].MemoID != m.ID || !changes[0].Created {
		t.Errorf("changes = %+v", changes)
	}
	waitFor(t, "subagent to stop", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return !a.agents[key(sc.IdeaID, sc.AgentID)].active
	})
	// The control agent was told by the tool; no message follows.
	select {
	case tr := <-f.turns:
		t.Errorf("control agent got a message: %q", tr.prompt)
		tr.answer("ok")
	default:
	}
	if rec := agentStatus(t, a, sc.IdeaID, sc.AgentID); len(rec.Changes) != 0 {
		t.Errorf("changes kept: %+v", rec.Changes)
	}
}

// Changes outlive a restart during the turn, and are reported when the
// resumed turn ends.
func TestMemoChangesSurviveRestart(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, f := newApp(t, Options{Store: st})
	_, _, sc := startSubagent(t, a, f)
	m, err := a.CreateMemo(sc, "Half", "", nil, MemoReport{Minor: true, Status: store.MemoAnswer, Summary: "Half done."})
	if err != nil {
		t.Fatal(err)
	}
	a.Close()

	a2, f2 := newApp(t, Options{Store: st})
	if err := a2.ResumeAgents(sc.IdeaID, sc.AgentID); err != nil {
		t.Fatal(err)
	}
	f2.next(t).answer("Done now.")
	ctl := f2.next(t)
	if !strings.Contains(ctl.prompt, "- created "+m.ID+" \"Half\", answer: Half done.") {
		t.Errorf("report after restart: %q", ctl.prompt)
	}
	ctl.answer("ok")
}
