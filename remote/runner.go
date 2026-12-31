package remote

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/internal/feed"
)

// DefaultGrace is how long a process gets after SIGINT before the runner
// kills what is left of its group. It matches what agents.Local gives claude.
const DefaultGrace = 15 * time.Second

// versionTimeout bounds "claude --version" during the handshake.
const versionTimeout = 20 * time.Second

// ServeOptions are the runner's settings. The zero value is ready to use.
type ServeOptions struct {
	// Grace is how long a process gets after SIGINT before its process group
	// is killed. Zero means DefaultGrace.
	Grace time.Duration
	// Log receives what the runner has to report; on the runner it goes to
	// stderr, which the app logs. Nil discards it.
	Log *log.Logger
}

// Serve is the runner: it speaks the protocol with the app over r and w
// until r ends or ctx is done, then interrupts its processes, waits for them
// and returns. The app's hello comes first; Serve returns an error if it is
// missing or speaks another protocol version, after telling the app why.
func Serve(ctx context.Context, r io.Reader, w io.Writer, opts ServeOptions) error {
	if opts.Grace <= 0 {
		opts.Grace = DefaultGrace
	}
	if opts.Log == nil {
		opts.Log = log.New(io.Discard, "", 0)
	}
	s := &server{opts: opts, w: w, procs: map[string]*proc{}}

	// A read can't be interrupted, so lines come through a channel, and
	// Serve can stop when ctx is done.
	lines := make(chan []byte)
	readErr := make(chan error, 1)
	go func() {
		in := bufio.NewReader(r)
		for {
			line, err := readLine(in)
			if err != nil {
				readErr <- err
				return
			}
			select {
			case lines <- line:
			case <-ctx.Done():
				return
			}
		}
	}()
	next := func() ([]byte, error) {
		select {
		case l := <-lines:
			return l, nil
		case err := <-readErr:
			return nil, err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	line, err := next()
	if err != nil {
		return fmt.Errorf("remote: no hello from the app: %w", err)
	}
	var hello msg
	if err := json.Unmarshal(line, &hello); err != nil || hello.Type != typeHello {
		s.send(msg{Type: typeHello, Protocol: Protocol, Error: "expected hello"})
		return fmt.Errorf("remote: expected hello from the app, got %q", truncate(string(line), 200))
	}
	if hello.Protocol != Protocol {
		e := fmt.Sprintf("the app speaks protocol %d, the runner %d (runner version %s, app version %s)",
			hello.Protocol, Protocol, Version(), hello.Version)
		s.send(msg{Type: typeHello, Protocol: Protocol, Version: Version(), Error: e})
		return errors.New("remote: " + e)
	}
	s.send(msg{Type: typeHello, Protocol: Protocol, Version: Version(), ClaudeVersion: claudeVersion(hello.Claude)})
	opts.Log.Printf("version %s, connected to app %s", Version(), hello.Version)

	// The processes outlive ctx by their grace period: they are
	// interrupted below, not killed with it.
	procCtx, cancelAll := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelAll()
	for {
		line, err := next()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				opts.Log.Printf("stopping: %v", err)
			}
			break
		}
		var m msg
		if err := json.Unmarshal(line, &m); err != nil {
			opts.Log.Printf("ignoring a malformed line from the app: %q", truncate(string(line), 200))
			continue
		}
		s.handle(procCtx, m)
	}
	// The app is gone or the runner was told to stop: interrupt everything
	// and wait. If the app is still there, the exits tell it why.
	s.mu.Lock()
	s.stopping = true
	n := len(s.procs)
	s.mu.Unlock()
	if n > 0 {
		opts.Log.Printf("interrupting %d processes", n)
	}
	cancelAll()
	s.wg.Wait()
	return nil
}

type server struct {
	opts ServeOptions

	wmu sync.Mutex
	w   io.Writer

	mu       sync.Mutex
	procs    map[string]*proc
	stopping bool // Serve is ending and interrupts all processes
	wg       sync.WaitGroup
}

// proc is a process the app started.
type proc struct {
	cancel context.CancelFunc // interrupts it
	stdin  *feed.Feed         // nil if it gets none
}

// send writes m to the app. Errors are only logged: if the app has gone,
// the runner learns it from its stdin.
func (s *server) send(m msg) {
	b, err := json.Marshal(m)
	if err != nil {
		s.opts.Log.Printf("%v", err)
		return
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if _, err := s.w.Write(append(b, '\n')); err != nil {
		s.opts.Log.Printf("writing to the app: %v", err)
	}
}

func (s *server) handle(ctx context.Context, m msg) {
	switch m.Type {
	case typeSpawn:
		if len(m.Argv) == 0 {
			s.send(msg{Type: typeExit, ID: m.ID, Code: -1, Error: "spawn without argv"})
			return
		}
		s.mu.Lock()
		if _, dup := s.procs[m.ID]; dup || m.ID == "" {
			s.mu.Unlock()
			s.send(msg{Type: typeExit, ID: m.ID, Code: -1, Error: fmt.Sprintf("spawn: id %q is empty or in use", m.ID)})
			return
		}
		pctx, cancel := context.WithCancel(ctx)
		p := &proc{cancel: cancel}
		if m.Stdin {
			p.stdin = feed.New()
		}
		s.procs[m.ID] = p
		s.wg.Add(1)
		s.mu.Unlock()
		go s.spawn(pctx, m, p)
	case typeStdin:
		// The process may have exited already.
		if p := s.proc(m.ID); p != nil && p.stdin != nil {
			io.WriteString(p.stdin, m.Data)
			if m.EOF {
				p.stdin.Close()
			}
		}
	case typeCancel:
		if p := s.proc(m.ID); p != nil {
			p.cancel()
		}
	case typeSession:
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			r := msg{Type: typeSession, ID: m.ID, Exists: agents.SessionExists(m.Dir, m.SessionID)}
			if u, err := agents.TranscriptUsage(m.Dir, m.SessionID); err != nil {
				r.Error = err.Error()
			} else {
				r.CostUSD = u.CostUSD
			}
			s.send(r)
		}()
	case typeCheck:
		s.wg.Go(func() {
			r := msg{Type: typeCheck, ID: m.ID}
			if err := checkMCP(ctx, m.URL, m.Token); err != nil {
				r.Error = err.Error()
			}
			s.send(r)
		})
	default:
		s.opts.Log.Printf("ignoring a message of type %q", m.Type)
	}
}

// proc returns the running process with the given ID, or nil.
func (s *server) proc(id string) *proc {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.procs[id]
}

// spawn runs p, which m asked for, and reports its output and exit.
func (s *server) spawn(ctx context.Context, m msg, p *proc) {
	defer s.wg.Done()
	defer p.cancel()
	var stdin io.Reader // nil, not a nil *feed.Feed
	if p.stdin != nil {
		stdin = p.stdin
		defer p.stdin.Close()
	}
	stdout := &lineWriter{send: func(l string) { s.send(msg{Type: typeOut, ID: m.ID, Line: l}) }}
	stderr := &lineWriter{send: func(l string) { s.send(msg{Type: typeErr, ID: m.ID, Line: l}) }}
	err := runGroup(ctx, agents.Proc{
		Argv:   m.Argv,
		Dir:    m.Dir,
		Env:    m.Env,
		Stdin:  stdin,
		Stdout: stdout,
		Stderr: stderr,
	}, s.opts.Grace)
	stdout.close()
	stderr.close()

	exit := msg{Type: typeExit, ID: m.ID}
	s.mu.Lock()
	exit.Stopping = s.stopping
	delete(s.procs, m.ID)
	s.mu.Unlock()

	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		exit.Code = ee.ExitCode()
		if exit.Code < 0 {
			exit.Error = err.Error()
		}
	default:
		exit.Code = -1
		exit.Error = err.Error()
	}
	s.send(exit)
}

// claudeVersion runs claude --version, or says why it could not.
func claudeVersion(claude []string) string {
	if len(claude) == 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), versionTimeout)
	defer cancel()
	argv := append(append([]string(nil), claude...), "--version")
	out, err := exec.CommandContext(ctx, argv[0], argv[1:]...).Output()
	if err != nil {
		return fmt.Sprintf("unknown (%s --version: %v)", claude[0], err)
	}
	return strings.TrimSpace(string(out))
}

// lineWriter splits what is written to it into lines and sends each without
// its newline. Writes after close are dropped.
type lineWriter struct {
	send   func(string)
	mu     sync.Mutex
	buf    []byte
	closed bool
}

func (lw *lineWriter) Write(p []byte) (int, error) {
	lw.mu.Lock()
	defer lw.mu.Unlock()
	if lw.closed {
		return len(p), nil
	}
	lw.buf = append(lw.buf, p...)
	for {
		i := bytes.IndexByte(lw.buf, '\n')
		if i < 0 {
			break
		}
		lw.send(string(lw.buf[:i]))
		lw.buf = lw.buf[i+1:]
	}
	return len(p), nil
}

// close sends what is left after the last newline.
func (lw *lineWriter) close() {
	lw.mu.Lock()
	defer lw.mu.Unlock()
	if len(lw.buf) > 0 {
		lw.send(string(lw.buf))
		lw.buf = nil
	}
	lw.closed = true
}

// readLine reads one line, without its newline and however long it is. A
// last line without a newline counts too.
func readLine(r *bufio.Reader) ([]byte, error) {
	line, err := r.ReadBytes('\n')
	if len(line) > 0 && (err == nil || errors.Is(err, io.EOF)) {
		return trimNewline(line), nil
	}
	return nil, err
}

func trimNewline(b []byte) []byte {
	return bytes.TrimSuffix(bytes.TrimSuffix(b, []byte("\n")), []byte("\r"))
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
