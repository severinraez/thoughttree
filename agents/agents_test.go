package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The tests run a fake claude: the test binary itself, re-executed with
// fakeEnv set to a mode. It records its arguments, stdin and working
// directory in the file named by recordEnv and prints a canned result.
const (
	fakeEnv   = "AGENTS_FAKE_CLAUDE"
	recordEnv = "AGENTS_FAKE_RECORD"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv(fakeEnv); mode != "" {
		os.Exit(fakeClaude(mode))
	}
	os.Exit(m.Run())
}

// record is what the fake claude saw.
type record struct {
	Args     []string
	Stdin    string
	Dir      string
	ReadDirs string // $NONO_READ_DIRS, to check Config.Env
}

// fakeClaude acts like claude -p --output-format stream-json in the given mode and
// returns the exit status.
func fakeClaude(mode string) int {
	// Listen for SIGINT before anything else, so that an early interrupt
	// is not lost.
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)

	args := os.Args[1:]
	stdin, _ := io.ReadAll(os.Stdin)
	dir, _ := os.Getwd()
	if path := os.Getenv(recordEnv); path != "" {
		b, _ := json.Marshal(record{Args: args, Stdin: string(stdin), Dir: dir, ReadDirs: os.Getenv("NONO_READ_DIRS")})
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
		os.Stdout.Write(b)
	}
	switch mode {
	case "ok":
	case "stream":
		fmt.Print(streamLines)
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
		fmt.Print(limitsLines)
		return 0
	case "garbage":
		fmt.Println("not json")
		return 0
	case "sleep":
		// Like claude: on SIGINT, print an error result and exit 0.
		select {
		case <-interrupt:
		case <-time.After(30 * time.Second):
			return 4
		}
		res["subtype"] = "error_during_execution"
		res["is_error"] = true
		res["result"] = ""
		res["usage"] = map[string]any{}
	case "hang":
		// Ignore SIGINT; only SIGKILL stops it.
		time.Sleep(30 * time.Second)
		return 4
	default:
		fmt.Fprintln(os.Stderr, "unknown mode", mode)
		return 3
	}
	print(res)
	return 0
}

// fake sets up the fake claude in mode and returns a Config that runs it,
// and a function that returns what the last call saw.
func fake(t *testing.T, mode string) (Config, func() record) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "record.json")
	t.Setenv(fakeEnv, mode)
	t.Setenv(recordEnv, path)
	// Under -race, the fake would otherwise wait a second before exiting.
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	// Transcripts go to a throwaway config dir.
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	cfg := Config{Command: []string{exe}, Dir: t.TempDir()}
	return cfg, func() record {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var r record
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
}

// value returns the argument after name, failing if there is none.
func value(t *testing.T, args []string, name string) string {
	t.Helper()
	i := slices.Index(args, name)
	if i < 0 || i+1 >= len(args) {
		t.Fatalf("no %s in %q", name, args)
	}
	return args[i+1]
}

var schema = json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean"}}}`)

func TestNewArgs(t *testing.T) {
	cfg, seen := fake(t, "ok")
	cfg.Model = "haiku"
	cfg.MCPConfig = `{"mcpServers":{}}`
	cfg.AllowedTools = []string{"mcp__thoughttree__*", "WebSearch"}
	cfg.AppendSystemPrompt = "-be brief"
	cfg.Tools = []string{"WebSearch", "WebFetch"}
	cfg.AutoCompact = 400_000
	cfg.AddDirs = []string{"/lib/a", "/lib/b"}
	cfg.Env = []string{"NONO_READ_DIRS=/lib/a:/lib/b"}

	s, answer, u, err := New(context.Background(), cfg, "--hello", schema)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID() != "sess-new" {
		t.Errorf("ID = %q", s.ID())
	}
	if string(answer) != `{"ok":true}` {
		t.Errorf("answer = %s", answer)
	}
	want := Usage{InputTokens: 300, OutputTokens: 7, CacheCreationInputTokens: 60, CacheReadInputTokens: 90, CostUSD: 0.10, context: 300}
	if u != want {
		t.Errorf("usage = %+v, want %+v", u, want)
	}
	if u.Context() != 300 || u.Total() != 457 {
		t.Errorf("Context() = %d, Total() = %d, want 300, 457", u.Context(), u.Total())
	}

	r := seen()
	if r.Stdin != "--hello" {
		t.Errorf("stdin = %q", r.Stdin)
	}
	if r.Dir != cfg.Dir {
		t.Errorf("dir = %q, want %q", r.Dir, cfg.Dir)
	}
	for name, want := range map[string]string{
		"--output-format": "stream-json",
		"--tools":         "WebSearch,WebFetch",
		"--model":         "haiku",
		"--autocompact":   "400000",
		"--mcp-config":    cfg.MCPConfig,
		"--allowedTools":  "mcp__thoughttree__*,WebSearch",
		"--json-schema":   string(schema),
	} {
		if got := value(t, r.Args, name); got != want {
			t.Errorf("%s %q, want %q", name, got, want)
		}
	}
	if r.ReadDirs != "/lib/a:/lib/b" {
		t.Errorf("NONO_READ_DIRS = %q", r.ReadDirs)
	}
	for _, a := range []string{"-p", "--verbose", "--include-partial-messages", "--strict-mcp-config", "--append-system-prompt=-be brief", "--add-dir=/lib/a", "--add-dir=/lib/b"} {
		if !slices.Contains(r.Args, a) {
			t.Errorf("no %s in %q", a, r.Args)
		}
	}
	if slices.Contains(r.Args, "--resume") {
		t.Errorf("New passed --resume: %q", r.Args)
	}
}

func TestDefaults(t *testing.T) {
	cfg, seen := fake(t, "ok")
	_, answer, _, err := New(context.Background(), cfg, "hi", nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(answer) != `"echo: hi"` {
		t.Errorf("answer = %s", answer)
	}
	r := seen()
	if got := value(t, r.Args, "--tools"); got != "" {
		t.Errorf("--tools %q, want empty", got)
	}
	for _, a := range []string{"--json-schema", "--model", "--mcp-config", "--strict-mcp-config", "--allowedTools"} {
		if slices.Contains(r.Args, a) {
			t.Errorf("%s passed: %q", a, r.Args)
		}
	}
}

func TestCommandPrefix(t *testing.T) {
	cfg, seen := fake(t, "ok")
	cfg.Command = append(cfg.Command, "/some/workdir")
	if _, _, _, err := New(context.Background(), cfg, "hi", nil); err != nil {
		t.Fatal(err)
	}
	if r := seen(); r.Args[0] != "/some/workdir" || r.Args[1] != "-p" {
		t.Errorf("args = %q", r.Args)
	}
}

func TestSendAndFork(t *testing.T) {
	cfg, seen := fake(t, "ok")
	ctx := context.Background()
	s, _, _, err := New(ctx, cfg, "first", nil)
	if err != nil {
		t.Fatal(err)
	}

	answer, u, err := s.Send(ctx, "second", schema)
	if err != nil {
		t.Fatal(err)
	}
	if string(answer) != `{"ok":true}` {
		t.Errorf("answer = %s", answer)
	}
	if !near(u.CostUSD, 0.20) {
		t.Errorf("Send cost = %v, want 0.20 (cumulative 0.30 - 0.10)", u.CostUSD)
	}
	if got := value(t, seen().Args, "--resume"); got != "sess-new" {
		t.Errorf("--resume %q", got)
	}

	f, _, u, err := s.Fork(ctx, "third", nil)
	if err != nil {
		t.Fatal(err)
	}
	if f.ID() != "sess-fork" || s.ID() != "sess-new" {
		t.Errorf("fork ID = %q, original ID = %q", f.ID(), s.ID())
	}
	if !near(u.CostUSD, 0.05) {
		t.Errorf("Fork cost = %v, want 0.05", u.CostUSD)
	}
	r := seen()
	if value(t, r.Args, "--resume") != "sess-new" || !slices.Contains(r.Args, "--fork-session") {
		t.Errorf("fork args = %q", r.Args)
	}
}

func TestResumeReadsCost(t *testing.T) {
	cfg, seen := fake(t, "ok")
	writeTranscript(t, cfg.Dir, "old", transcript)
	s := Resume(cfg, "old")
	_, u, err := s.Send(context.Background(), "again", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !near(u.CostUSD, 0.30-0.25) {
		t.Errorf("cost = %v, want 0.05 (cumulative 0.30 - 0.25 from the transcript)", u.CostUSD)
	}
	if got := value(t, seen().Args, "--resume"); got != "old" {
		t.Errorf("--resume %q", got)
	}
}

func TestErrors(t *testing.T) {
	for _, tc := range []struct {
		mode, want string
	}{
		{"error", "boom"},
		{"exit", "unknown option '--bogus'"},
		{"garbage", "no result"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			cfg, _ := fake(t, tc.mode)
			_, _, _, err := New(context.Background(), cfg, "hi", nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestNoStructuredOutput(t *testing.T) {
	cfg, _ := fake(t, "noschema")
	s, _, _, err := New(context.Background(), cfg, "hi", schema)
	if err == nil || !strings.Contains(err.Error(), "no structured output") {
		t.Errorf("err = %v", err)
	}
	if s == nil {
		t.Error("session is nil, want it kept")
	}
}

func TestBadInput(t *testing.T) {
	cfg, _ := fake(t, "ok")
	if _, _, _, err := New(context.Background(), cfg, "  ", nil); err == nil {
		t.Error("empty prompt: no error")
	}
	if _, _, _, err := New(context.Background(), cfg, "hi", json.RawMessage("{")); err == nil {
		t.Error("invalid schema: no error")
	}
}

func TestCancel(t *testing.T) {
	cfg, _ := fake(t, "sleep")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	s, _, _, err := New(ctx, cfg, "hi", nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Error("took too long: SIGINT not handled?")
	}
	if s == nil || s.ID() != "sess-new" {
		t.Errorf("session = %v, want sess-new kept", s)
	}
}

func TestCancelKill(t *testing.T) {
	old := interruptGrace
	interruptGrace = 200 * time.Millisecond
	t.Cleanup(func() { interruptGrace = old })

	cfg, _ := fake(t, "hang")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	s, _, _, err := New(ctx, cfg, "hi", nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("took %v: not killed after the grace period", d)
	}
	if s != nil {
		t.Errorf("session = %v, want nil", s)
	}
}

func near(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }

// transcript is a shortened real transcript: two lines per assistant
// message (one per content block), other line types in between, and the
// cumulative cost.
const transcript = `{"type":"session-owner","sessionId":"x"}
{"type":"user","message":{"role":"user","content":"hi"}}
{"type":"api-request-blob","message":{"role":"user","content":[{"type":"text","text":"\"usage\""}]}}
{"type":"assistant","message":{"id":"msg_1","usage":{"input_tokens":2,"cache_creation_input_tokens":4351,"cache_read_input_tokens":0,"output_tokens":447}}}
{"type":"assistant","message":{"id":"msg_1","usage":{"input_tokens":2,"cache_creation_input_tokens":4351,"cache_read_input_tokens":0,"output_tokens":447}}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result"}]}}
{"type":"assistant","message":{"id":"msg_2","usage":{"input_tokens":4,"cache_creation_input_tokens":487,"cache_read_input_tokens":4351,"output_tokens":151}}}
{"type":"cost-state","sessionId":"x","totalCostUSD":0.1}
{"type":"assistant","message":{"id":"msg_2","usage":{"input_tokens":4,"cache_creation_input_tokens":487,"cache_read_input_tokens":4351,"output_tokens":151}}}
{"type":"cost-state","sessionId":"x","totalCostUSD":0.25}
`

// writeTranscript writes a transcript where claude would keep it for a
// session started in dir. CLAUDE_CONFIG_DIR must point to a temp dir.
func writeTranscript(t *testing.T, dir, id, content string) {
	t.Helper()
	path, err := TranscriptPath(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTranscriptUsage(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	writeTranscript(t, dir, "x", transcript)

	u, err := TranscriptUsage(dir, "x")
	if err != nil {
		t.Fatal(err)
	}
	want := Usage{InputTokens: 6, OutputTokens: 598, CacheCreationInputTokens: 4838, CacheReadInputTokens: 4351, CostUSD: 0.25, context: 4842}
	if u != want {
		t.Errorf("usage = %+v, want %+v", u, want)
	}
	if u.Context() != 4842 {
		t.Errorf("Context() = %d, want 4842 (the last API call)", u.Context())
	}

	s := Resume(Config{Dir: dir}, "x")
	if su, err := s.Usage(); err != nil || su != want {
		t.Errorf("Session.Usage() = %+v, %v", su, err)
	}

	if _, err := TranscriptUsage(dir, "missing"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing transcript: err = %v, want ErrNotExist", err)
	}
	if _, err := TranscriptUsage(dir, "../x"); err == nil {
		t.Error("session ID with a slash: no error")
	}
}

func TestSessionExists(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	// claude 2.1.341 leaves the second one if it is killed right after it started.
	writeTranscript(t, dir, "full", transcript+`{"type":"user","message":{"role":"user","content":"hi"}}`)
	writeTranscript(t, dir, "empty", `{"type":"session-owner"}`+"\n"+`{"type":"derived-from"}`+"\n")
	for id, want := range map[string]bool{"full": true, "empty": false, "missing": false, "": false} {
		if got := SessionExists(dir, id); got != want {
			t.Errorf("SessionExists(%q) = %v", id, got)
		}
	}
}

func TestTranscriptPath(t *testing.T) {
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	// Real folder names in ~/.claude/projects: every character other than
	// a letter or digit becomes "-".
	if got, want := encodeDir("/home/srz/.cache/agent_x/w.d x"), "-home-srz--cache-agent-x-w-d-x"; got != want {
		t.Errorf("encodeDir = %q, want %q", got, want)
	}

	// Symlinks are resolved, as in claude's working directory.
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	got, err := TranscriptPath(link, "id")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(config, "projects", encodeDir(resolved), "id.jsonl"); got != want {
		t.Errorf("TranscriptPath = %q, want %q", got, want)
	}

	// Long names are shortened and get a hash suffix.
	long := "/" + strings.Repeat("a", 250)
	name := encodeDir(long)[:200] + "-1x2y3z"
	path := filepath.Join(config, "projects", name, "id.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := TranscriptPath(long, "id"); err != nil || got != path {
		t.Errorf("long dir: TranscriptPath = %q, %v, want %q", got, err, path)
	}
}
