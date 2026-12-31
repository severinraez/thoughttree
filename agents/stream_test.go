package agents

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/severinraez/thoughttree/internal/fakeclaude"
)

func TestEvents(t *testing.T) {
	cfg, _ := fake(t, "stream")
	var got []Event
	cfg.OnEvent = func(e Event) { got = append(got, e) }
	_, answer, _, err := New(context.Background(), cfg, "hi", nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(answer) != `"echo: hi"` {
		t.Errorf("answer = %s", answer)
	}
	want := []Event{
		{Kind: EventSession, Session: "sess-new"},
		{Kind: EventLimits, Limits: &Limits{
			FiveHour: &Limit{Percent: 55, Resets: time.Unix(1797779400, 0)},
			SevenDay: &Limit{Percent: 5, Resets: time.Unix(1798146000, 0)},
		}},
		{Kind: EventModel, Model: "claude-opus-5-6"},
		{Kind: EventContext, Context: 432},
		{Kind: EventThinking, Partial: true},
		{Kind: EventThinking, Partial: true, Text: "Two files."},
		{Kind: EventThinking, Text: "Two files."},
		{Kind: EventText, Partial: true},
		{Kind: EventText, Partial: true, Text: "Reading"},
		{Kind: EventText, Partial: true, Text: "Reading it."},
		{Kind: EventText, Text: "Reading it."},
		{Kind: EventToolUse, Partial: true, Tool: "Read", ToolID: "t1"},
		{Kind: EventToolUse, Tool: "Read", ToolID: "t1", Input: json.RawMessage(`{"file_path":"a.txt"}`)},
		{Kind: EventToolResult, ToolID: "t1", Text: "1\thello"},
		{Kind: EventToolResult, ToolID: "t2", Text: "no\n[image]", IsError: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events:\n%+v\nwant:\n%+v", got, want)
	}
}

// blockedLines is what claude printed (2.1.353) for a call that auto mode
// refused, shortened.
const blockedLines = `{"type":"system","subtype":"permission_denied","tool_name":"Bash","tool_use_id":"t1","decision_reason_type":"classifier","decision_reason":"[Destructive or Unwanted Actions]","message":"Permission for this action was denied"}
{"type":"user","message":{"content":[{"type":"tool_result","content":"Permission for this action was denied","is_error":true,"tool_use_id":"t1"}]}}
{"type":"result","subtype":"success","session_id":"s","permission_denials":[{"tool_name":"Bash","tool_use_id":"t1","tool_input":{"command":"./x"}},{"tool_name":"Write","tool_use_id":"t2","tool_input":{}}]}`

func TestBlockedEvents(t *testing.T) {
	var got []Event
	p := &streamParser{onEvent: func(e Event) {
		if e.Kind == EventBlocked {
			got = append(got, e)
		}
	}}
	p.Write([]byte(blockedLines))
	p.flush()
	want := []Event{
		{Kind: EventBlocked, Tool: "Bash", ToolID: "t1", Input: json.RawMessage(`{"command":"./x"}`), Text: "[Destructive or Unwanted Actions]"},
		{Kind: EventBlocked, Tool: "Write", ToolID: "t2", Input: json.RawMessage(`{}`)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events:\n%+v\nwant:\n%+v", got, want)
	}
}

// compactionLines is what claude printed (2.1.357) when it compacted the
// conversation in the middle of a turn, shortened. The last line, a failure,
// is made up from the names of its fields.
const compactionLines = `{"type":"system","subtype":"status","status":"requesting"}
{"type":"system","subtype":"status","status":"compacting","compact_output_chars":0}
{"type":"system","subtype":"status","status":null,"compact_result":"success"}
{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"auto","pre_tokens":83677,"post_tokens":11048,"duration_ms":5958}}
{"type":"user","message":{"role":"user","content":[{"type":"text","text":"This session is being continued from a previous conversation that ran out of context."}]},"parent_tool_use_id":null}
{"type":"system","subtype":"status","status":null,"compact_result":"failed","compact_error":"no"}`

func TestCompactionEvents(t *testing.T) {
	var got []Event
	p := &streamParser{onEvent: func(e Event) { got = append(got, e) }}
	p.Write([]byte(compactionLines))
	p.flush()
	want := []Event{
		{Kind: EventCompaction, Partial: true},
		{Kind: EventCompaction, Context: 83677},
		{Kind: EventCompaction, IsError: true, Text: "no"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events:\n%+v\nwant:\n%+v", got, want)
	}
}

// For a helper, claude (2.1.357) prints only the summary, not that it
// compacts. Other messages with the same words are none.
func TestHelperCompaction(t *testing.T) {
	const from = `"parent_tool_use_id":"t1","agent_id":"h1","subagent_type":"general-purpose"`
	const content = `"message":{"role":"user","content":[{"type":"text","text":"This session is being continued from a previous conversation that ran out of context."}]}`
	var got []Event
	p := &streamParser{onEvent: func(e Event) {
		if e.Kind != EventHelper {
			got = append(got, e)
		}
	}}
	p.Write([]byte(`{"type":"user",` + content + `,` + from + `}
{"type":"user",` + content + `,` + from + `,"isSynthetic":true}
{"type":"user",` + content + `,"parent_tool_use_id":null,"isSynthetic":true}`))
	p.flush()
	if want := []Event{{Kind: EventCompaction, Helper: "h1"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("events:\n%+v\nwant:\n%+v", got, want)
	}
}

// Lines can arrive in any pieces.
func TestStreamParserSplitWrites(t *testing.T) {
	count := func(size int) int {
		n := 0
		p := &streamParser{onEvent: func(Event) { n++ }}
		for b := []byte(fakeclaude.StreamLines + `{"type":"result","session_id":"s"}`); len(b) > 0; {
			k := min(size, len(b))
			p.Write(b[:k])
			b = b[k:]
		}
		p.flush()
		if p.res == nil || p.res.SessionID != "s" {
			t.Errorf("writes of %d: result = %+v", size, p.res)
		}
		return n
	}
	for _, size := range []int{1, 7, 1 << 20} {
		if n := count(size); n != 15 {
			t.Errorf("writes of %d: %d events, want 15", size, n)
		}
	}
}

// callLines is what claude printed (2.1.341) for a turn of two API calls,
// shortened. The result adds up to the calls.
const callLines = `{"type":"stream_event","event":{"type":"message_start","message":{"usage":{"input_tokens":2,"cache_creation_input_tokens":4487,"cache_read_input_tokens":4214,"output_tokens":16}}},"parent_tool_use_id":null}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"note.txt"}}],"usage":{"input_tokens":2,"cache_creation_input_tokens":4487,"cache_read_input_tokens":4214,"output_tokens":16}},"parent_tool_use_id":null}
{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"input_tokens":2,"cache_creation_input_tokens":4487,"cache_read_input_tokens":4214,"output_tokens":79}},"parent_tool_use_id":null}
{"type":"stream_event","event":{"type":"message_stop"},"parent_tool_use_id":null}
{"type":"user","message":{"content":[{"tool_use_id":"t1","type":"tool_result","content":"1\thello"}]},"parent_tool_use_id":null}
{"type":"stream_event","event":{"type":"message_start","message":{"usage":{"input_tokens":2,"cache_creation_input_tokens":91,"cache_read_input_tokens":8701,"output_tokens":53}}},"parent_tool_use_id":null}
{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":2,"cache_creation_input_tokens":91,"cache_read_input_tokens":8701,"output_tokens":53}},"parent_tool_use_id":null}
{"type":"stream_event","event":{"type":"message_stop"},"parent_tool_use_id":null}
{"type":"result","subtype":"success","session_id":"s","usage":{"input_tokens":4,"cache_creation_input_tokens":4578,"cache_read_input_tokens":12915,"output_tokens":132}}`

// parseCalls feeds lines to a parser, one per second, and returns the calls.
// It must run in a synctest bubble.
func parseCalls(lines string) ([]Call, *streamParser) {
	var calls []Call
	p := &streamParser{onEvent: func(e Event) {
		if e.Kind == EventCall {
			calls = append(calls, *e.Call)
		}
	}}
	for line := range strings.Lines(lines) {
		time.Sleep(time.Second)
		p.Write([]byte(line))
	}
	p.flush()
	return calls, p
}

func TestCalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		at := func(line int) time.Time { return start.Add(time.Duration(line) * time.Second) }
		got, p := parseCalls(callLines)
		want := []Call{
			{Start: at(1), End: at(4), Usage: Usage{InputTokens: 2, OutputTokens: 79, CacheCreationInputTokens: 4487, CacheReadInputTokens: 4214, context: 8703}},
			{Start: at(6), End: at(8), Usage: Usage{InputTokens: 2, OutputTokens: 53, CacheCreationInputTokens: 91, CacheReadInputTokens: 8701, context: 8794}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("calls:\n%+v\nwant:\n%+v", got, want)
		}
		var sum Usage
		for _, c := range got {
			sum.InputTokens += c.Usage.InputTokens
			sum.OutputTokens += c.Usage.OutputTokens
			sum.CacheCreationInputTokens += c.Usage.CacheCreationInputTokens
			sum.CacheReadInputTokens += c.Usage.CacheReadInputTokens
		}
		if turn := p.res.usage(0); sum != turn {
			t.Errorf("calls add up to %+v, the turn's usage is %+v", sum, turn)
		}
	})
}

// Usage is cumulative and may be incomplete, a call that is cut off is none,
// and pieces of a helper's messages are left alone.
func TestCallUsage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		got, _ := parseCalls(`{"type":"stream_event","event":{"type":"message_start","message":{"usage":{"input_tokens":2,"output_tokens":1}}}}
{"type":"stream_event","parent_tool_use_id":"a","event":{"type":"message_start","message":{"usage":{"input_tokens":9,"output_tokens":9}}}}
{"type":"stream_event","event":{"type":"message_delta","usage":{"output_tokens":10}}}
{"type":"stream_event","event":{"type":"message_delta","usage":{"input_tokens":null,"output_tokens":20}}}
{"type":"stream_event","parent_tool_use_id":"a","event":{"type":"message_stop"}}
{"type":"stream_event","event":{"type":"message_stop"}}
{"type":"stream_event","event":{"type":"message_stop"}}
{"type":"stream_event","event":{"type":"message_start","message":{"usage":{"input_tokens":3,"output_tokens":1}}}}
`)
		if len(got) != 1 || got[0].Usage.InputTokens != 2 || got[0].Usage.OutputTokens != 20 || got[0].End.Sub(got[0].Start) != 5*time.Second {
			t.Errorf("calls = %+v", got)
		}
	})
}

// After an image, claude adds a text with the path of a copy, which is of no
// interest to the user. Other text stays.
func TestResultTextImages(t *testing.T) {
	const source = `{"type":"text","text":"[Image: source: /home/me/.claude/projects/x/tool-results/blob-1.png]"}`
	for _, tt := range []struct{ name, raw, want string }{
		{"source after an image", `[{"type":"image","source":{}},` + source + `]`, "[image]"},
		{"two images and text", `[{"type":"image"},` + source + `,{"type":"image"},` + source + `,{"type":"text","text":"a door"}]`, "[image]\n[image]\na door"},
		{"other text after an image", `[{"type":"image"},{"type":"text","text":"[Image: a door]"}]`, "[image]\n[Image: a door]"},
		{"more than the source", `[{"type":"image"},{"type":"text","text":"[Image: source: x]\na door"}]`, "[image]\n[Image: source: x]\na door"},
		{"no image before it", `[` + source + `]`, "[Image: source: /home/me/.claude/projects/x/tool-results/blob-1.png]"},
		{"a string", `"[Image: source: x]"`, "[Image: source: x]"},
	} {
		if got := resultText(json.RawMessage(tt.raw)); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestTaskEvents(t *testing.T) {
	var got []Event
	p := &streamParser{onEvent: func(e Event) { got = append(got, e) }}
	p.Write([]byte(`{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"b1","task_type":"local_bash","description":"Run the tests","start_time":1797937843749},{"task_id":"a1","task_type":"local_agent","description":"Look"}]}` + "\n" +
		`{"type":"system","subtype":"background_tasks_changed","tasks":[]}` + "\n"))
	want := []Event{
		{Kind: EventTasks, Tasks: []Task{{Description: "Run the tests", Start: time.UnixMilli(1797937843749)}, {Description: "Look", Helper: true}}},
		{Kind: EventTasks},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events = %+v", got)
	}
}

// claude goes on without a server it can't reach, so it is stopped.
func TestNoTools(t *testing.T) {
	cfg, _ := fake(t, "notools")
	cfg.RequireMCP = []string{"thoughttree"}
	cfg.OnEvent = func(e Event) { t.Errorf("event %+v", e) }
	start := time.Now()
	s, _, _, err := New(context.Background(), cfg, "hi", nil)
	if !errors.Is(err, ErrNoTools) || !strings.Contains(err.Error(), `"thoughttree" (claude reports: failed)`) {
		t.Errorf("New: %v", err)
	}
	if s != nil {
		t.Errorf("New returned session %q, which can't be resumed", s.ID())
	}
	s = Resume(cfg, "sess-old")
	if _, _, err := s.Send(context.Background(), "hi", nil); !errors.Is(err, ErrNoTools) || s.ID() != "sess-old" {
		t.Errorf("Send: %v, session %q", err, s.ID())
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("took %v: claude was not stopped", d)
	}
}

func TestMissingServer(t *testing.T) {
	for line, missing := range map[string]bool{
		`{}`:                 false, // a claude that doesn't say
		`{"mcp_servers":[]}`: true,
		`{"mcp_servers":[{"name":"thoughttree","status":"connected"}]}`:                                false,
		`{"mcp_servers":[{"name":"thoughttree","status":"pending"}]}`:                                  false,
		`{"mcp_servers":[{"name":"thoughttree","status":"needs-auth"}]}`:                               true,
		`{"mcp_servers":[{"name":"x","status":"failed"},{"name":"thoughttree","status":"connected"}]}`: false,
	} {
		if err := missingServer([]byte(line), []string{"thoughttree"}); (err != nil) != missing {
			t.Errorf("%s: %v", line, err)
		}
	}
	// Only the first init counts: later ones come in the middle of the work.
	p := &streamParser{require: []string{"thoughttree"}, stop: func() { t.Error("stopped") }}
	p.Write([]byte(`{"type":"system","subtype":"init","mcp_servers":[{"name":"thoughttree","status":"connected"}]}
{"type":"system","subtype":"init","mcp_servers":[{"name":"thoughttree","status":"failed"}]}
`))
	if p.noTools != nil {
		t.Error(p.noTools)
	}
}
