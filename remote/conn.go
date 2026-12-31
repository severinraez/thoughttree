package remote

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"
	"time"

	"github.com/severinraez/thoughttree/agents"
)

// sessionTimeout bounds a session request, since agents.Executor's
// SessionExists and SessionCost take no context.
const sessionTimeout = 30 * time.Second

// Info is what the runner reported in its hello.
type Info struct {
	// Version is the runner's build version (see Version).
	Version string
	// ClaudeVersion is what claude --version printed on the runner, or why
	// it could not be run.
	ClaudeVersion string
}

// ErrLost wraps the error of every call that was cut off because the
// connection to the runner ended.
var ErrLost = errors.New("remote: connection to the runner lost")

// errStopping is the error of a process that the runner interrupted because
// it was stopping: it got a signal (the machine shuts down, say), or the app
// closed the connection.
var errStopping = fmt.Errorf("%w: the runner was stopped (%w)", ErrLost, agents.ErrInterrupted)

// ExitError reports a process on the runner that did not exit with status
// 0.
type ExitError struct {
	// Code is the exit status, or -1 if the process did not start or was
	// killed by a signal.
	Code int
	// Msg says what happened, if the runner knew more than the code.
	Msg string
}

func (e *ExitError) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	return "exit status " + strconv.Itoa(e.Code)
}

// Conn is the app's side of a connection to a runner. It satisfies
// agents.Executor, so an agents.Config whose Exec is a Conn runs claude on
// the runner. Its methods are safe for concurrent use; any number of
// processes can run at once.
//
// Conn does not start or restart runners: once the connection ends (see
// Done), every call fails with ErrLost.
type Conn struct {
	info Info
	logf func(string, ...any)

	wmu sync.Mutex
	w   io.WriteCloser

	mu    sync.Mutex
	next  int
	calls map[string]*call

	done chan struct{}
	err  error // why the connection ended; set before done is closed
}

var _ agents.Executor = (*Conn)(nil)

// call is one spawn, session or check request waiting for the runner's messages.
type call struct {
	mu     sync.Mutex
	queue  []msg
	signal chan struct{} // has an element when queue may have grown
}

func (c *call) push(m msg) {
	c.mu.Lock()
	c.queue = append(c.queue, m)
	c.mu.Unlock()
	select {
	case c.signal <- struct{}{}:
	default:
	}
}

func (c *call) take() []msg {
	c.mu.Lock()
	defer c.mu.Unlock()
	q := c.queue
	c.queue = nil
	return q
}

// Dial does the handshake with a runner that reads w and writes r, and
// returns the connection. claude is the command that starts claude on the
// runner, without arguments; the runner reports its version. logf receives
// what the app should log, such as lines the runner's side prints before
// its hello (a shell's greeting, say); nil discards it.
//
// If ctx ends before the runner answers, or the runner speaks another
// protocol version, Dial fails; the caller then closes the stream. Once
// Dial has succeeded, ctx no longer matters.
func Dial(ctx context.Context, r io.Reader, w io.WriteCloser, claude []string, logf func(string, ...any)) (*Conn, error) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	c := &Conn{logf: logf, w: w, calls: map[string]*call{}, done: make(chan struct{})}
	if err := c.send(msg{Type: typeHello, Protocol: Protocol, Version: Version(), Claude: claude}); err != nil {
		return nil, fmt.Errorf("remote: sending hello: %w", err)
	}
	hello := make(chan msg, 1)
	go c.read(bufio.NewReader(r), hello)
	select {
	case h := <-hello:
		if h.Error != "" {
			return nil, fmt.Errorf("remote: the runner refused the connection: %s", h.Error)
		}
		if h.Protocol != Protocol {
			return nil, fmt.Errorf("remote: the runner speaks protocol %d, the app %d (runner version %s, app version %s)",
				h.Protocol, Protocol, h.Version, Version())
		}
		c.info = Info{Version: h.Version, ClaudeVersion: h.ClaudeVersion}
		return c, nil
	case <-c.done:
		return nil, fmt.Errorf("remote: no hello from the runner: %w", c.err)
	case <-ctx.Done():
		return nil, fmt.Errorf("remote: no hello from the runner: %w", ctx.Err())
	}
}

// Info returns what the runner reported in its hello.
func (c *Conn) Info() Info { return c.info }

// Done is closed when the connection has ended.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err returns why the connection ended, or nil while it lasts. It wraps
// ErrLost.
func (c *Conn) Err() error {
	select {
	case <-c.done:
		return c.err
	default:
		return nil
	}
}

// Close closes the stream to the runner. The runner then interrupts its
// processes and exits; running calls return as their processes end, and
// the connection ends when the runner's output does.
func (c *Conn) Close() error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.w.Close()
}

func (c *Conn) send(m msg) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err = c.w.Write(append(b, '\n'))
	return err
}

// read reads the runner's messages until its output ends or breaks the
// protocol. The first hello goes to hello; before it, lines that are not
// JSON are logged and skipped.
func (c *Conn) read(r *bufio.Reader, hello chan<- msg) {
	greeted := false
	for {
		line, err := readLine(r)
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = errors.New("the runner's output ended")
			}
			c.fail(err)
			return
		}
		var m msg
		if err := json.Unmarshal(line, &m); err != nil {
			if !greeted {
				c.logf("runner said before its hello: %s", truncate(string(line), 500))
				continue
			}
			c.fail(fmt.Errorf("malformed line from the runner: %q", truncate(string(line), 200)))
			return
		}
		if !greeted {
			if m.Type != typeHello {
				c.fail(fmt.Errorf("expected hello from the runner, got %q", m.Type))
				return
			}
			greeted = true
			hello <- m
			continue
		}
		switch m.Type {
		case typeOut, typeErr, typeExit, typeSession, typeCheck:
		default:
			c.logf("runner: ignoring a message of type %q", m.Type)
			continue
		}
		c.mu.Lock()
		cl := c.calls[m.ID]
		if m.Type == typeExit || m.Type == typeSession || m.Type == typeCheck {
			delete(c.calls, m.ID)
		}
		c.mu.Unlock()
		if cl == nil {
			c.logf("runner: ignoring a message for unknown id %q", m.ID)
			continue
		}
		cl.push(m)
	}
}

// fail ends the connection with err. The reader is the only caller, so it
// runs once.
func (c *Conn) fail(err error) {
	c.err = fmt.Errorf("%w: %v", ErrLost, err)
	close(c.done)
}

// start registers a new call with an id starting with prefix.
func (c *Conn) start(prefix string) (string, *call) {
	cl := &call{signal: make(chan struct{}, 1)}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next++
	id := prefix + strconv.Itoa(c.next)
	c.calls[id] = cl
	return id, cl
}

// running returns the number of calls the runner has not finished.
func (c *Conn) running() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.calls)
}

func (c *Conn) forget(id string) {
	c.mu.Lock()
	delete(c.calls, id)
	c.mu.Unlock()
}

// Run implements agents.Executor: it runs p on the runner. p.Argv, p.Dir
// and p.Env are as the runner sees them. When ctx is cancelled, the runner
// interrupts p's process group, and kills it after its grace period; Run
// returns once the runner reports the exit, or the connection ends.
func (c *Conn) Run(ctx context.Context, p agents.Proc) error {
	stdout, stderr := p.Stdout, p.Stderr
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if err := c.Err(); err != nil {
		return err
	}
	id, cl := c.start("p")
	err := c.send(msg{Type: typeSpawn, ID: id, Argv: p.Argv, Dir: p.Dir, Env: p.Env, Stdin: p.Stdin != nil})
	if err != nil {
		c.forget(id)
		return fmt.Errorf("%w: %v", ErrLost, err)
	}

	if p.Stdin != nil {
		go c.sendStdin(id, p.Stdin)
	}

	// deliver passes the queued messages on and reports whether p has
	// exited, and how.
	deliver := func() (bool, error) {
		for _, m := range cl.take() {
			switch m.Type {
			case typeOut:
				stdout.Write([]byte(m.Line + "\n"))
			case typeErr:
				stderr.Write([]byte(m.Line + "\n"))
			case typeExit:
				if m.Stopping {
					return true, errStopping
				}
				if m.Code == 0 && m.Error == "" {
					return true, nil
				}
				return true, &ExitError{Code: m.Code, Msg: m.Error}
			}
		}
		return false, nil
	}
	cancelled := ctx.Done()
	for {
		if exited, err := deliver(); exited {
			return err
		}
		select {
		case <-cl.signal:
		case <-cancelled:
			cancelled = nil
			if err := c.send(msg{Type: typeCancel, ID: id}); err != nil {
				c.logf("runner: sending cancel for %s: %v", id, err)
			}
		case <-c.done:
			// The reader queues everything before it ends the
			// connection, so the exit may be waiting.
			if exited, err := deliver(); exited {
				return err
			}
			c.forget(id)
			return c.err
		}
	}
}

// sendStdin passes r on as the stdin of process id, line by line, so that a
// character is never cut in two.
func (c *Conn) sendStdin(id string, r io.Reader) {
	in := bufio.NewReader(r)
	for {
		data, err := in.ReadString('\n')
		if sendErr := c.send(msg{Type: typeStdin, ID: id, Data: data, EOF: err != nil}); err != nil || sendErr != nil {
			return
		}
	}
}

// session asks the runner about a session.
func (c *Conn) session(dir, sessionID string) (msg, error) {
	if err := c.Err(); err != nil {
		return msg{}, err
	}
	id, cl := c.start("s")
	if err := c.send(msg{Type: typeSession, ID: id, Dir: dir, SessionID: sessionID}); err != nil {
		c.forget(id)
		return msg{}, fmt.Errorf("%w: %v", ErrLost, err)
	}
	timeout := time.NewTimer(sessionTimeout)
	defer timeout.Stop()
	for {
		for _, m := range cl.take() {
			if m.Type == typeSession {
				return m, nil
			}
		}
		select {
		case <-cl.signal:
		case <-c.done:
			for _, m := range cl.take() {
				if m.Type == typeSession {
					return m, nil
				}
			}
			c.forget(id)
			return msg{}, c.err
		case <-timeout.C:
			c.forget(id)
			return msg{}, fmt.Errorf("remote: the runner did not answer about session %s within %v", sessionID, sessionTimeout)
		}
	}
}

// SessionExists implements agents.Executor: it asks the runner whether
// claude there has stored the session. If the runner can't be asked, it
// reports false.
func (c *Conn) SessionExists(dir, sessionID string) bool {
	m, err := c.session(dir, sessionID)
	if err != nil {
		c.logf("runner: session %s: %v", sessionID, err)
		return false
	}
	return m.Exists
}

// SessionCost implements agents.Executor: it reads the session's cumulative
// cost from the transcript on the runner.
func (c *Conn) SessionCost(dir, sessionID string) (float64, error) {
	m, err := c.session(dir, sessionID)
	if err != nil {
		return 0, err
	}
	if m.Error != "" {
		return 0, fmt.Errorf("remote: %s", m.Error)
	}
	return m.CostUSD, nil
}
