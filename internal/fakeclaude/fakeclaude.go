// Package fakeclaude is a stand-in for claude in tests. A test binary runs
// it by re-executing itself with ModeEnv set: its TestMain calls Main when
// that variable is set, and Setup returns the command that does so.
//
// It records what it saw in the file named by RecordEnv and prints what
// claude -p --output-format stream-json would, depending on the mode.
package fakeclaude

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	// ModeEnv names the mode; a test binary acts as the fake when it is set.
	ModeEnv = "THOUGHTTREE_FAKE_CLAUDE"
	// RecordEnv names the file the fake writes its Record to.
	RecordEnv = "THOUGHTTREE_FAKE_RECORD"
	// PIDEnv names the file the "grandchild" mode writes the grandchild's
	// PID to.
	PIDEnv = "THOUGHTTREE_FAKE_PID"
)

// Version is what the fake prints for --version.
const Version = "2.1.999 (Claude Code)"

// Record is what the fake claude saw.
type Record struct {
	Args     []string
	Stdin    string
	Dir      string
	ReadDirs string // $NONO_READ_DIRS, to check that extra variables arrive
}

// Modes:
//
//	ok        a successful result
//	stream    StreamLines, then the result
//	noschema  a result without structured output, even with --json-schema
//	error     an error result, exit status 1
//	exit      a message on stderr, exit status 2, no result
//	limits    LimitsLines and nothing else
//	garbage   a line that is not JSON
//	sleep     waits for SIGINT (30 s at most), then an error result, as claude does
//	notools   says at its start that it has no connection to the MCP server
//	          thoughttree, then is like sleep
//	hang      ignores SIGINT; only SIGKILL stops it
//	trailing  the result, then one more line, as claude sometimes prints
//	live      streamed JSON input, see live
//	grandchild like sleep, but first starts a child that ignores SIGINT,
//	          writes its PID to $THOUGHTTREE_FAKE_PID and sleeps 30 s
//
// With --version as its only argument, it prints Version in every mode.
//
// Main returns the exit status.
func Main(mode string) int {
	// Listen for SIGINT before anything else, so that an early interrupt
	// is not lost.
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)

	args := os.Args[1:]
	if len(args) == 1 && args[0] == "--version" {
		fmt.Println(Version)
		return 0
	}
	if mode == "live" {
		return live(interrupt)
	}
	stdin, _ := io.ReadAll(os.Stdin)
	dir, _ := os.Getwd()
	if path := os.Getenv(RecordEnv); path != "" {
		b, _ := json.Marshal(Record{Args: args, Stdin: string(stdin), Dir: dir, ReadDirs: os.Getenv("NONO_READ_DIRS")})
		if err := os.WriteFile(path, b, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 3
		}
	}

	flag := func(name string) (string, bool) {
		i := slices.Index(args, name)
		if i < 0 || i+1 >= len(args) {
			return "", false
		}
		return args[i+1], true
	}
	id, cost := "sess-new", 0.10
	if r, ok := flag("--resume"); ok {
		id, cost = r, 0.30
		if slices.Contains(args, "--fork-session") {
			id, cost = "sess-fork", 0.35
		}
	}
	res := map[string]any{
		"type":           "result",
		"subtype":        "success",
		"is_error":       false,
		"session_id":     id,
		"result":         "echo: " + string(stdin),
		"total_cost_usd": cost,
		"usage": map[string]any{
			// Two API calls: 100+20+30 and 200+40+60 input tokens.
			"input_tokens":                300,
			"output_tokens":               7,
			"cache_creation_input_tokens": 60,
			"cache_read_input_tokens":     90,
			"iterations": []map[string]any{{
				"input_tokens":                200,
				"output_tokens":               4,
				"cache_creation_input_tokens": 40,
				"cache_read_input_tokens":     60,
			}},
		},
	}
	if _, ok := flag("--json-schema"); ok {
		res["structured_output"] = map[string]any{"ok": true}
	}

	print := func(v any) {
		b, _ := json.Marshal(v)
		os.Stdout.Write(append(b, '\n'))
	}
	interrupted := func() int {
		select {
		case <-interrupt:
		case <-time.After(30 * time.Second):
			return 4
		}
		res["subtype"] = "error_during_execution"
		res["is_error"] = true
		res["result"] = ""
		res["usage"] = map[string]any{}
		print(res)
		return 0
	}
	switch mode {
	case "ok":
	case "stream":
		fmt.Print(StreamLines)
	case "noschema":
		delete(res, "structured_output")
	case "error":
		res["subtype"] = "error_during_execution"
		res["is_error"] = true
		res["result"] = ""
		res["errors"] = []string{"boom"}
		print(res)
		return 1
	case "exit":
		fmt.Fprintln(os.Stderr, "error: unknown option '--bogus'")
		return 2
	case "limits":
		fmt.Print(LimitsLines)
		return 0
	case "garbage":
		fmt.Println("not json")
		return 0
	case "sleep":
		// Like claude: on SIGINT, print an error result and exit 0.
		print(map[string]any{"type": "system", "subtype": "init", "session_id": id})
		return interrupted()
	case "notools":
		print(map[string]any{"type": "system", "subtype": "init", "session_id": id, "mcp_servers": []map[string]any{{"name": "thoughttree", "status": "failed"}}})
		return interrupted()
	case "hang":
		// Ignore SIGINT; only SIGKILL stops it.
		time.Sleep(30 * time.Second)
		return 4
	case "trailing":
		print(res)
		print(map[string]any{"type": "system", "subtype": "background_tasks_changed"})
		return 0
	case "grandchild":
		// The child inherits the ignored SIGINT, through exec too.
		signal.Ignore(os.Interrupt)
		cmd := exec.Command("sleep", "30")
		err := cmd.Start()
		signal.Notify(interrupt, os.Interrupt)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 3
		}
		if path := os.Getenv(PIDEnv); path != "" {
			if err := os.WriteFile(path, []byte(strconv.Itoa(cmd.Process.Pid)), 0o600); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 3
			}
		}
		print(map[string]any{"type": "system", "subtype": "init", "session_id": id})
		return interrupted()
	default:
		fmt.Fprintln(os.Stderr, "unknown mode", mode)
		return 3
	}
	print(res)
	return 0
}

// live acts like claude with --input-format stream-json --replay-user-messages.
// What it does depends on the first message:
//
//	quick       answers at once
//	step        is at a tool call, reads the next message after it, and answers
//	command     runs a command until it is moved to the background or stopped,
//	            and answers. In the background, the command ends 100 ms after
//	            the answer; claude then answers once more
//	background  answers while a background command runs, until it is stopped;
//	            it answers further messages meanwhile
//	helper      waits for a helper until it is moved to the background or
//	            stopped, and answers. In the background, it is as for command
//
// An answer is "read: " and the messages read since the last one, joined by
// "|". It exits when stdin ends.
func live(interrupt <-chan os.Signal) int {
	type line struct {
		Type    string `json:"type"`
		UUID    string `json:"uuid"`
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		Request struct {
			Subtype string `json:"subtype"`
			TaskID  string `json:"task_id"`
		} `json:"request"`
	}
	print := func(format string, args ...any) { fmt.Printf(format+"\n", args...) }
	lines := make(chan line)
	go func() {
		defer close(lines)
		dec := json.NewDecoder(os.Stdin)
		for {
			var l line
			if dec.Decode(&l) != nil {
				return
			}
			lines <- l
		}
	}()
	var queued []line
	var read []string
	readAll := func() {
		for _, l := range queued {
			content, _ := json.Marshal(l.Message.Content)
			print(`{"type":"user","isReplay":true,"uuid":%q,"message":{"role":"user","content":%s}}`, l.UUID, content)
			read = append(read, l.Message.Content)
		}
		queued = nil
	}
	cost := 0.0
	answer := func(isError bool) {
		cost += 0.10
		subtype, text := "success", "read: "+strings.Join(read, "|")
		if isError {
			subtype, text = "error_during_execution", ""
		}
		b, _ := json.Marshal(text)
		print(`{"type":"result","subtype":%q,"is_error":%t,"session_id":"sess-new","result":%s,"total_cost_usd":%g,"usage":{"input_tokens":10,"output_tokens":1}}`, subtype, isError, b, cost)
		read = nil
	}
	const (
		foreground = `{"type":"system","subtype":"task_started","task_id":"t1","task_type":"local_bash","is_backgrounded":false}`
		helper     = `{"type":"system","subtype":"task_started","task_id":"t1","tool_use_id":"tool1","task_type":"local_agent","is_backgrounded":false,"description":"Look","prompt":"Look."}
{"type":"system","subtype":"task_started","task_id":"t2","task_type":"local_bash","is_backgrounded":false,"parent_task_id":"t1"}`
		started = `{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"t1"}]}`
		none    = `{"type":"system","subtype":"background_tasks_changed","tasks":[]}`
	)
	print(`{"type":"system","subtype":"init","session_id":"sess-new"}`)
	var state string
	var ended <-chan time.Time
	for {
		select {
		case <-interrupt:
			answer(true)
			return 0
		case <-ended:
			ended = nil
			print(none)
			read = []string{"the command's end"}
			answer(false)
			state = "quick"
		case l, ok := <-lines:
			if !ok {
				return 0
			}
			switch {
			case l.Type == "user" && state == "":
				state = l.Message.Content
				queued = append(queued, l)
				readAll()
				switch state {
				case "quick":
					answer(false)
				case "command":
					print(foreground)
				case "helper":
					print(helper)
				case "background":
					print(started)
					answer(false)
				}
			case l.Type == "user":
				queued = append(queued, l)
				if state != "command" && state != "helper" {
					readAll()
					answer(false)
				}
			case l.Request.Subtype == "background_tasks" && (state == "command" || state == "helper"):
				print(`{"type":"system","subtype":"task_updated","task_id":"t1","patch":{"is_backgrounded":true}}`)
				print(started)
				readAll()
				answer(false)
				state = "background"
				ended = time.After(100 * time.Millisecond)
			case l.Request.Subtype == "interrupt" && state != "background":
				answer(true)
				state = "quick"
			case l.Request.Subtype == "stop_task" && l.Request.TaskID == "t1" && state == "helper":
				print(`{"type":"system","subtype":"task_notification","task_id":"t1","status":"stopped"}`)
				readAll()
				answer(false)
				state = "quick"
			case l.Request.Subtype == "stop_task" && l.Request.TaskID == "t1":
				print(none)
				state = "quick"
			}
		}
	}
}

// Setup makes the test binary act as the fake claude in mode for the rest
// of the test. It returns the command that runs it, and a function that
// returns what the last run saw. The test binary's TestMain must call Main
// when ModeEnv is set.
//
// CLAUDE_CONFIG_DIR points to a throwaway dir, so transcripts land there.
func Setup(t *testing.T, mode string) ([]string, func() Record) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "record.json")
	t.Setenv(ModeEnv, mode)
	t.Setenv(RecordEnv, path)
	// Under -race, the fake would otherwise wait a second before exiting.
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	return []string{exe}, func() Record {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var r Record
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
}

// StreamLines is what claude printed (2.1.341), shortened.
const StreamLines = `{"type":"system","subtype":"init","session_id":"sess-new"}
{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1797779400,"rateLimitType":"five_hour","unifiedWindows":{"five_hour":{"utilization":0.55,"resetsAt":1797779400,"status":"allowed"},"seven_day":{"utilization":0.05,"resetsAt":1798146000,"status":"allowed"}},"usageScopes":{"others":{}}}}
{"type":"rate_limit_event","rate_limit_info":{"status":"allowed"}}
{"type":"stream_event","event":{"type":"message_start","message":{"model":"claude-opus-5-6","content":[],"usage":{"input_tokens":2,"cache_creation_input_tokens":30,"cache_read_input_tokens":400,"output_tokens":5}}}}
{"type":"stream_event","parent_tool_use_id":"t0","event":{"type":"message_start","message":{"model":"claude-haiku-5-5","content":[],"usage":{"input_tokens":9}}}}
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

// LimitsLines is what claude 2.1.341 prints for a usage request, shortened.
const LimitsLines = `{"type":"system","subtype":"init"}
{"type":"control_response","response":{"subtype":"success","request_id":"limits","response":{"subscription_type":"max","rate_limits_available":true,"rate_limits":{"five_hour":{"utilization":20,"utilization_precise":19.8,"resets_at":"2026-12-10T20:40:00.004784+00:00"},"seven_day":{"utilization":38,"resets_at":"2026-12-10T21:00:00+00:00"},"seven_day_opus":null,"model_scoped":[{"display_name":"Fable","utilization":46,"resets_at":null}]},"behaviors":null}}}
`
