package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// stream requests a transcript, calls during while the handler waits for
// events, and returns what the handler sent.
func stream(t *testing.T, b *fakeBackend, path, lastEventID string, during func()) string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := httptest.NewRequest("GET", path, nil).WithContext(ctx)
	if lastEventID != "" {
		r.Header.Set("Last-Event-ID", lastEventID)
	}
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		Handler(b).ServeHTTP(w, r)
		close(done)
	}()
	during()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not stop after the request was cancelled")
	}
	return w.Body.String()
}

func TestTranscript(t *testing.T) {
	now := time.Now()
	yesterday := now.Add(-25 * time.Hour)
	yesterdayFormat := "Jan 2"
	if yesterday.Year() != now.Year() { // at the start of January
		yesterdayFormat = "Jan 2, 2006"
	}
	b := houseBackend()
	b.transcriptEvents = make(chan struct{}) // unbuffered, see TestEvents
	b.transcript = []store.TranscriptEntry{
		{Kind: store.EntryPrompt, Text: "Find prices", Time: yesterday},
		{Kind: store.EntryThinking, Text: "Let me *see*."},
		{Kind: store.EntryToolUse, Tool: "WebSearch", ToolID: "t1", Input: json.RawMessage(`{"query":"balcony <b>price</b>"}`)},
		{Kind: store.EntryToolUse, Tool: "mcp__thoughttree__get_idea", ToolID: "t2", Input: json.RawMessage(`{}`)},
		{Kind: store.EntryToolResult, ToolID: "t1", Text: "first\r\nsecond\rthird\n<script>alert(1)</script>"},
		{Kind: store.EntryToolResult, ToolID: "t2", Text: "nope", IsError: true, Time: time.Date(2025, 1, 2, 15, 4, 5, 0, time.Local)},
	}
	b.partial = &store.TranscriptEntry{Kind: store.EntryText, Text: "So **fa"}

	signal := func() {
		t.Helper()
		select {
		case b.transcriptEvents <- struct{}{}:
		case <-time.After(5 * time.Second):
			t.Fatal("handler did not receive the event")
		}
	}
	body := stream(t, b, "/ideas/i1/agents/a3/transcript", "", func() {
		signal()
		b.mu.Lock()
		b.transcript = append(b.transcript, store.TranscriptEntry{Kind: store.EntryText, Text: "So **far**"})
		b.partial = nil
		b.mu.Unlock()
		signal()
	})

	for _, want := range []string{
		"event: head\ndata: ",
		"Research balcony alternatives",
		"data-tip-follow",
		"/agents/a3/cancel",
		"event: entries\nid: 6\n",
		"Find prices",
		">Thought</p>",
		"<em>see</em>",
		"balcony &lt;b&gt;price&lt;/b&gt;",
		">get_idea<",
		`data-call="t1"`,
		`data-result="t1"`,
		">Result</span>",
		"\ndata: third\n", // the whole result is there, and no line lacks "data:"
		">Error</span>",
		">nope</pre>",
		"data-failed",
		"Jan 2, 2025 15:04:05</time>", // the result's time, in an earlier year
		`<span class="block">` + yesterday.Format(yesterdayFormat) + "</span>", // the prompt is from yesterday
		"event: partial\ndata: ",
		"So **fa",
		"event: entries\nid: 7\n",
		"<strong>far</strong>",
		"event: partial\ndata: \n\n", // nothing is being written any more
	} {
		if !strings.Contains(body, want) {
			t.Errorf("stream lacks %q", want)
		}
	}
	if strings.Contains(body, "<script>") || strings.Contains(body, "\r") {
		t.Error("stream has a raw script tag or a carriage return")
	}
	if n := strings.Count(body, "Find prices"); n != 2 { // summary and full text
		t.Errorf("the prompt is there %d times, want 2", n)
	}
	if t.Failed() {
		t.Log(body)
	}

	// A client that reconnects continues where it was.
	body = stream(t, b, "/ideas/i1/agents/a2/transcript", "6", signal)
	if strings.Contains(body, "Find prices") || !strings.Contains(body, "<strong>far</strong>") {
		t.Errorf("reconnected at 6, got:\n%s", body)
	}
	if strings.Contains(body, "/cancel") {
		t.Error("finished agent has a cancel button")
	}
}

func TestTranscriptMissing(t *testing.T) {
	for _, path := range []string{"/ideas/i1/agents/nope/transcript", "/ideas/nope/agents/a1/transcript"} {
		if w := get(t, Handler(houseBackend()), path); w.Code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", path, w.Code)
		}
	}
}

func TestEntryTime(t *testing.T) {
	now := time.Date(2026, 12, 20, 11, 30, 0, 0, time.Local)
	for _, c := range []struct {
		at         time.Time
		clock, day string
	}{
		{now.Add(-time.Minute), "11:29:00", ""},
		{time.Date(2026, 12, 19, 23, 59, 59, 0, time.Local), "23:59:59", "Dec 19"},
		{time.Date(2025, 12, 20, 8, 0, 1, 0, time.Local), "08:00:01", "Dec 20, 2025"},
	} {
		w := newEntryTime(c.at, now)
		if w == nil || w.Clock != c.clock || w.Day != c.day {
			t.Errorf("newEntryTime(%v) = %+v, want clock %q, day %q", c.at, w, c.clock, c.day)
		}
	}
	if w := newEntryTime(time.Time{}, now); w != nil {
		t.Errorf("zero time gives %+v, want nil", w)
	}
}

func TestPassedInputs(t *testing.T) {
	r := entryRenderer{
		cfg:  &runners.Config{},
		find: finder(placedInput{Input: store.Input{ID: "in1", Target: "Prices", Text: "research *alternatives*"}}),
		agents: func() []store.AgentRecord {
			return []store.AgentRecord{{ID: "a1", Task: "Balcony", Status: store.StatusRunning}}
		},
	}
	v := r.view(store.TranscriptEntry{Kind: store.EntryToolUse, Tool: "mcp__thoughttree__spawn_agent",
		Input: json.RawMessage(`{"task":"alternatives","inputs":["in1","gone"],"note":"Return options."}`)})
	want := []passedInput{
		{Target: "Prices", Text: "<p>research <em>alternatives</em></p>\n"},
		{Text: "<p>input gone (unknown)</p>\n"},
	}
	if !slices.Equal(v.Inputs, want) {
		t.Errorf("inputs = %+v, want %+v", v.Inputs, want)
	}
	if v.Task != "alternatives" || v.Receiver != nil || strings.Contains(v.Input, "in1") || !strings.Contains(v.Input, "Return options.") {
		t.Errorf("spawn: %+v", v)
	}

	v = r.view(store.TranscriptEntry{Kind: store.EntryToolUse, Tool: "mcp__thoughttree__send_to_agent",
		Input: json.RawMessage(`{"agent_id":"a1","note":"Go on."}`)})
	if c := v.Receiver; c == nil || c.Label != "Balcony" || !c.Known || c.Running || v.Task != "" || v.Inputs != nil {
		t.Errorf("send: %+v, receiver %+v", v, v.Receiver)
	}

	// Other tools keep their inputs as they are.
	v = r.view(store.TranscriptEntry{Kind: store.EntryToolUse, Tool: "Bash", Input: json.RawMessage(`{"command":"ls","inputs":["in1"]}`)})
	if v.Inputs != nil || v.Arg != "ls" || !strings.Contains(v.Input, "in1") {
		t.Errorf("Bash: %+v", v)
	}
}

// finder finds only the given inputs.
func finder(ins ...placedInput) findInput {
	return func(id string) (placedInput, bool) {
		for _, in := range ins {
			if in.ID == id {
				return in, true
			}
		}
		return placedInput{}, false
	}
}

// The head lists the memos the agent read, and is sent again when it reads
// another; a client that reconnects gets them all.
func TestTranscriptHeadListsReadMemos(t *testing.T) {
	b := houseBackend()
	b.transcriptEvents = make(chan struct{})
	b.transcript = []store.TranscriptEntry{{Kind: store.EntryPrompt, Text: "Look"}}
	b.reads = []store.MemoRead{{AgentID: "a3", MemoID: "m1"}}
	signal := func() {
		t.Helper()
		select {
		case b.transcriptEvents <- struct{}{}:
		case <-time.After(5 * time.Second):
			t.Fatal("handler did not receive the event")
		}
	}
	body := stream(t, b, "/ideas/i1/agents/a3/transcript", "", func() {
		signal() // received only once the first head and entries are sent
		b.mu.Lock()
		b.reads = append(b.reads, store.MemoRead{AgentID: "a3", MemoID: "m3"})
		b.mu.Unlock()
		signal()
	})
	heads := strings.Split(body, "event: head\n")[1:]
	if len(heads) != 2 || !hasChip(heads[0], "m1") || hasChip(heads[0], "m3") || !hasChip(heads[1], "m1") || !hasChip(heads[1], "m3") {
		t.Errorf("want two heads, with 1 and 2 memos read; got:\n%s", body)
	}
	if strings.Index(body, "event: head") > strings.Index(body, "event: entries") {
		t.Error("the first head comes after the entries")
	}

	body = stream(t, b, "/ideas/i1/agents/a3/transcript", "1", func() {})
	if !hasChip(body, "m1") || !hasChip(body, "m3") {
		t.Errorf("reconnected at the end: head lacks the memos read before; got:\n%s", body)
	}
}

// hasChip reports whether html has a chip that shows the memo.
func hasChip(html, memoID string) bool { return strings.Contains(html, `data-jump="`+memoID+`"`) }

func TestStepContext(t *testing.T) {
	for _, c := range []struct {
		c    stepContext
		want string
	}{
		{stepContext{gauge{88_120, 400_000}, 84_070}, "Context: 88,120 of 400k tokens (22%), +4,050 since the step before"},
		{stepContext{gauge{950, 400_000}, 1_234_950}, "Context: 950 of 400k tokens (0%), −1,234,000 since the step before"},
		{stepContext{gauge{7_129, 0}, 0}, "Context: 7,129 tokens"},
	} {
		if got := c.c.Label(); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}

	b := houseBackend()
	b.transcript = []store.TranscriptEntry{
		{Kind: store.EntryPrompt, Text: "Find prices"},
		{Kind: store.EntryText, Text: "One", Context: 88_120, ContextWas: 84_070},
		{Kind: store.EntryText, Text: "Two"},
	}
	b.partial = &store.TranscriptEntry{Kind: store.EntryText, Text: "Three", Context: 91_000, ContextWas: 88_120}
	body := stream(t, b, "/ideas/i1/agents/a3/transcript", "", func() { time.Sleep(50 * time.Millisecond) })
	if n := strings.Count(body, `title="Context: `); n != 2 {
		t.Errorf("%d context sizes shown, want 2:\n%s", n, body)
	}
	for _, want := range []string{">88k</span>", ">91k</span>"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in\n%s", want, body)
		}
	}
}

// The agent's commands in the background come as a bar, and again once they
// have changed. The first event comes even if there are none, so that a page
// that reconnects drops an old bar.
func TestTranscriptWithBackgroundCommands(t *testing.T) {
	b := helperBackend()
	b.background = map[string][]agents.Task{"a3": {
		{Description: "Run the <tests>", Start: time.UnixMilli(1000)},
		{Description: "Build", Start: time.UnixMilli(2000)},
	}}
	set := func(ts []agents.Task) {
		b.mu.Lock()
		b.background["a3"] = ts
		b.mu.Unlock()
		b.transcriptEvents <- struct{}{}
		time.Sleep(2 * streamPause)
	}
	body := stream(t, b, "/ideas/i1/agents/a3/transcript", "", func() {
		b.transcriptEvents <- struct{}{} // nothing new
		time.Sleep(2 * streamPause)
		set([]agents.Task{{Start: time.UnixMilli(2000)}})
		set(nil)
	})
	checkStream(t, body, []string{
		"2 commands running in the background", "Run the &lt;tests&gt;", `longest <span data-since="1000">`, `data-since="2000"`,
		"1 command running in the background", "Command without a description",
	}, []string{"<tests>"})
	if n := strings.Count(body, "event: background"); n != 3 {
		t.Errorf("%d background events, want 3:\n%s", n, body)
	}

	wait := func() { time.Sleep(50 * time.Millisecond) }
	b.agents["i1"][2].WaitsForBackground = true
	if page := get(t, Handler(b), "/ideas/i1").Body.String(); !strings.Contains(page, ", waiting for background, ") {
		t.Error("the circle's label does not say that the agent waits")
	}
	body = stream(t, b, "/ideas/i1/agents/a3/transcript", "", wait)
	checkStream(t, body, []string{">waiting for background</span>"}, nil)
	b.agents["i1"][2].WaitsForBackground = false
	body = stream(t, b, "/ideas/i1/agents/a3/transcript", "", wait)
	checkStream(t, body, []string{"event: background", ">running</span>"}, []string{"waiting for background", "running in the background"})
	b.background["a3"] = []agents.Task{{Description: "Build"}}
	body = stream(t, b, "/ideas/i1/agents/a3/helpers/h1/transcript", "", wait)
	checkStream(t, body, nil, []string{"event: background"})
}

func TestTranscriptCompaction(t *testing.T) {
	b := houseBackend()
	b.transcript = []store.TranscriptEntry{{Kind: store.EntryCompaction, Text: "Context compacted, was 383k tokens"}}
	b.partial = &store.TranscriptEntry{Kind: store.EntryCompaction, Text: "Compacting the context…"}
	b.transcriptEvents = make(chan struct{})
	body := stream(t, b, "/ideas/i1/agents/a3/transcript", "", func() { b.transcriptEvents <- struct{}{} })
	for _, want := range []string{`role="separator"`, "Context compacted, was 383k tokens", "Compacting the context…"} {
		if !strings.Contains(body, want) {
			t.Errorf("stream lacks %q", want)
		}
	}
}
