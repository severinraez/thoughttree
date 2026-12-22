package agents

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// helperLines is what claude printed (2.1.355) for two helpers at once, one of
// which was stopped, shortened.
const helperLines = `{"type":"assistant","message":{"id":"m1","content":[{"type":"tool_use","id":"a1","name":"Agent","input":{"description":"Read a.txt"}}],"usage":{"input_tokens":2,"output_tokens":5}},"parent_tool_use_id":null}
{"type":"system","subtype":"task_started","task_id":"h1","tool_use_id":"a1","description":"Read a.txt","subagent_type":"general-purpose","is_backgrounded":false,"spawn_depth":1,"task_type":"local_agent","prompt":"Read the file a.txt."}
{"type":"user","message":{"role":"user","content":[{"type":"text","text":"Read the file a.txt."}]},"parent_tool_use_id":"a1","agent_id":"h1","subagent_type":"general-purpose","task_description":"Read a.txt"}
{"type":"system","subtype":"task_started","task_id":"h2","tool_use_id":"a2","description":"Print b.txt","subagent_type":"general-purpose","is_backgrounded":false,"spawn_depth":1,"task_type":"local_agent","prompt":"Run cat b.txt."}
{"type":"assistant","message":{"model":"claude-haiku-5-5","id":"m2","content":[{"type":"tool_use","id":"r1","name":"Read","input":{"file_path":"a.txt"}}],"usage":{"input_tokens":2,"cache_creation_input_tokens":6980,"output_tokens":4}},"parent_tool_use_id":"a1","agent_id":"h1"}
{"type":"assistant","message":{"model":"claude-haiku-5-5","id":"m3","content":[{"type":"tool_use","id":"b1","name":"Bash","input":{"command":"cat b.txt"}}],"usage":{"input_tokens":2,"output_tokens":4}},"parent_tool_use_id":"a2","agent_id":"h2"}
{"type":"user","message":{"role":"user","content":[{"tool_use_id":"r1","type":"tool_result","content":"1\thello"}]},"parent_tool_use_id":"a1","agent_id":"h1"}
{"type":"assistant","message":{"model":"claude-haiku-5-5","id":"m4","content":[{"type":"thinking","thinking":"It says hello."}],"usage":{"input_tokens":2,"cache_creation_input_tokens":892,"cache_read_input_tokens":6980,"output_tokens":4}},"parent_tool_use_id":"a1","agent_id":"h1"}
{"type":"assistant","message":{"model":"claude-haiku-5-5","id":"m4","content":[{"type":"text","text":"hello"}],"usage":{"input_tokens":2,"cache_creation_input_tokens":892,"cache_read_input_tokens":6980,"output_tokens":4}},"parent_tool_use_id":"a1","agent_id":"h1"}
{"type":"system","subtype":"task_updated","task_id":"h1","patch":{"status":"completed","end_time":1797939490069}}
{"type":"system","subtype":"task_notification","task_id":"h1","tool_use_id":"a1","status":"completed","summary":"hello","usage":{"total_tokens":8174,"tool_uses":1,"duration_ms":3565}}
{"type":"system","subtype":"task_started","task_id":"c1","owned_by_subagent":true,"tool_use_id":"b1","is_backgrounded":false,"parent_task_id":"h2","task_type":"local_bash"}
{"type":"system","subtype":"task_notification","task_id":"h2","tool_use_id":"a2","status":"stopped","summary":"Print b.txt"}
{"type":"system","subtype":"task_notification","task_id":"c1","tool_use_id":"b1","status":"stopped"}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"rejected","is_error":true,"tool_use_id":"b1"}]},"parent_tool_use_id":"a2","agent_id":"h2"}
`

func TestHelperEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		at := func(line int) time.Time { return start.Add(time.Duration(line) * time.Second) }
		got := parseHelpers(helperLines)
		haiku := "claude-haiku-5-5"
		want := []Event{
			{Kind: EventToolUse, Tool: "Agent", ToolID: "a1", Input: json.RawMessage(`{"description":"Read a.txt"}`)},
			{Kind: EventHelper, Helper: "h1", About: &Helper{ID: "h1", Status: HelperRunning, ToolID: "a1", Task: "Read a.txt", Type: "general-purpose", Prompt: "Read the file a.txt."}},
			{Kind: EventHelper, Helper: "h2", About: &Helper{ID: "h2", Status: HelperRunning, ToolID: "a2", Task: "Print b.txt", Type: "general-purpose", Prompt: "Run cat b.txt."}},
			{Kind: EventModel, Helper: "h1", Model: haiku},
			{Kind: EventContext, Helper: "h1", Context: 6982},
			{Kind: EventToolUse, Helper: "h1", Tool: "Read", ToolID: "r1", Input: json.RawMessage(`{"file_path":"a.txt"}`)},
			{Kind: EventModel, Helper: "h2", Model: haiku},
			{Kind: EventContext, Helper: "h2", Context: 2},
			{Kind: EventToolUse, Helper: "h2", Tool: "Bash", ToolID: "b1", Input: json.RawMessage(`{"command":"cat b.txt"}`)},
			// Estimated: 21 characters and a tool call.
			{Kind: EventCall, Helper: "h1", Call: &Call{Start: at(3), End: at(5), Usage: Usage{InputTokens: 2, CacheCreationInputTokens: 6980, OutputTokens: 53, context: 6982}}},
			{Kind: EventToolResult, Helper: "h1", ToolID: "r1", Text: "1\thello"},
			{Kind: EventModel, Helper: "h1", Model: haiku},
			{Kind: EventContext, Helper: "h1", Context: 7874},
			{Kind: EventThinking, Helper: "h1", Text: "It says hello."},
			{Kind: EventText, Helper: "h1", Text: "hello"},
			// Known from the total: 8174 less the context.
			{Kind: EventCall, Helper: "h1", Call: &Call{Start: at(7), End: at(9), Usage: Usage{InputTokens: 2, CacheCreationInputTokens: 892, CacheReadInputTokens: 6980, OutputTokens: 300, context: 7874}}},
			{Kind: EventHelper, Helper: "h1", About: &Helper{ID: "h1", Status: HelperFinished}},
			{Kind: EventCall, Helper: "h2", Call: &Call{Start: at(4), End: at(6), Usage: Usage{InputTokens: 2, OutputTokens: 54, context: 2}}},
			{Kind: EventHelper, Helper: "h2", About: &Helper{ID: "h2", Status: HelperStopped}},
			// After its end, and not a new helper.
			{Kind: EventToolResult, Helper: "h2", ToolID: "b1", Text: "rejected", IsError: true},
		}
		for i := range max(len(got), len(want)) {
			var g, w Event
			if i < len(got) {
				g = got[i]
			}
			if i < len(want) {
				w = want[i]
			}
			if !reflect.DeepEqual(g, w) {
				a, _ := json.Marshal(g)
				b, _ := json.Marshal(w)
				t.Errorf("event %d:\n%s\nwant\n%s", i, a, b)
			}
		}
	})
}

// parseHelpers writes the lines one second apart and returns the events.
func parseHelpers(lines string) []Event {
	var got []Event
	p := &streamParser{onEvent: func(e Event) { got = append(got, e) }}
	for line := range strings.Lines(lines) {
		time.Sleep(time.Second)
		p.Write([]byte(line))
	}
	return got
}

// A helper whose start claude did not report, or without its ID, still counts.
func TestHelperUnannounced(t *testing.T) {
	synctest.Test(t, testHelperUnannounced)
}

func testHelperUnannounced(t *testing.T) {
	got := parseHelpers(`{"type":"assistant","message":{"content":[{"type":"text","text":"hi"}]},"parent_tool_use_id":"a1","subagent_type":"Explore","task_description":"Look around"}
{"type":"assistant","message":{"content":[{"type":"text","text":"again"}]},"parent_tool_use_id":"a1"}
`)
	want := []Event{
		{Kind: EventHelper, Helper: "a1", About: &Helper{ID: "a1", Status: HelperRunning, ToolID: "a1", Task: "Look around", Type: "Explore"}},
		{Kind: EventText, Helper: "a1", Text: "hi"},
		{Kind: EventText, Helper: "a1", Text: "again"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events = %+v", got)
	}
}

func TestSettings(t *testing.T) {
	for _, tt := range []struct {
		cfg  Config
		want string
	}{
		{Config{}, `{"showThinkingSummaries":true}`},
		{Config{ReportHelpers: true}, `{"showThinkingSummaries":true}`},
		{Config{ReportHelpers: true, MaxHelpers: 4, MaxHelperDepth: 1}, `{"env":{"CLAUDE_CODE_MAX_CONCURRENT_SUBAGENTS":"4","CLAUDE_CODE_MAX_SUBAGENT_SPAWN_DEPTH":"1"},"showThinkingSummaries":true}`},
	} {
		if got := value(t, tt.cfg.args(nil), "--settings"); got != tt.want {
			t.Errorf("settings %s, want %s", got, tt.want)
		}
		if got := slices.Contains(tt.cfg.args(nil), "--forward-subagent-text"); got != tt.cfg.ReportHelpers {
			t.Errorf("%+v: --forward-subagent-text passed: %v", tt.cfg, got)
		}
	}
}
