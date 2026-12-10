package agents

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
)

// streamLines is what claude printed (2.1.341), shortened.
const streamLines = `{"type":"system","subtype":"init","session_id":"sess-new"}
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
		if n := count(size); n != 12 {
			t.Errorf("writes of %d: %d events, want 12", size, n)
		}
	}
}
