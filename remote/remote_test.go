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
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/internal/fakeclaude"
)

// The runner runs a fake claude: the test binary itself, re-executed as
// fakeclaude.Main.
func TestMain(m *testing.M) {
	// The fake connect of executor_test.go runs the test binary as
	// "thoughttree runner".
	if os.Getenv(testRunnerEnv) != "" && len(os.Args) > 1 && os.Args[1] == "runner" {
		os.Exit(testRunner())
	}
	if mode := os.Getenv(fakeclaude.ModeEnv); mode != "" {
		os.Exit(fakeclaude.Main(mode))
	}
	os.Exit(m.Run())
}

// testLog is a logger for the runner that writes to the test's log, and to
// nowhere once the test has finished.
type testLog struct {
	mu   sync.Mutex
	t    *testing.T
	done bool
}

func (l *testLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.done {
		l.t.Log(strings.TrimSpace(string(p)))
	}
	return len(p), nil
}

func (l *testLog) logf(format string, args ...any) { fmt.Fprintf(l, format, args...) }

func newTestLog(t *testing.T) *testLog {
	l := &testLog{t: t}
	t.Cleanup(func() {
		l.mu.Lock()
		l.done = true
		l.mu.Unlock()
	})
	return l
}

// connect starts a runner in this process and connects to it over pipes.
// claude is what the runner reports the version of. The returned channel
// gets Serve's result once the runner has finished.
func connect(t *testing.T, claude []string, grace time.Duration) (*Conn, <-chan error) {
	t.Helper()
	appR, runnerW := io.Pipe()
	runnerR, appW := io.Pipe()
	tl := newTestLog(t)
	served := make(chan error, 1)
	go func() {
		err := Serve(context.Background(), runnerR, runnerW, ServeOptions{Grace: grace, Log: log.New(tl, "runner: ", 0)})
		runnerW.Close()
		runnerR.Close()
		served <- err
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := Dial(ctx, appR, appW, claude, tl.logf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.Close()
		select {
		case <-c.Done():
		case <-time.After(20 * time.Second):
			t.Error("the connection did not end after Close")
		}
	})
	return c, served
}

// fake sets up the fake claude and a runner, and returns a Config that runs
// the fake on the runner.
func fake(t *testing.T, mode string, grace time.Duration) (agents.Config, *Conn, <-chan error, func() fakeclaude.Record) {
	t.Helper()
	command, seen := fakeclaude.Setup(t, mode)
	c, served := connect(t, command, grace)
	return agents.Config{Command: command, Dir: t.TempDir(), Exec: c}, c, served, seen
}

func TestTurn(t *testing.T) {
	cfg, c, _, seen := fake(t, "ok", 0)
	cfg.Env = []string{"NONO_READ_DIRS=/lib/a"}
	cfg.Tools = []string{"Read"}

	s, answer, u, err := agents.New(context.Background(), cfg, "hi there", nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID() != "sess-new" || string(answer) != `"echo: hi there"` {
		t.Errorf("session %q, answer %s", s.ID(), answer)
	}
	if u.CostUSD != 0.10 || u.Context() != 300 {
		t.Errorf("usage = %+v", u)
	}
	r := seen()
	if r.Stdin != "hi there" || r.Dir != cfg.Dir || r.ReadDirs != "/lib/a" {
		t.Errorf("the fake saw stdin %q, dir %q (want %q), NONO_READ_DIRS %q", r.Stdin, r.Dir, cfg.Dir, r.ReadDirs)
	}
	if len(r.Args) < 2 || r.Args[0] != "-p" {
		t.Errorf("args = %q", r.Args)
	}
	if info := c.Info(); info.ClaudeVersion != fakeclaude.Version || info.Version == "" {
		t.Errorf("info = %+v, want claude version %q", info, fakeclaude.Version)
	}
}

// What the runner passes on is what claude printed: the events are the same
// as from a local run.
func TestStreamSameAsLocal(t *testing.T) {
	cfg, _, _, _ := fake(t, "stream", 0)
	events := func(cfg agents.Config) []agents.Event {
		var got []agents.Event
		cfg.OnEvent = func(e agents.Event) { got = append(got, e) }
		if _, _, _, err := agents.New(context.Background(), cfg, "hi", nil); err != nil {
			t.Fatal(err)
		}
		return got
	}
	remote := events(cfg)
	cfg.Exec = nil
	local := events(cfg)
	if len(remote) < 10 || !reflect.DeepEqual(remote, local) {
		t.Errorf("events over the runner:\n%+v\nlocal:\n%+v", remote, local)
	}
}

// claude sometimes prints more after the result line.
func TestResultNotLast(t *testing.T) {
	cfg, _, _, _ := fake(t, "trailing", 0)
	if _, answer, _, err := agents.New(context.Background(), cfg, "hi", nil); err != nil || string(answer) != `"echo: hi"` {
		t.Errorf("answer %s, err %v", answer, err)
	}
}

func TestErrors(t *testing.T) {
	for mode, want := range map[string]string{
		"error":   "boom",
		"exit":    "does not support the option --bogus",
		"garbage": "no result",
	} {
		t.Run(mode, func(t *testing.T) {
			cfg, _, _, _ := fake(t, mode, 0)
			if _, _, _, err := agents.New(context.Background(), cfg, "hi", nil); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("err = %v, want it to contain %q", err, want)
			}
		})
	}
}

func TestExitCodes(t *testing.T) {
	_, c, _, _ := fake(t, "exit", 0)
	err := c.Run(context.Background(), agents.Proc{Argv: []string{os.Args[0]}})
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != 2 {
		t.Errorf("exit 2: err = %v", err)
	}
	err = c.Run(context.Background(), agents.Proc{Argv: []string{"/nonexistent/claude"}})
	if !errors.As(err, &ee) || ee.Code != -1 || !strings.Contains(err.Error(), "/nonexistent/claude") {
		t.Errorf("missing program: err = %v", err)
	}
}

func TestParallel(t *testing.T) {
	cfg, _, _, _ := fake(t, "ok", 0)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() {
			prompt := "prompt " + strconv.Itoa(i)
			_, answer, _, err := agents.New(context.Background(), cfg, prompt, nil)
			if err == nil && string(answer) != strconv.Quote("echo: "+prompt) {
				err = fmt.Errorf("answer %s for %q", answer, prompt)
			}
			errs[i] = err
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("%d: %v", i, err)
		}
	}
}

func TestCancel(t *testing.T) {
	cfg, _, _, _ := fake(t, "sleep", 0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg.OnEvent = func(e agents.Event) {
		if e.Kind == agents.EventSession {
			cancel()
		}
	}
	start := time.Now()
	s, _, _, err := agents.New(ctx, cfg, "hi", nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want Canceled", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Error("took too long: SIGINT not passed on?")
	}
	if s == nil || s.ID() != "sess-new" {
		t.Errorf("session = %v, want sess-new kept", s)
	}
}

// When the app goes (EOF on the runner's stdin), or cancels, the runner
// interrupts the whole process group and kills what ignores SIGINT.
func TestGrandchildGone(t *testing.T) {
	for _, how := range []string{"eof", "cancel"} {
		t.Run(how, func(t *testing.T) {
			_, c, served, _ := fake(t, "grandchild", 300*time.Millisecond)
			pidFile := filepath.Join(t.TempDir(), "pid")
			t.Setenv(fakeclaude.PIDEnv, pidFile)

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			started := make(chan struct{})
			var once sync.Once
			out := writerFunc(func(p []byte) {
				if bytes.Contains(p, []byte(`"init"`)) {
					once.Do(func() { close(started) })
				}
			})
			ran := make(chan error, 1)
			go func() {
				ran <- c.Run(ctx, agents.Proc{Argv: []string{os.Args[0]}, Stdin: strings.NewReader("hi"), Stdout: out})
			}()
			select {
			case <-started:
			case <-time.After(10 * time.Second):
				t.Fatal("the fake did not start")
			}
			b, err := os.ReadFile(pidFile)
			if err != nil {
				t.Fatal(err)
			}
			pid, err := strconv.Atoi(string(b))
			if err != nil {
				t.Fatal(err)
			}
			if !alive(pid) {
				t.Fatalf("grandchild %d is not running", pid)
			}

			if how == "eof" {
				c.Close()
			} else {
				cancel()
			}
			select {
			case err := <-ran:
				// The fake exits 0 on SIGINT, as claude does; after EOF
				// the runner says that it was stopping.
				if how == "eof" {
					if !errors.Is(err, ErrLost) || !errors.Is(err, agents.ErrInterrupted) {
						t.Errorf("Run: %v, want ErrLost and ErrInterrupted", err)
					}
				} else if err != nil {
					t.Errorf("Run: %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("Run did not return")
			}
			if how == "eof" {
				select {
				case err := <-served:
					if err != nil {
						t.Errorf("Serve: %v", err)
					}
				case <-time.After(10 * time.Second):
					t.Fatal("the runner did not exit after EOF")
				}
			}
			deadline := time.Now().Add(5 * time.Second)
			for alive(pid) && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			if alive(pid) {
				syscall.Kill(pid, syscall.SIGKILL)
				t.Errorf("grandchild %d still runs", pid)
			}
		})
	}
}

// alive reports whether the process runs; a zombie counts as gone.
func alive(pid int) bool {
	if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		return false
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	// The state follows the command name in parentheses.
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	return i < 0 || i+2 >= len(s) || s[i+2] != 'Z'
}

type writerFunc func([]byte)

func (f writerFunc) Write(p []byte) (int, error) { f(p); return len(p), nil }

const transcript = `{"type":"user","message":{"role":"user","content":"hi"}}
{"type":"assistant","message":{"id":"msg_1","usage":{"input_tokens":2,"cache_creation_input_tokens":4351,"cache_read_input_tokens":0,"output_tokens":447}}}
{"type":"cost-state","sessionId":"old","totalCostUSD":0.25}
`

func TestSession(t *testing.T) {
	cfg, c, _, seen := fake(t, "ok", 0)
	path, err := agents.TranscriptPath(cfg.Dir, "old")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(transcript), 0o600); err != nil {
		t.Fatal(err)
	}

	if !cfg.SessionExists("old") {
		t.Error("SessionExists(old) = false")
	}
	if cost, err := c.SessionCost(cfg.Dir, "old"); err != nil || cost != 0.25 {
		t.Errorf("SessionCost(old) = %v, %v", cost, err)
	}
	if cfg.SessionExists("missing") {
		t.Error("SessionExists(missing) = true")
	}
	if _, err := c.SessionCost(cfg.Dir, "missing"); err == nil {
		t.Error("SessionCost(missing): no error")
	}

	// Resume asks the runner for the cost so far.
	_, u, err := agents.Resume(cfg, "old").Send(context.Background(), "again", nil)
	if err != nil {
		t.Fatal(err)
	}
	if d := u.CostUSD - 0.05; d > 1e-9 || d < -1e-9 {
		t.Errorf("cost = %v, want 0.05 (0.30 - 0.25 from the transcript)", u.CostUSD)
	}
	if r := seen(); !strings.Contains(strings.Join(r.Args, " "), "--resume old") {
		t.Errorf("args = %q", r.Args)
	}
}

// A malformed line from the app is skipped; the runner carries on.
func TestRunnerSkipsMalformedLine(t *testing.T) {
	cfg, c, _, _ := fake(t, "ok", 0)
	c.wmu.Lock()
	_, err := c.w.Write([]byte("not json\n{\"type\":\"bogus\"}\n"))
	c.wmu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := agents.New(context.Background(), cfg, "hi", nil); err != nil {
		t.Fatal(err)
	}
}

// fakeRunner is the runner's end of a connection, driven by the test.
type fakeRunner struct {
	in  *bufio.Reader
	out *io.PipeWriter
}

func (f *fakeRunner) read(t *testing.T) msg {
	t.Helper()
	line, err := readLine(f.in)
	if err != nil {
		t.Fatal(err)
	}
	var m msg
	if err := json.Unmarshal(line, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (f *fakeRunner) write(t *testing.T, s string) {
	t.Helper()
	if _, err := io.WriteString(f.out, s+"\n"); err != nil {
		t.Fatal(err)
	}
}

// dialFake dials a runner the test drives. reply is what it answers to the
// app's hello. It returns what Dial returned.
func dialFake(t *testing.T, reply string) (*fakeRunner, *Conn, error) {
	t.Helper()
	appR, runnerW := io.Pipe()
	runnerR, appW := io.Pipe()
	f := &fakeRunner{in: bufio.NewReader(runnerR), out: runnerW}
	t.Cleanup(func() { runnerW.Close(); runnerR.Close() })
	tl := newTestLog(t)
	go func() {
		line, err := readLine(f.in)
		if err != nil || !bytes.Contains(line, []byte(`"hello"`)) {
			runnerW.CloseWithError(fmt.Errorf("no hello: %q, %v", line, err))
			return
		}
		io.WriteString(runnerW, reply)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := Dial(ctx, appR, appW, nil, tl.logf)
	return f, c, err
}

func TestVersionMismatch(t *testing.T) {
	t.Run("runner", func(t *testing.T) {
		appR, runnerW := io.Pipe()
		runnerR, appW := io.Pipe()
		served := make(chan error, 1)
		go func() {
			served <- Serve(context.Background(), runnerR, runnerW, ServeOptions{})
			runnerW.Close()
		}()
		go io.WriteString(appW, `{"type":"hello","protocol":999,"version":"future"}`+"\n")
		line, err := readLine(bufio.NewReader(appR))
		if err != nil {
			t.Fatal(err)
		}
		var m msg
		if err := json.Unmarshal(line, &m); err != nil || m.Type != typeHello || !strings.Contains(m.Error, "protocol 999") {
			t.Errorf("reply %s", line)
		}
		if err := <-served; err == nil || !strings.Contains(err.Error(), "protocol 999") {
			t.Errorf("Serve: %v", err)
		}
	})
	t.Run("app", func(t *testing.T) {
		_, _, err := dialFake(t, `{"type":"hello","protocol":999,"version":"future"}`+"\n")
		if err == nil || !strings.Contains(err.Error(), "protocol 999") {
			t.Errorf("Dial: %v", err)
		}
	})
	t.Run("refused", func(t *testing.T) {
		_, _, err := dialFake(t, `{"type":"hello","protocol":2,"error":"nope"}`+"\n")
		if err == nil || !strings.Contains(err.Error(), "nope") {
			t.Errorf("Dial: %v", err)
		}
	})
}

// Lines before the runner's hello, such as a shell's greeting, are logged
// and skipped.
func TestGreetingSkipped(t *testing.T) {
	_, c, err := dialFake(t, "Welcome to the VM\n"+`{"type":"hello","protocol":2,"version":"v","claude_version":"2.1"}`+"\n")
	if err != nil {
		t.Fatal(err)
	}
	if c.Info() != (Info{Version: "v", ClaudeVersion: "2.1"}) {
		t.Errorf("info = %+v", c.Info())
	}
}

const okHello = `{"type":"hello","protocol":2,"version":"v"}` + "\n"

// After the hello, a malformed line from the runner ends the connection,
// and running calls fail.
func TestMalformedLineFromRunner(t *testing.T) {
	f, c, err := dialFake(t, okHello)
	if err != nil {
		t.Fatal(err)
	}
	ran := make(chan error, 1)
	go func() { ran <- c.Run(context.Background(), agents.Proc{Argv: []string{"claude"}}) }()
	if m := f.read(t); m.Type != typeSpawn || m.ID == "" {
		t.Fatalf("got %+v, want a spawn", m)
	}
	f.write(t, "garbage")
	if err := <-ran; !errors.Is(err, ErrLost) || !strings.Contains(err.Error(), "garbage") {
		t.Errorf("Run: %v", err)
	}
	if !errors.Is(c.Err(), ErrLost) {
		t.Errorf("Err() = %v", c.Err())
	}
	if err := c.Run(context.Background(), agents.Proc{Argv: []string{"claude"}}); !errors.Is(err, ErrLost) {
		t.Errorf("Run after the end: %v", err)
	}
}

// When the connection drops, running calls fail; output and exits that
// came before still count.
func TestDrop(t *testing.T) {
	f, c, err := dialFake(t, okHello)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	ran := make(chan error, 2)
	go func() { ran <- c.Run(context.Background(), agents.Proc{Argv: []string{"a"}, Stdout: &out}) }()
	first := f.read(t)
	go func() { ran <- c.Run(context.Background(), agents.Proc{Argv: []string{"b"}}) }()
	f.read(t)
	f.write(t, fmt.Sprintf(`{"type":"out","id":%q,"line":"partial"}`, first.ID))
	f.write(t, fmt.Sprintf(`{"type":"exit","id":%q,"code":3}`, first.ID))
	f.out.Close()

	var lost, exited int
	for range 2 {
		var ee *ExitError
		switch err := <-ran; {
		case errors.Is(err, ErrLost):
			lost++
		case errors.As(err, &ee) && ee.Code == 3:
			exited++
		default:
			t.Errorf("Run: %v", err)
		}
	}
	if lost != 1 || exited != 1 {
		t.Errorf("%d lost, %d exited, want 1 each", lost, exited)
	}
	if out.String() != "partial\n" {
		t.Errorf("stdout = %q", out.String())
	}
	if _, err := c.SessionCost("/", "x"); !errors.Is(err, ErrLost) {
		t.Errorf("SessionCost after the drop: %v", err)
	}
}

func TestLineWriter(t *testing.T) {
	var got []string
	lw := &lineWriter{send: func(l string) { got = append(got, l) }}
	for _, s := range []string{"a", "b\nc", "\n\nd"} {
		lw.Write([]byte(s))
	}
	lw.close()
	lw.Write([]byte("late\n"))
	if want := []string{"ab", "c", "", "d"}; !reflect.DeepEqual(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
}
