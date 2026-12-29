package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/store"
)

func helperBackend() *fakeBackend {
	b := houseBackend()
	b.transcriptEvents = make(chan struct{})
	b.helpers = map[string][]store.HelperRecord{"a3": {
		{ID: "h1", AgentID: "a3", ToolID: "t1", Task: "Read the <licences>", Type: "general-purpose", Status: store.StatusFinished, UsedModel: "claude-haiku-5-5", Context: 19200, ToolCalls: 4,
			Changes: []store.MemoChange{{MemoID: "m1"}}},
		{ID: "h2", AgentID: "a3", ToolID: "t2", Task: "Check releases", Status: store.StatusRunning, ToolCalls: 1},
	}}
	return b
}

func checkStream(t *testing.T, body string, want, without []string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(body, s) {
			t.Errorf("stream lacks %q", s)
		}
	}
	for _, s := range without {
		if strings.Contains(body, s) {
			t.Errorf("stream has %q", s)
		}
	}
	if t.Failed() {
		t.Log(body)
	}
}

// The agent's transcript comes with the bar of its helpers and their cards.
func TestTranscriptWithHelpers(t *testing.T) {
	b := helperBackend()
	b.transcript = []store.TranscriptEntry{
		{Kind: store.EntryToolUse, Tool: "Agent", ToolID: "t1", Input: json.RawMessage(`{"description":"Read the licences","prompt":"p"}`)},
		{Kind: store.EntryToolUse, Tool: "Skill", ToolID: "t2", Input: json.RawMessage(`{"skill":"forky"}`)},
	}
	body := stream(t, b, "/ideas/i1/agents/a3/transcript", "", func() { time.Sleep(50 * time.Millisecond) })
	checkStream(t, body, []string{
		"event: helpers\n",
		`data-helper-card="t1"`,
		`data-show-transcript="/ideas/i1/agents/a3/helpers/h1/transcript"`,
		`data-show-transcript="/ideas/i1/agents/a3/transcript" aria-pressed="true"`,
		`data-tip-follow`,
		"Read the &lt;licences&gt;", "4 calls · 19k", "1 call ·",
		`data-call="t1" data-call-agent`,
	}, []string{`data-call="t2" data-call-agent`, "<licences>"})
	if n := strings.Count(body, "event: helpers"); n != 1 {
		t.Errorf("%d helpers events, want 1", n)
	}
	// The running one comes first.
	if strings.Index(body, "Check releases") > strings.Index(body, "Read the &lt;licences") {
		t.Error("the finished helper is before the running one")
	}

	b.helpers = nil
	body = stream(t, b, "/ideas/i1/agents/a3/transcript", "", func() { time.Sleep(50 * time.Millisecond) })
	checkStream(t, body, nil, []string{"event: helpers"})
}

func TestHelperTranscript(t *testing.T) {
	b := helperBackend()
	b.helperTranscript = []store.TranscriptEntry{{Kind: store.EntryPrompt, Text: "Look at them"}}
	b.transcript = []store.TranscriptEntry{{Kind: store.EntryText, Text: "the agent's own"}}
	wait := func() { time.Sleep(50 * time.Millisecond) }

	body := stream(t, b, "/ideas/i1/agents/a3/helpers/h1/transcript", "", wait)
	checkStream(t, body, []string{
		"Helper of", "Look at them", "4 tool calls", "19k tokens", "claude-haiku-5-5",
		`data-show-transcript="/ideas/i1/agents/a3/helpers/h1/transcript" aria-pressed="true"`,
	}, []string{"the agent's own", "/stop", "general-purpose"})

	body = stream(t, b, "/ideas/i1/agents/a3/helpers/h2/transcript", "", wait)
	checkStream(t, body, []string{`action="/ideas/i1/agents/a3/helpers/h2/stop"`, "1 tool call<"}, nil)

	if w := get(t, Handler(b), "/ideas/i1/agents/a3/helpers/nope/transcript"); w.Code != http.StatusNotFound {
		t.Errorf("unknown helper: status %d", w.Code)
	}
}

func TestStopHelper(t *testing.T) {
	b := helperBackend()
	w := post(t, Handler(b), "/ideas/i1/agents/a3/helpers/h2/stop", nil)
	if w.Code != http.StatusSeeOther || len(b.stoppedHelpers) != 1 || b.stoppedHelpers[0] != "i1/a3/h2" {
		t.Errorf("status %d, stopped %v", w.Code, b.stoppedHelpers)
	}
}

// The memos in a helper's head are its own, not all of its agent's.
func TestHelperMemos(t *testing.T) {
	memos := []store.Memo{{ID: "m1", Title: "One"}, {ID: "m2", Title: "Two"}, {ID: "n1", Title: "Notes", Kind: store.KindNotes}}
	acts := []store.Activity{
		{AgentID: "a", MemoID: "m1", Kind: store.ActivityUpdated, Helper: "h1", HelperTask: "Licences"},
		{AgentID: "a", MemoID: "m2", Kind: store.ActivityUpdated},
	}
	h := store.HelperRecord{ID: "h1", AgentID: "a", Changes: []store.MemoChange{{MemoID: "m1"}, {MemoID: "n1"}}}
	got := newHelperMemos(h, acts, nil, memos, nil, nil, time.Now())
	if len(got) != 2 {
		t.Errorf("got %d memos, want m1 and n1: %+v", len(got), got)
	}
}
