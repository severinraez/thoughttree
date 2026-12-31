// Package agents drives Claude Code sessions headlessly by running
// "claude -p" with streamed JSON output. A Session stands for one Claude Code session,
// named by its session ID; every call starts a new claude process that
// resumes it. The package deals only in JSON and knows nothing about what the
// sessions are used for.
package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// EffortLevels are the values for Config.Effort, from the least effort to the
// most.
var EffortLevels = []string{"low", "medium", "high", "xhigh", "max"}

// Config holds the settings fixed when a session is created. They are passed
// to claude on every call of the session.
type Config struct {
	// Command is the argv prefix used to run claude, for example
	// []string{"/abs/scripts/nagent", "/abs/workdir"}. The claude arguments
	// are appended after it. Nil means []string{"claude"}.
	Command []string

	// Model selects the model (--model), for example "sonnet". Empty means
	// claude's default.
	Model string

	// Effort is how thoroughly the model thinks (--effort), one of
	// EffortLevels. Empty means claude's default. Changing it between two
	// calls of a session keeps the session's prompt cache.
	Effort string

	// AutoCompact is the context size, in tokens, near which claude
	// summarizes the conversation to free up context (--autocompact). claude
	// refuses less than 100000 and stays within the model's own limit. Zero
	// means claude's default.
	AutoCompact int

	// Tools is the built-in tool allow-list (--tools), for example
	// []string{"WebSearch", "WebFetch"}. Nil or empty means no built-in
	// tools at all; []string{"default"} means claude's default set.
	Tools []string

	// ReportHelpers makes claude pass on what helpers do (see Helper). Set it
	// if Tools has the Agent tool, or the Skill tool, as skills can start
	// helpers too.
	ReportHelpers bool

	// MaxHelpers is how many helpers may run at once, and MaxHelperDepth how
	// deep they may nest: with 1, helpers can't start helpers. They take
	// effect with ReportHelpers; zero means claude's default. To have no
	// helpers, leave the Agent tool out of Tools.
	MaxHelpers     int
	MaxHelperDepth int

	// MCPConfig is the MCP server configuration as JSON text or a file path
	// (--mcp-config). When set, --strict-mcp-config is passed too, so only
	// these servers are loaded.
	MCPConfig string

	// RequireMCP names servers of MCPConfig without which claude must not
	// work. claude itself goes on without a server it can't reach, and only
	// says so when it starts. The call then ends with ErrNoTools.
	RequireMCP []string

	// AllowedTools are pre-approved tools (--allowedTools), for example
	// []string{"mcp__thoughttree__*"}. In -p mode nobody can answer a
	// permission prompt, so tools that are not pre-approved are denied.
	AllowedTools []string

	// AppendSystemPrompt is added to the end of the default system prompt
	// (--append-system-prompt). Empty means none.
	AppendSystemPrompt string

	// AddDirs are directories besides Dir that claude's file tools may use
	// (--add-dir). Whether they are also writable is up to the sandbox.
	AddDirs []string

	// Env holds extra environment variables for claude (or Command), as
	// "KEY=value". Nil means the executor's environment unchanged.
	Env []string

	// Exec runs claude and reads its transcripts. Nil means Local: claude
	// runs on this machine. Command, Dir and Env are as Exec sees them.
	Exec Executor

	// Dir is the working directory of claude. It also decides where claude
	// stores the session transcript (see TranscriptPath). Empty means the
	// current directory.
	Dir string

	// OnEvent is called for what happens in the session while a call runs:
	// text, thinking, tool calls and their results, calls that claude's
	// permission check refused, the size of the context,
	// the finished API calls and the session's ID. Calls come one at a time,
	// in order, and the last one returns before New, Send or Fork does. claude waits while OnEvent runs, so it should be quick. Nil
	// means nobody is told.
	OnEvent func(Event)

	// OnInput, if set, keeps claude's input open during a call and is called
	// with it before claude starts, so that messages can reach claude while it
	// works. The call then ends once claude has answered, has read all
	// messages and has no background commands left; its answer is what claude
	// answered in between and at the end, joined.
	OnInput func(Input)
}

// ErrNoTools is wrapped by the error of a call that ended before claude did
// anything, because it had no connection to a server in Config.RequireMCP. New
// returns no session then: claude can't resume one that was stopped so early.
var ErrNoTools = errors.New("no connection to the MCP server")

// Session stands for one Claude Code session. A Session handles one call at
// a time: it is not safe for concurrent use.
type Session struct {
	cfg Config
	id  string

	// cost is the session's cumulative cost as claude last reported it.
	// claude reports cumulative cost (it restores it on --resume), so the
	// cost of one exchange is the difference. costKnown is false after
	// Resume until the cost has been read from the transcript.
	cost      float64
	costKnown bool
}

// interruptGrace is how long claude gets after SIGINT to write its result and
// exit before it is killed. A variable, so that tests can shorten it.
var interruptGrace = 15 * time.Second

// New starts a session with its first prompt and returns it with the answer
// and the exchange's usage. The answer is JSON matching schema; with a nil
// schema it is the text answer as a JSON string.
//
// If ctx is cancelled, claude is interrupted and the error wraps ctx.Err().
// The session may exist anyway: if claude reported a session ID, the
// returned *Session is non-nil and can be resumed.
func New(ctx context.Context, cfg Config, prompt string, schema json.RawMessage) (*Session, json.RawMessage, Usage, error) {
	s := &Session{cfg: cfg, costKnown: true}
	res, err := run(ctx, cfg, prompt, schema)
	if res != nil && res.SessionID != "" {
		s.id = res.SessionID
	} else {
		s = nil
	}
	if res == nil {
		return s, nil, Usage{}, err
	}
	u := res.usage(0)
	if s != nil {
		s.cost = res.TotalCostUSD
	}
	if err != nil {
		return s, nil, u, err
	}
	if s == nil {
		return nil, nil, u, errors.New("agents: claude reported no session ID")
	}
	answer, err := res.answer(schema)
	return s, answer, u, err
}

// Resume returns the session with the given ID, for example one stored
// before the app restarted. It does not run claude.
func Resume(cfg Config, id string) *Session {
	return &Session{cfg: cfg, id: id}
}

// ID returns the session ID.
func (s *Session) ID() string { return s.id }

// Config returns the session's settings.
func (s *Session) Config() Config { return s.cfg }

// Send posts a prompt to the session and returns the answer and the
// exchange's usage. The answer is JSON matching schema (the result's
// structured output); with a nil schema it is the text answer as a JSON
// string.
//
// If ctx is cancelled, claude is interrupted (SIGINT, as Ctrl-C would) and
// the error wraps ctx.Err(). The session stays: the transcript keeps the
// interrupted turn's partial answer, and the next Send continues with the
// full history.
func (s *Session) Send(ctx context.Context, prompt string, schema json.RawMessage) (json.RawMessage, Usage, error) {
	s.loadCost()
	res, err := run(ctx, s.cfg, prompt, schema, "--resume", s.id)
	if res == nil {
		return nil, Usage{}, err
	}
	u := res.usage(s.cost)
	s.cost = res.TotalCostUSD
	if err != nil {
		return nil, u, err
	}
	answer, err := res.answer(schema)
	return answer, u, err
}

// Fork branches the session into a new session, posts prompt to the new
// session and returns it with the answer and the exchange's usage. The
// original session is left unchanged. The prompt is required. Answer and
// cancellation work as for Send; on cancellation the returned *Session is
// non-nil if claude reported the new session's ID.
func (s *Session) Fork(ctx context.Context, prompt string, schema json.RawMessage) (*Session, json.RawMessage, Usage, error) {
	s.loadCost()
	res, err := run(ctx, s.cfg, prompt, schema, "--resume", s.id, "--fork-session")
	if res == nil {
		return nil, nil, Usage{}, err
	}
	var f *Session
	if res.SessionID != "" {
		f = &Session{cfg: s.cfg, id: res.SessionID, cost: res.TotalCostUSD, costKnown: true}
	}
	// The fork starts from the original's cumulative cost.
	u := res.usage(s.cost)
	if err != nil {
		return f, nil, u, err
	}
	if f == nil {
		return nil, nil, u, errors.New("agents: claude reported no session ID for the fork")
	}
	answer, err := res.answer(schema)
	return f, answer, u, err
}

// Usage returns the token usage of the whole session, read from its
// transcript. See TranscriptUsage. It reads the transcript on this machine,
// whatever cfg.Exec is.
func (s *Session) Usage() (Usage, error) {
	return TranscriptUsage(s.cfg.Dir, s.id)
}

// loadCost reads the session's cumulative cost from the transcript after
// Resume, so that the next exchange's cost can be computed. If that fails,
// the next exchange's cost is the session's cumulative cost.
func (s *Session) loadCost() {
	if s.costKnown {
		return
	}
	s.costKnown = true
	if cost, err := s.cfg.executor().SessionCost(s.cfg.Dir, s.id); err == nil {
		s.cost = cost
	}
}

// result is the last JSON object claude -p --output-format stream-json prints.
type result struct {
	Subtype          string          `json:"subtype"`
	IsError          bool            `json:"is_error"`
	SessionID        string          `json:"session_id"`
	Result           string          `json:"result"`
	StructuredOutput json.RawMessage `json:"structured_output"`
	Errors           []string        `json:"errors"`
	TotalCostUSD     float64         `json:"total_cost_usd"`
	// PermissionDenials are the tool calls of this exchange that claude's
	// permission check refused, for example in auto mode. They did not run.
	PermissionDenials []struct {
		ToolName  string          `json:"tool_name"`
		ToolUseID string          `json:"tool_use_id"`
		ToolInput json.RawMessage `json:"tool_input"`
	} `json:"permission_denials"`
	Usage struct {
		rawUsage
		// Iterations holds the exchange's last API call.
		Iterations []rawUsage `json:"iterations"`
	} `json:"usage"`

	// earlier are the texts of the answers before this one in the same call.
	earlier []string
}

// follow adds prev, the result before r in the same call, to r. Each result
// has the usage of its own answer, but the session's cumulative cost.
func (r *result) follow(prev *result) {
	if prev == nil {
		return
	}
	r.earlier = prev.earlier
	if !prev.IsError && strings.TrimSpace(prev.Result) != "" {
		r.earlier = append(r.earlier, prev.Result)
	}
	r.Usage.InputTokens += prev.Usage.InputTokens
	r.Usage.OutputTokens += prev.Usage.OutputTokens
	r.Usage.CacheCreationInputTokens += prev.Usage.CacheCreationInputTokens
	r.Usage.CacheReadInputTokens += prev.Usage.CacheReadInputTokens
	if len(r.Usage.Iterations) == 0 {
		r.Usage.Iterations = prev.Usage.Iterations
	}
	r.TotalCostUSD = max(r.TotalCostUSD, prev.TotalCostUSD)
}

// rawUsage is a usage object as the API reports it.
type rawUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
}

func (r rawUsage) context() int {
	return r.InputTokens + r.CacheCreationInputTokens + r.CacheReadInputTokens
}

// usage converts the result's usage. prevCost is the session's cumulative
// cost before the exchange.
func (r *result) usage(prevCost float64) Usage {
	u := Usage{
		InputTokens:              r.Usage.InputTokens,
		OutputTokens:             r.Usage.OutputTokens,
		CacheCreationInputTokens: r.Usage.CacheCreationInputTokens,
		CacheReadInputTokens:     r.Usage.CacheReadInputTokens,
		CostUSD:                  r.TotalCostUSD - prevCost,
	}
	if n := len(r.Usage.Iterations); n > 0 {
		u.context = r.Usage.Iterations[n-1].context()
	}
	if u.CostUSD < 0 {
		u.CostUSD = 0
	}
	return u
}

// answer returns the structured output, or with a nil schema the text results
// of all answers as a JSON string.
func (r *result) answer(schema json.RawMessage) (json.RawMessage, error) {
	if schema == nil {
		texts := r.earlier
		if len(texts) == 0 || strings.TrimSpace(r.Result) != "" {
			texts = append(slices.Clone(texts), r.Result)
		}
		return json.Marshal(strings.Join(texts, "\n\n"))
	}
	if len(r.StructuredOutput) == 0 || string(r.StructuredOutput) == "null" {
		return nil, fmt.Errorf("agents: claude returned no structured output (result: %s)", truncate(r.Result, 500))
	}
	return r.StructuredOutput, nil
}

// args builds the claude arguments for one call.
func (cfg Config) args(schema json.RawMessage, extra ...string) []string {
	args := []string{
		// claude refuses stream-json without --verbose.
		"-p", "--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--settings", cfg.settings(),
		"--tools", strings.Join(cfg.Tools, ","),
	}
	if cfg.ReportHelpers {
		args = append(args, "--forward-subagent-text")
	}
	if cfg.OnInput != nil {
		// claude repeats each message when it reads it.
		args = append(args, "--input-format", "stream-json", "--replay-user-messages")
	}
	if cfg.Model != "" {
		args = append(args, "--model", cfg.Model)
	}
	if cfg.Effort != "" {
		args = append(args, "--effort", cfg.Effort)
	}
	if cfg.AutoCompact > 0 {
		args = append(args, "--autocompact", strconv.Itoa(cfg.AutoCompact))
	}
	if cfg.MCPConfig != "" {
		args = append(args, "--strict-mcp-config", "--mcp-config", cfg.MCPConfig)
	}
	if len(cfg.AllowedTools) > 0 {
		args = append(args, "--allowedTools", strings.Join(cfg.AllowedTools, ","))
	}
	for _, d := range cfg.AddDirs {
		// The = form, since --add-dir takes several values and would
		// swallow the arguments after it.
		args = append(args, "--add-dir="+d)
	}
	if cfg.AppendSystemPrompt != "" {
		// The = form keeps a prompt that starts with "-" from being read
		// as an option.
		args = append(args, "--append-system-prompt="+cfg.AppendSystemPrompt)
	}
	if schema != nil {
		args = append(args, "--json-schema", string(schema))
	}
	return append(args, extra...)
}

// run runs claude once. The prompt goes to stdin, so it cannot be mistaken
// for an option or swallowed by a variadic option such as --tools. run
// returns the parsed result if claude printed one, also together with an
// error.
func run(ctx context.Context, cfg Config, prompt string, schema json.RawMessage, extra ...string) (*result, error) {
	if strings.TrimSpace(prompt) == "" {
		return nil, errors.New("agents: empty prompt")
	}
	if schema != nil && !json.Valid(schema) {
		return nil, errors.New("agents: schema is not valid JSON")
	}
	command := cfg.Command
	if len(command) == 0 {
		command = []string{"claude"}
	}
	argv := append(append([]string(nil), command...), cfg.args(schema, extra...)...)

	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	out := &streamParser{onEvent: cfg.OnEvent, require: cfg.RequireMCP, stop: stop}
	var stdin io.Reader = strings.NewReader(prompt)
	if cfg.OnInput != nil {
		in := newInput(prompt)
		defer in.close()
		out.input, stdin = in, in.feed
		cfg.OnInput(in)
	}
	var stderr bytes.Buffer
	runErr := cfg.executor().Run(runCtx, Proc{
		Argv:   argv,
		Dir:    cfg.Dir,
		Env:    cfg.Env,
		Stdin:  stdin,
		Stdout: out,
		Stderr: &stderr,
	})
	out.flush()
	res := out.res

	if out.noTools != nil && ctx.Err() == nil {
		if res != nil {
			res.SessionID = ""
		}
		return res, fmt.Errorf("agents: claude was stopped before it began: %w", out.noTools)
	}
	interrupted := errors.Is(runErr, ErrInterrupted)
	if (runErr == nil || interrupted) && res != nil && !res.IsError {
		// Finished, perhaps just before it was interrupted.
		return res, nil
	}
	if ctx.Err() != nil {
		// On SIGINT claude prints a result with is_error set
		// (error_during_execution) and exits with status 0.
		return res, fmt.Errorf("agents: claude interrupted: %w", ctx.Err())
	}
	if interrupted {
		return res, fmt.Errorf("agents: claude failed: %w", runErr)
	}
	if res == nil {
		if m := unknownOption.FindStringSubmatch(stderr.String()); m != nil {
			// Written for the control agent, which gets the error.
			return nil, fmt.Errorf("agents: claude does not support the option %s. The Claude Code version where this agent runs might be too old. Tell the user, so that they can update it; trying again does not help until then.", m[1])
		}
		if runErr != nil {
			return nil, fmt.Errorf("agents: claude failed: %w: %s", runErr, tail(stderr.String(), out.other.String()))
		}
		return nil, fmt.Errorf("agents: claude printed no result: %s", tail(stderr.String(), out.other.String()))
	}
	if runErr != nil || res.IsError {
		msg := res.Result
		if msg == "" {
			msg = strings.Join(res.Errors, "; ")
		}
		if msg == "" {
			msg = tail(stderr.String(), "")
		}
		if runErr != nil {
			return res, fmt.Errorf("agents: claude failed (%s): %w: %s", res.Subtype, runErr, truncate(msg, 1000))
		}
		return res, fmt.Errorf("agents: claude failed (%s): %s", res.Subtype, truncate(msg, 1000))
	}
	return res, nil
}

// unknownOption matches what claude prints, before it does anything, if it
// does not know an option.
var unknownOption = regexp.MustCompile(`(?m)^error: unknown option '([^']+)'`)

// tail returns the end of stderr, or of stdout if stderr is empty.
func tail(stderr, stdout string) string {
	s := strings.TrimSpace(stderr)
	if s == "" {
		s = strings.TrimSpace(stdout)
	}
	if s == "" {
		return "no output"
	}
	if len(s) > 1000 {
		s = "…" + s[len(s)-1000:]
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
