package agents

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// streamLines is what claude printed (2.1.341), shortened.
const streamLines = `{"type":"system","subtype":"init","session_id":"sess-new"}
{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1797779400,"rateLimitType":"five_hour","unifiedWindows":{"five_hour":{"utilization":0.55,"resetsAt":1797779400,"status":"allowed"},"seven_day":{"utilization":0.05,"resetsAt":1798146000,"status":"allowed"}},"usageScopes":{"others":{}}}}
{"type":"rate_limit_event","rate_limit_info":{"status":"allowed"}}
{"type":"stream_event","event":{"type":"message_start","message":{"content":[],"usage":{"input_tokens":2,"cache_creation_input_tokens":30,"cache_read_input_tokens":400,"output_tokens":5}}}}
{"type":"stream_event","parent_tool_use_id":"t0","event":{"type":"message_start","message":{"content":[],"usage":{"input_tokens":9}}}}
{"type":"stream_event","event":{"type":"message_start","message":{"content":[]}}}
{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}}
{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Two files."}}}
{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"CAQ"}}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":"Two files.","signature":"CAQ"}]}}
{"type":"stream_event","event":{"type":"content_block_stop","index":0}}
{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}}
{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Reading"}}}
{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":" it."}}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Reading it."}]}}
{"type":"stream_event","event":{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"t1","name":"Read","input":{}}}}
{"type":"stream_event","event":{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"file"}}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"a.txt"}}]}}
{"type":"user","message":{"role":"user","content":[{"tool_use_id":"t1","type":"tool_result","content":"1\thello"}]}}
{"type":"user","message":{"role":"user","content":[{"tool_use_id":"t2","type":"tool_result","is_error":true,"content":[{"type":"text","text":"no"},{"type":"image","source":{}}]}]}}
{"type":"user","message":{"role":"user","content":"a plain string"}}
{"type":"user","message":{"role":"user","content":[{"type":"text","text":"[Request interrupted by user]"}]}}
{"type":"something_new"}
not json
`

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

// Lines can arrive in any pieces.
func TestStreamParserSplitWrites(t *testing.T) {
	count := func(size int) int {
		n := 0
		p := &streamParser{onEvent: func(Event) { n++ }}
		for b := []byte(streamLines + `{"type":"result","session_id":"s"}`); len(b) > 0; {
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
		if n := count(size); n != 14 {
			t.Errorf("writes of %d: %d events, want 14", size, n)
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

// Calls of claude's own subagents overlap with each other, usage is cumulative
// and may be incomplete, and a call that is cut off is none.
func TestCallsOverlap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		got, _ := parseCalls(`{"type":"stream_event","parent_tool_use_id":"a","event":{"type":"message_start","message":{"usage":{"input_tokens":1,"output_tokens":1}}}}
{"type":"stream_event","parent_tool_use_id":"b","event":{"type":"message_start","message":{"usage":{"input_tokens":2,"output_tokens":1}}}}
{"type":"stream_event","parent_tool_use_id":"a","event":{"type":"message_delta","usage":{"output_tokens":10}}}
{"type":"stream_event","parent_tool_use_id":"b","event":{"type":"message_delta","usage":{"input_tokens":null,"output_tokens":20}}}
{"type":"stream_event","parent_tool_use_id":"a","event":{"type":"message_delta","usage":{"output_tokens":30}}}
{"type":"stream_event","parent_tool_use_id":"b","event":{"type":"message_stop"}}
{"type":"stream_event","parent_tool_use_id":"a","event":{"type":"message_stop"}}
{"type":"stream_event","parent_tool_use_id":"a","event":{"type":"message_stop"}}
{"type":"stream_event","event":{"type":"message_start","message":{"usage":{"input_tokens":3,"output_tokens":1}}}}
`)
		if len(got) != 2 ||
			got[0].Usage.InputTokens != 2 || got[0].Usage.OutputTokens != 20 || got[0].End.Sub(got[0].Start) != 4*time.Second ||
			got[1].Usage.InputTokens != 1 || got[1].Usage.OutputTokens != 30 || got[1].End.Sub(got[1].Start) != 6*time.Second {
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
