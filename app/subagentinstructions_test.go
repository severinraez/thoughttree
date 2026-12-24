package app

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/store"
)

func TestSubagentInstructionsFor(t *testing.T) {
	idea := store.Idea{SubagentInstructions: []store.SubagentInstructions{
		{ID: "1", Runners: []string{"devvm"}, Text: "vm only"},
		{ID: "2", All: true, Text: "everywhere"},
	}}
	if got, want := subagentInstructions(idea, "devvm"), subagentInstructionsHead+"\n\neverywhere\n\nvm only"; got != want {
		t.Errorf("on devvm = %q, want %q", got, want)
	}
	if got := subagentInstructions(idea, ""); !strings.HasSuffix(got, "\n\neverywhere") {
		t.Errorf("on host = %q", got)
	}
	idea.SubagentInstructions = idea.SubagentInstructions[:1]
	if got := subagentInstructions(idea, ""); got != "" {
		t.Errorf("without any for host = %q", got)
	}
}

func TestSetSubagentInstructionsRules(t *testing.T) {
	w := startWork(t, Options{Runners: testRunners(t)})
	set := func(in store.SubagentInstructions) error { return w.a.SetSubagentInstructions(w.idea, in) }
	if err := set(store.SubagentInstructions{All: true, Text: " \n"}); !errors.Is(err, store.ErrNoInstructions) {
		t.Errorf("without a text: %v", err)
	}
	if err := set(store.SubagentInstructions{Text: "x"}); !errors.Is(err, ErrRunnerNotAllowed) {
		t.Errorf("without a runner: %v", err)
	}
	if err := set(store.SubagentInstructions{Runners: []string{"gone"}, Text: "x"}); !errors.Is(err, ErrRunnerNotAllowed) {
		t.Errorf("for an unknown runner: %v", err)
	}
	// One that was configured once stays until the user unticks it.
	if _, err := w.a.st.SetSubagentInstructions(w.idea, store.SubagentInstructions{Runners: []string{"gone"}, Text: "x"}); err != nil {
		t.Fatal(err)
	}
	idea, err := w.a.st.Idea(w.idea)
	if err != nil {
		t.Fatal(err)
	}
	in := idea.SubagentInstructions[0]
	in.Runners = []string{"gone", "devvm", "devvm"}
	if err := set(in); err != nil {
		t.Fatal(err)
	}
	idea, _ = w.a.st.Idea(w.idea)
	if got := idea.SubagentInstructions[0].Runners; !slices.Equal(got, []string{"gone", "devvm"}) {
		t.Errorf("runners = %v", got)
	}
}

// Subagents have the instructions in their system prompt, and those with a
// session are told of a change, once. The control agent hears nothing.
func TestSubagentsAreToldOfInstructions(t *testing.T) {
	w := startWork(t, Options{})
	w.job.answer("doors listed")
	w.ctl.answer("ok")
	waitStatus(t, w.a, w.idea, w.sub, store.StatusFinished)
	drain(t, w.a, w.f)
	c := Caller{IdeaID: w.idea, AgentID: w.control, Role: store.RoleControl}
	send := func(text string) string {
		t.Helper()
		if err := w.a.SendToAgent(c, w.sub, nil, text, false); err != nil {
			t.Fatal(err)
		}
		tr := w.f.next(t)
		if tr.isNew {
			t.Error("the subagent lost its session")
		}
		tr.answer("ok")
		waitStatus(t, w.a, w.idea, w.sub, store.StatusFinished)
		drain(t, w.a, w.f)
		return tr.prompt
	}
	if err := w.a.SetSubagentInstructions(w.idea, store.SubagentInstructions{All: true, Text: "- Keep memos short."}); err != nil {
		t.Fatal(err)
	}
	told := send("Now the windows.")
	wantContains(t, "note", told, "your instructions have changed", "The user changed their instructions", subagentInstructionsHead, "- Keep memos short.")
	if strings.Contains(told, "The app was updated") || !strings.HasSuffix(told, "\n\nNow the windows.") {
		t.Errorf("prompt = %s", told)
	}
	if got := send("More."); got != "More." {
		t.Errorf("told twice: %q", got)
	}

	// A new one has them from the start.
	if _, err := w.a.SpawnAgent(c, Spawn{Task: "roof", Note: "List roofs."}); err != nil {
		t.Fatal(err)
	}
	fresh := w.f.next(t)
	if !strings.HasSuffix(fresh.cfg.AppendSystemPrompt, "\n\n- Keep memos short.") || strings.Contains(fresh.prompt, "instructions have changed") {
		t.Errorf("new subagent: system prompt ends %q, prompt %q", fresh.cfg.AppendSystemPrompt[len(SubagentSystemPrompt):], fresh.prompt)
	}
	fresh.answer("ok")
	drain(t, w.a, w.f)

	idea, _ := w.a.st.Idea(w.idea)
	if err := w.a.DeleteSubagentInstructions(w.idea, idea.SubagentInstructions[0].ID); err != nil {
		t.Fatal(err)
	}
	wantContains(t, "note", send("And doors."), "The user removed their instructions for subagents.")

	if err := w.a.Input(w.idea, "", "", "more", nil); err != nil {
		t.Fatal(err)
	}
	ctl := w.f.next(t)
	if ctl.cfg.AppendSystemPrompt != ControlSystemPrompt || strings.Contains(ctl.prompt, "[hand over]") {
		t.Errorf("the control agent noticed: %q", ctl.prompt)
	}
	ctl.answer("ok")
}

// After an update of the app that comes with a change of the user's, a
// subagent is told of both.
func TestUpdateNoteWithUserInstructions(t *testing.T) {
	old := store.Instructions{Prompt: "- one"}
	n := updateNote(&old, store.Instructions{Prompt: "- two", User: "mine"})
	wantContains(t, "note", n, "The app was updated", "- two", "> - one", "The user changed their instructions", "mine")
}
