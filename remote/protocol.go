// Package remote runs claude on another machine through a runner: the
// thoughttree binary started there as "thoughttree runner", which speaks a
// line-based JSON protocol over its stdin and stdout. The app reaches it
// through any byte stream, in practice an ssh connection.
//
// The app's side is Conn, one connection, which satisfies agents.Executor;
// Executor wraps it with the runner's lifecycle (start, connect, restart
// after a drop, stop) and is what the app uses per runner. The runner's side
// is Serve.
//
// # Protocol
//
// Each message is one JSON object on one line, with its kind in "type".
// The app speaks first:
//
//	app → runner  hello   {protocol, version, claude}
//	runner → app  hello   {protocol, version, claude_version} or {protocol, error}
//
// After that, in any order:
//
//	app → runner  spawn   {id, argv, dir, env, stdin}   start a process; stdin: stdin messages follow
//	app → runner  stdin   {id, data, eof}               more of its stdin; eof: that was the end
//	app → runner  cancel  {id}                          interrupt it (SIGINT to its process group)
//	app → runner  session {id, dir, session_id}         does a session exist, what did it cost
//	app → runner  check   {id, url, token}              can claude reach the MCP server at url
//	runner → app  out     {id, line}                    one line of the process's stdout
//	runner → app  err     {id, line}                    one line of its stderr
//	runner → app  exit    {id, code, error, stopping}   it has exited; code -1 if it did not start or was killed;
//	                                                    stopping if the runner was stopping and interrupted it
//	runner → app  session {id, exists, cost_usd, error} the answer to session
//	runner → app  check   {id, error}                   the answer to check: why not, empty if it can
//
// The app picks the ids; spawn, session and check share one id space. Lines are
// passed on unchanged, without their newline: the runner does not interpret
// claude's output, so the app finds the result line by its type, wherever
// it comes in the stream.
//
// When the runner's stdin ends, it interrupts all its processes, kills what
// is left after a grace period, and exits.
package remote

import (
	"runtime/debug"
)

// Protocol is the protocol version. Both sides must have the same one; it
// changes whenever a message changes incompatibly.
const Protocol = 3

// Message types.
const (
	typeHello   = "hello"
	typeSpawn   = "spawn"
	typeStdin   = "stdin"
	typeCancel  = "cancel"
	typeSession = "session"
	typeCheck   = "check"
	typeOut     = "out"
	typeErr     = "err"
	typeExit    = "exit"
)

// msg is every message: the fields a type does not use stay empty.
type msg struct {
	Type string `json:"type"`
	ID   string `json:"id,omitempty"`

	// hello
	Protocol      int      `json:"protocol,omitempty"`
	Version       string   `json:"version,omitempty"`
	Claude        []string `json:"claude,omitempty"`
	ClaudeVersion string   `json:"claude_version,omitempty"`

	// spawn
	Argv  []string `json:"argv,omitempty"`
	Dir   string   `json:"dir,omitempty"`
	Env   []string `json:"env,omitempty"`
	Stdin bool     `json:"stdin,omitempty"`

	// stdin
	Data string `json:"data,omitempty"`
	EOF  bool   `json:"eof,omitempty"`

	// session
	SessionID string  `json:"session_id,omitempty"`
	Exists    bool    `json:"exists,omitempty"`
	CostUSD   float64 `json:"cost_usd,omitempty"`

	// check
	URL   string `json:"url,omitempty"`
	Token string `json:"token,omitempty"`

	// out, err
	Line string `json:"line,omitempty"`

	// exit
	Code     int  `json:"code,omitempty"`
	Stopping bool `json:"stopping,omitempty"`

	// hello, exit, session, check: what went wrong
	Error string `json:"error,omitempty"`
}

// Version is this build's version: the VCS revision it was built from, with
// "+dirty" if the tree had changes, or "devel" if that is unknown. Runner
// and app normally are the same binary, so they report the same version.
func Version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "devel"
	}
	var rev, dirty string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			if s.Value == "true" {
				dirty = "+dirty"
			}
		}
	}
	if rev == "" {
		return "devel"
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	return rev + dirty
}
