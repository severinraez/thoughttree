package remote

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/runners"
)

// Defaults for Options.
const (
	DefaultStartTimeout   = 120 * time.Second
	DefaultConnectTimeout = 60 * time.Second
	DefaultStopTimeout    = 120 * time.Second
)

// State is where a runner is in its lifecycle.
type State string

const (
	// StateStopped: no connection. The next spawn starts the runner.
	StateStopped State = "stopped"
	// StateStarting: start or connect is running.
	StateStarting State = "starting"
	// StateConnected: the runner is up and takes spawns.
	StateConnected State = "connected"
	// StateError: the last start or connect failed (see Status.Err). The
	// next spawn tries again.
	StateError State = "error"
)

// Status is a snapshot of an Executor, for the UI.
type Status struct {
	State State
	// Err is why the last start or connect failed (StateError), or why the
	// last connection ended (StateStopped after a drop). Nil otherwise.
	Err error
	// Info is what the runner reported in its hello; set while connected.
	Info Info
	// Started reports whether a start in this app session started the
	// runner's machine (its start command printed "started"), so that Close
	// runs the stop command.
	Started bool
}

// StartError is the error of a spawn whose runner could not be brought up:
// its start or connect command failed. The message is meant for the user.
type StartError struct {
	Runner string
	// Step is "start" or "connect".
	Step string
	Err  error
}

func (e *StartError) Error() string {
	return fmt.Sprintf("runner %s: %s: %v", e.Runner, e.Step, e.Err)
}

func (e *StartError) Unwrap() error { return e.Err }

// ErrClosed is returned by an Executor after Close.
var ErrClosed = errors.New("remote: the runner has been closed")

// Options configure an Executor.
type Options struct {
	// Name is the runner's name, for messages.
	Name string
	// Claude is the command that starts claude on the runner, before the
	// app's arguments; the runner reports its version.
	Claude []string
	// Start is run as Start + [binary, hash] before each connect. It must
	// leave the runner binary at ~/.cache/thoughttree/runner-<hash> on the
	// runner. A line "started" on its stdout means it started the runner's
	// machine; stderr is logged.
	Start []string
	// Stop is run by Stop always, and by Close if a start printed
	// "started". Empty means none.
	Stop []string
	// Connect is the command that reaches the runner, such as ssh. The
	// Executor appends "-o ExitOnForwardFailure=yes", the reverse forward
	// of Port (if Port is not 0) and the remote command, and speaks the
	// protocol over its stdin and stdout.
	Connect []string
	// Port is the port on the runner's 127.0.0.1 where agents reach the app.
	// It leads to AppPort on this machine's 127.0.0.1, which must serve only
	// what agents need: everybody who can connect to Port gets there. Zero
	// forwards nothing.
	Port, AppPort int
	// Binary is the file the start command copies to the runner. Empty
	// means the running executable.
	Binary string

	// StartTimeout, ConnectTimeout and StopTimeout bound the start
	// command, the connect up to the runner's hello, and the stop command.
	// Zero means the defaults.
	StartTimeout, ConnectTimeout, StopTimeout time.Duration

	// Log receives what the app should log, including the stderr of the
	// three commands. Nil discards it.
	Log func(format string, args ...any)
	// OnChange is called after the Status has changed, without locks
	// held; call Status for the new one. It must not block.
	OnChange func()
}

// OptionsFor returns the Options for an ssh runner from runners.json, with
// the port on the runner and the app's port that it leads to.
func OptionsFor(r *runners.Runner, port, appPort int) Options {
	return Options{Name: r.Name, Claude: r.Claude, Start: r.Start, Stop: r.Stop, Connect: r.Connect, Port: port, AppPort: appPort}
}

// Executor runs claude on one runner, bringing the runner up when needed.
// It satisfies agents.Executor. Its methods are safe for concurrent use.
//
// The first Run (or Connect) runs the start command, then the connect
// command, and does the handshake. Concurrent callers share that attempt.
// If the connection drops, the running processes fail, the state goes back
// to stopped, and the next Run brings the runner up again. Close (at app
// exit) ends the connection and runs the stop command if a start reported
// that it started the runner's machine; Stop (the UI's button) always runs
// it.
type Executor struct {
	opts Options

	mu      sync.Mutex
	state   State
	err     error
	conn    *Conn
	link    *link    // the connect process of conn
	attempt *attempt // the start in progress, if any
	started bool
	closed  bool
}

var _ agents.Executor = (*Executor)(nil)

// attempt is one bringing up of the runner.
type attempt struct {
	done   chan struct{}
	cancel context.CancelFunc
	conn   *Conn // set on success, before done is closed
	err    error // set on failure, before done is closed
}

// NewExecutor returns an Executor for the runner. It starts nothing.
func NewExecutor(opts Options) *Executor {
	if opts.StartTimeout <= 0 {
		opts.StartTimeout = DefaultStartTimeout
	}
	if opts.ConnectTimeout <= 0 {
		opts.ConnectTimeout = DefaultConnectTimeout
	}
	if opts.StopTimeout <= 0 {
		opts.StopTimeout = DefaultStopTimeout
	}
	if opts.Log == nil {
		opts.Log = func(string, ...any) {}
	}
	if opts.OnChange == nil {
		opts.OnChange = func() {}
	}
	return &Executor{opts: opts, state: StateStopped}
}

// Status returns the runner's current status.
func (e *Executor) Status() Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := Status{State: e.state, Err: e.err, Started: e.started}
	if e.conn != nil {
		s.Info = e.conn.Info()
	}
	return s
}

// Connect brings the runner up if it isn't, and waits until it is connected
// or bringing it up failed (with a *StartError). If ctx ends first, Connect
// returns ctx's error, and the attempt goes on for other callers.
//
// Run calls it; call it yourself to know when an agent stops waiting for
// its runner.
func (e *Executor) Connect(ctx context.Context) (*Conn, error) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil, ErrClosed
	}
	if e.conn != nil {
		c := e.conn
		e.mu.Unlock()
		return c, nil
	}
	a := e.attempt
	if a == nil {
		a = e.beginLocked()
	}
	e.mu.Unlock()
	e.opts.OnChange()

	select {
	case <-a.done:
		if a.err != nil {
			return nil, a.err
		}
		return a.conn, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// beginLocked starts a new attempt.
func (e *Executor) beginLocked() *attempt {
	ctx, cancel := context.WithCancel(context.Background())
	a := &attempt{done: make(chan struct{}), cancel: cancel}
	e.attempt = a
	e.state = StateStarting
	e.err = nil
	go e.bringUp(ctx, a)
	return a
}

// bringUp runs start and connect for a, and records the outcome.
func (e *Executor) bringUp(ctx context.Context, a *attempt) {
	defer a.cancel()
	conn, l, err := e.up(ctx)

	e.mu.Lock()
	e.attempt = nil
	if err == nil && (e.closed || ctx.Err() != nil) {
		// Stopped while connecting: don't keep the connection.
		err = &StartError{Runner: e.opts.Name, Step: "connect", Err: errors.New("stopped")}
		e.mu.Unlock()
		e.disconnect(context.Background(), conn, l)
		l.release()
		e.mu.Lock()
	}
	if err != nil {
		a.err = err
		if ctx.Err() != nil || e.closed {
			e.state, e.err = StateStopped, nil
		} else {
			e.state, e.err = StateError, err
		}
	} else {
		a.conn = conn
		e.conn, e.link = conn, l
		e.state, e.err = StateConnected, nil
		go e.watch(conn, l)
	}
	e.mu.Unlock()
	close(a.done)
	e.opts.OnChange()
	if err == nil {
		info := conn.Info()
		e.opts.Log("runner %s: connected, runner version %s, claude %s", e.opts.Name, info.Version, info.ClaudeVersion)
	} else {
		e.opts.Log("%v", err)
	}
}

// watch waits for the connection to end, and then goes back to stopped
// unless Stop or Close already did.
func (e *Executor) watch(c *Conn, l *link) {
	<-c.Done()
	l.closeStdin()
	// The runner's output has ended, so it is exiting; give it its grace
	// period for its processes.
	if !l.waitFor(DefaultGrace + commandGrace) {
		l.kill()
		l.wait()
	}
	l.release()
	e.mu.Lock()
	if e.conn != c {
		e.mu.Unlock()
		return
	}
	e.conn, e.link = nil, nil
	e.state = StateStopped
	e.err = c.Err()
	if tail := l.stderr.String(); tail != "" {
		e.err = fmt.Errorf("%w (connect: %s)", e.err, tail)
	}
	err := e.err
	e.mu.Unlock()
	e.opts.Log("runner %s: disconnected: %v", e.opts.Name, err)
	e.opts.OnChange()
}

// up runs the start command, then connect, and does the handshake.
func (e *Executor) up(ctx context.Context) (*Conn, *link, error) {
	binary, hash, err := e.binary()
	if err != nil {
		return nil, nil, &StartError{Runner: e.opts.Name, Step: "start", Err: err}
	}
	started, err := e.runStart(ctx, binary, hash)
	if started {
		e.mu.Lock()
		e.started = true
		e.mu.Unlock()
	}
	if err != nil {
		return nil, nil, &StartError{Runner: e.opts.Name, Step: "start", Err: err}
	}
	c, l, err := e.connect(ctx, hash)
	if err != nil {
		return nil, nil, &StartError{Runner: e.opts.Name, Step: "connect", Err: err}
	}
	return c, l, nil
}

// binary returns the file to copy and its hash.
func (e *Executor) binary() (string, string, error) {
	if e.opts.Binary != "" {
		h, err := hashFile(e.opts.Binary)
		return e.opts.Binary, h, err
	}
	s, err := self()
	return s.path, s.hash, err
}

type selfBinary struct{ path, hash string }

// self returns a path to the running executable and its hash, computed
// once. The path is /proc/<pid>/exe where there is one: it stays the binary
// that runs even if the file is rebuilt meanwhile, so that the runner is
// always the app's version.
var self = sync.OnceValues(func() (selfBinary, error) {
	path := "/proc/" + strconv.Itoa(os.Getpid()) + "/exe"
	if _, err := os.Stat(path); err != nil {
		if path, err = os.Executable(); err != nil {
			return selfBinary{}, err
		}
	}
	h, err := hashFile(path)
	return selfBinary{path, h}, err
})

// hashFile returns the first 16 hex digits of the file's SHA-256: enough
// to tell builds apart, short enough for a file name.
func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}

// RemotePath is where the start command leaves the runner binary, relative
// to the home directory on the runner.
func RemotePath(hash string) string { return ".cache/thoughttree/runner-" + hash }

// runStart runs the start command and reports whether it printed
// "started", even if it failed later.
func (e *Executor) runStart(ctx context.Context, binary, hash string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, e.opts.StartTimeout)
	defer cancel()
	argv := append(append([]string{}, e.opts.Start...), binary, hash)
	cmd := command(ctx, argv)
	var started bool
	var mu sync.Mutex
	stdout := &tail{log: func(line string) {
		if strings.TrimSpace(line) == "started" {
			mu.Lock()
			started = true
			mu.Unlock()
			return
		}
		e.opts.Log("runner %s: start: %s", e.opts.Name, line)
	}}
	stderr := &tail{log: func(line string) { e.opts.Log("runner %s: start: %s", e.opts.Name, line) }}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	stdout.flush()
	stderr.flush()
	mu.Lock()
	defer mu.Unlock()
	switch {
	case err == nil:
		return started, nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return started, fmt.Errorf("did not finish within %v%s", e.opts.StartTimeout, stderr.suffix())
	case ctx.Err() != nil:
		return started, errors.New("stopped")
	default:
		return started, fmt.Errorf("%v%s", err, stderr.suffix())
	}
}

// portClash is what ssh prints when the reverse forward can't listen.
var portClash = regexp.MustCompile(`remote port forwarding failed for listen port (\d+)`)

// connect starts the connect command and does the handshake.
func (e *Executor) connect(ctx context.Context, hash string) (*Conn, *link, error) {
	argv := append([]string{}, e.opts.Connect...)
	argv = append(argv, "-o", "ExitOnForwardFailure=yes")
	if e.opts.Port != 0 {
		argv = append(argv, "-R", fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", e.opts.Port, e.opts.AppPort))
	}
	argv = append(argv, "~/"+RemotePath(hash)+" runner")

	l, err := startLink(argv, func(line string) { e.opts.Log("runner %s: %s", e.opts.Name, line) })
	if err != nil {
		return nil, nil, err
	}
	dctx, cancel := context.WithTimeout(ctx, e.opts.ConnectTimeout)
	defer cancel()
	c, err := Dial(dctx, l.stdout, l.stdin, e.opts.Claude, func(f string, a ...any) {
		e.opts.Log("runner "+e.opts.Name+": "+f, a...)
	})
	if err == nil {
		return c, l, nil
	}
	l.closeStdin()
	if !l.waitFor(5 * time.Second) {
		l.kill()
		l.wait()
	}
	l.release()
	return nil, nil, e.connectError(err, l, dctx)
}

// connectError turns a failed connect into a message for the user.
func (e *Executor) connectError(err error, l *link, ctx context.Context) error {
	stderr := l.stderr.String()
	code := l.exitCode()
	if m := portClash.FindStringSubmatch(stderr); m != nil && code == 255 {
		return fmt.Errorf("port %s in use in the VM: free it, then spawn again", m[1])
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("no answer from the runner within %v%s", e.opts.ConnectTimeout, suffix(stderr))
	}
	if code >= 0 {
		return fmt.Errorf("exit status %d%s", code, suffix(stderr))
	}
	return fmt.Errorf("%v%s", err, suffix(stderr))
}

// Run implements agents.Executor: it brings the runner up if needed, then
// runs p there. If bringing it up fails, the error is a *StartError.
func (e *Executor) Run(ctx context.Context, p agents.Proc) error {
	c, err := e.Connect(ctx)
	if err != nil {
		return err
	}
	return c.Run(ctx, p)
}

// SessionExists implements agents.Executor. It does not bring the runner
// up: if the runner is not connected, it reports false. (The app asks at
// startup about sessions whose first turn got nowhere, and starting a VM
// for that is not worth it.)
func (e *Executor) SessionExists(dir, sessionID string) bool {
	e.mu.Lock()
	c := e.conn
	e.mu.Unlock()
	if c == nil {
		e.opts.Log("runner %s: not connected; assuming session %s does not exist", e.opts.Name, sessionID)
		return false
	}
	return c.SessionExists(dir, sessionID)
}

// SessionCost implements agents.Executor. It brings the runner up if
// needed, since a resumed session asks right before its next turn.
func (e *Executor) SessionCost(dir, sessionID string) (float64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), e.opts.StartTimeout+e.opts.ConnectTimeout)
	defer cancel()
	c, err := e.Connect(ctx)
	if err != nil {
		return 0, err
	}
	return c.SessionCost(dir, sessionID)
}

// Stop ends the connection, interrupting the runner's processes, and runs
// the stop command, whether or not this app started the runner's machine:
// it is the UI's Stop button, pressed on purpose. The next Run brings the
// runner up again.
func (e *Executor) Stop(ctx context.Context) error {
	return e.shutdown(ctx, false)
}

// Close ends the connection at app exit, and runs the stop command only if
// a start in this app session printed "started", so that a machine the user
// started is left running. Afterwards every call fails with ErrClosed.
func (e *Executor) Close(ctx context.Context) error {
	return e.shutdown(ctx, true)
}

// shutdown is Close if final, Stop otherwise.
func (e *Executor) shutdown(ctx context.Context, final bool) error {
	e.mu.Lock()
	if final {
		e.closed = true
	}
	a := e.attempt
	e.mu.Unlock()
	if a != nil {
		a.cancel()
		select {
		case <-a.done:
		case <-ctx.Done():
			return fmt.Errorf("runner %s: still starting: %w", e.opts.Name, ctx.Err())
		}
	}

	e.mu.Lock()
	c, l := e.conn, e.link
	e.conn, e.link = nil, nil
	runStop := (e.started || !final) && len(e.opts.Stop) > 0
	e.started = false
	if c != nil || e.state != StateStopped {
		e.state, e.err = StateStopped, nil
	}
	e.mu.Unlock()
	e.opts.OnChange()

	if c != nil {
		e.disconnect(ctx, c, l)
		e.opts.Log("runner %s: disconnected", e.opts.Name)
	}
	if !runStop {
		return nil
	}
	e.opts.Log("runner %s: running the stop command", e.opts.Name)
	sctx, cancel := context.WithTimeout(ctx, e.opts.StopTimeout)
	defer cancel()
	cmd := command(sctx, e.opts.Stop)
	out := &tail{log: func(line string) { e.opts.Log("runner %s: stop: %s", e.opts.Name, line) }}
	cmd.Stdout, cmd.Stderr = out, out
	err := cmd.Run()
	out.flush()
	if err != nil {
		return fmt.Errorf("runner %s: stop: %v%s", e.opts.Name, err, out.suffix())
	}
	e.opts.Log("runner %s: stopped", e.opts.Name)
	return nil
}

// disconnect closes c and waits until its connect process l has exited. It
// kills l if it is still there when the runner must be done, or when ctx ends:
// a connect command that doesn't end with the runner must not hold up the app.
func (e *Executor) disconnect(ctx context.Context, c *Conn, l *link) {
	limit := commandGrace
	if n := c.running(); n > 0 {
		// The runner interrupts its processes before it exits. Claude gets
		// the grace period, and then what claude started gets it (see
		// runGroup).
		limit += 2 * DefaultGrace
		e.opts.Log("runner %s: disconnecting, waiting up to %v for %d running calls", e.opts.Name, limit, n)
	} else {
		e.opts.Log("runner %s: disconnecting", e.opts.Name)
	}
	c.Close()
	timeout := time.NewTimer(limit)
	defer timeout.Stop()
	ended := c.Done()
	for {
		select {
		case <-l.exited:
			return
		case <-ended:
			// The runner's output has ended, so it has no processes left.
			ended = nil
			timeout.Reset(commandGrace)
			continue
		case <-timeout.C:
			e.opts.Log("runner %s: the connect command did not end with the runner; killing it", e.opts.Name)
		case <-ctx.Done():
			e.opts.Log("runner %s: killing the connect command: %v", e.opts.Name, ctx.Err())
		}
		l.kill()
		l.wait()
		return
	}
}

// link is a running connect command.
type link struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	stderr *tail
	exited chan struct{} // closed once the process has exited
	err    error         // Wait's result; set before exited is closed
}

func (l *link) closeStdin() { l.stdin.Close() }

// release closes both pipes, once the connection is over.
func (l *link) release() {
	l.stdin.Close()
	l.stdout.Close()
}

func (l *link) wait() { <-l.exited }

func (l *link) waitFor(d time.Duration) bool {
	select {
	case <-l.exited:
		return true
	case <-time.After(d):
		return false
	}
}

func (l *link) kill() { killGroup(l.cmd) }

// exitCode returns the exit status once the process has exited, -1 if it
// was killed by a signal or hasn't exited.
func (l *link) exitCode() int {
	select {
	case <-l.exited:
	default:
		return -1
	}
	var ee *exec.ExitError
	if errors.As(l.err, &ee) {
		return ee.ExitCode()
	}
	if l.err == nil {
		return 0
	}
	return -1
}

// tail logs what is written line by line and keeps the last lines.
type tail struct {
	mu   sync.Mutex
	log  func(string)
	part []byte
	last []string
}

const tailLines = 5

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.part = append(t.part, p...)
	for {
		i := bytes.IndexByte(t.part, '\n')
		if i < 0 {
			break
		}
		t.addLocked(string(t.part[:i]))
		t.part = t.part[i+1:]
	}
	return len(p), nil
}

func (t *tail) addLocked(line string) {
	line = strings.TrimRight(line, "\r")
	if strings.TrimSpace(line) == "" {
		return
	}
	t.log(line)
	t.last = append(t.last, line)
	if len(t.last) > tailLines {
		t.last = t.last[1:]
	}
}

// flush handles a last line without a newline.
func (t *tail) flush() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.part) > 0 {
		t.addLocked(string(t.part))
		t.part = nil
	}
}

// String returns the last lines, joined by "; ".
func (t *tail) String() string {
	t.flush()
	t.mu.Lock()
	defer t.mu.Unlock()
	return truncate(strings.Join(t.last, "; "), 500)
}

func (t *tail) suffix() string { return suffix(t.String()) }

func suffix(s string) string {
	if s == "" {
		return ""
	}
	return ": " + s
}
