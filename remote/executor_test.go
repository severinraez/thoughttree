package remote

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/internal/fakeclaude"
)

// testRunnerEnv makes the test binary serve as "thoughttree runner" when
// started with the argument runner.
const testRunnerEnv = "THOUGHTTREE_TEST_RUNNER"

// testRunner is "thoughttree runner" in the test binary, as in main.go.
func testRunner() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	err := Serve(ctx, os.Stdin, os.Stdout, ServeOptions{Grace: 2 * time.Second, Log: log.New(os.Stderr, "runner: ", 0)})
	if err != nil {
		return 1
	}
	return 0
}

// vm is a fake runner machine: a home directory, and start, stop and
// connect scripts that act on it. Its connect script stands in for ssh: it
// logs its arguments, drops the options and the destination and runs the
// remote command locally, with HOME pointing to the fake home, so that
// ~/.cache/thoughttree/runner-<hash> is what start left there.
type vm struct {
	t    *testing.T
	dir  string // logs and scripts
	home string
}

const okStart = `mkdir -p "$HOME/.cache/thoughttree" && ln -sf "$1" "$HOME/.cache/thoughttree/runner-$2"`

func newVM(t *testing.T) *vm {
	t.Helper()
	v := &vm{t: t, dir: t.TempDir(), home: t.TempDir()}
	v.setStart(okStart + "\necho started")
	v.script("stop", `echo "$@" >> "$D/stop.log"; echo stopping >&2`)
	v.setConnect(`
cmd=
dest=
while [ $# -gt 0 ]; do
	case $1 in
	-o|-R) shift 2;;
	-*) shift;;
	*) if [ -z "$dest" ]; then dest=$1; else cmd="$cmd $1"; fi; shift;;
	esac
done
echo $$ > "$D/connect.pid"
export THOUGHTTREE_TEST_RUNNER=1
exec sh -c "exec $cmd"`)
	return v
}

// script writes a shell script named name. In it, $D is v.dir and $HOME
// the fake home.
func (v *vm) script(name, body string) string {
	v.t.Helper()
	path := filepath.Join(v.dir, name)
	s := "#!/bin/sh\nD='" + v.dir + "'\nexport HOME='" + v.home + "'\n" + body + "\n"
	if err := os.WriteFile(path+".tmp", []byte(s), 0o755); err != nil {
		v.t.Fatal(err)
	}
	// Renamed into place, so that a running copy isn't rewritten.
	if err := os.Rename(path+".tmp", path); err != nil {
		v.t.Fatal(err)
	}
	return path
}

// setStart sets the start script; every call is logged to start.log.
func (v *vm) setStart(body string) {
	v.script("start", `echo "$@" >> "$D/start.log"`+"\n"+body)
}

// setConnect sets the connect script; its arguments go to connect.log.
func (v *vm) setConnect(body string) {
	v.script("connect", `echo "$@" >> "$D/connect.log"`+"\n"+body)
}

// lines returns the lines of one of the logs.
func (v *vm) lines(name string) []string {
	b, err := os.ReadFile(filepath.Join(v.dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		v.t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

func (v *vm) options(port int) Options {
	tl := newTestLog(v.t)
	return Options{
		Name:    "testvm",
		Start:   []string{filepath.Join(v.dir, "start")},
		Stop:    []string{filepath.Join(v.dir, "stop"), "now"},
		Connect: []string{filepath.Join(v.dir, "connect"), "dev@vm"},
		Port:    port,
		AppPort: 18200,
		Log:     tl.logf,
	}
}

// executor returns an Executor on v whose claude is the fake in mode, and
// a Config that runs claude through it. It is closed at the end of the
// test.
func (v *vm) executor(mode string, port int) (*Executor, agents.Config, Options) {
	v.t.Helper()
	command, _ := fakeclaude.Setup(v.t, mode)
	opts := v.options(port)
	opts.Claude = command
	e := NewExecutor(opts)
	v.t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		e.Close(ctx)
	})
	return e, agents.Config{Command: command, Dir: v.t.TempDir(), Exec: e}, opts
}

// waitState waits until e is in state s.
func waitState(t *testing.T, e *Executor, s State) Status {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		st := e.Status()
		if st.State == s {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("state %s (err %v), want %s", st.State, st.Err, s)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestExecutorTurn(t *testing.T) {
	v := newVM(t)
	e, cfg, _ := v.executor("ok", 18123)
	if st := e.Status(); st.State != StateStopped {
		t.Fatalf("state before the first spawn = %s", st.State)
	}

	for i := range 2 {
		_, answer, _, err := agents.New(context.Background(), cfg, "hi", nil)
		if err != nil {
			t.Fatal(err)
		}
		if string(answer) != `"echo: hi"` {
			t.Errorf("turn %d: answer %s", i, answer)
		}
	}

	st := e.Status()
	if st.State != StateConnected || !st.Started || st.Err != nil {
		t.Errorf("status = %+v", st)
	}
	if st.Info.ClaudeVersion != fakeclaude.Version || st.Info.Version == "" {
		t.Errorf("info = %+v", st.Info)
	}

	// One start and one connect for both turns.
	starts := v.lines("start.log")
	if len(starts) != 1 {
		t.Fatalf("start ran %d times: %q", len(starts), starts)
	}
	hash, err := self()
	if err != nil {
		t.Fatal(err)
	}
	want := "/proc/" + strconv.Itoa(os.Getpid()) + "/exe " + hash.hash
	if starts[0] != want {
		t.Errorf("start got %q, want %q", starts[0], want)
	}
	connects := v.lines("connect.log")
	wantConnect := "dev@vm -o ExitOnForwardFailure=yes -R 127.0.0.1:18123:127.0.0.1:18200 ~/.cache/thoughttree/runner-" + hash.hash + " runner"
	if len(connects) != 1 || connects[0] != wantConnect {
		t.Errorf("connect got %q, want once %q", connects, wantConnect)
	}
}

func TestSelfHash(t *testing.T) {
	s, err := self()
	if err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	h, err := hashFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if s.hash != h || len(h) != 16 {
		t.Errorf("self hash %q, the executable's %q", s.hash, h)
	}
}

// Spawns that arrive together while the runner is stopped share one start.
func TestExecutorConcurrentStart(t *testing.T) {
	v := newVM(t)
	v.setStart("sleep 0.3\n" + okStart)
	_, cfg, _ := v.executor("ok", 0)

	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, _, err := agents.New(context.Background(), cfg, "hi", nil)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	if n := len(v.lines("start.log")); n != 1 {
		t.Errorf("start ran %d times", n)
	}
	if n := len(v.lines("connect.log")); n != 1 {
		t.Errorf("connect ran %d times", n)
	}
}

func TestExecutorStartFails(t *testing.T) {
	v := newVM(t)
	v.setStart(`echo "==> starting dev-vm" >&2; echo "error: domain not found" >&2; exit 3`)
	e, cfg, _ := v.executor("ok", 0)

	_, _, _, err := agents.New(context.Background(), cfg, "hi", nil)
	var se *StartError
	if !errors.As(err, &se) || se.Step != "start" {
		t.Fatalf("err = %v, want a StartError from start", err)
	}
	if msg := err.Error(); !strings.Contains(msg, "runner testvm: start:") || !strings.Contains(msg, "exit status 3") ||
		!strings.Contains(msg, "domain not found") {
		t.Errorf("message %q", msg)
	}
	st := e.Status()
	if st.State != StateError || st.Err == nil || !strings.Contains(st.Err.Error(), "domain not found") {
		t.Errorf("status = %+v", st)
	}
	if v.lines("connect.log") != nil {
		t.Error("connect ran after a failed start")
	}

	// Fixed: the next spawn tries again.
	v.setStart(okStart)
	if _, _, _, err := agents.New(context.Background(), cfg, "hi", nil); err != nil {
		t.Fatal(err)
	}
	if st := e.Status(); st.State != StateConnected || st.Started {
		t.Errorf("status = %+v, want connected, not started", st)
	}
}

func TestExecutorStartTimeout(t *testing.T) {
	v := newVM(t)
	v.setStart(`sleep 30 & echo $! > "$D/sleep.pid"; wait`)
	e, cfg, opts := v.executor("ok", 0)
	opts.StartTimeout = 300 * time.Millisecond
	e.opts.StartTimeout = opts.StartTimeout

	began := time.Now()
	_, _, _, err := agents.New(context.Background(), cfg, "hi", nil)
	if err == nil || !strings.Contains(err.Error(), "start: did not finish within 300ms") {
		t.Fatalf("err = %v", err)
	}
	if d := time.Since(began); d > 10*time.Second {
		t.Errorf("took %v", d)
	}
	if st := e.Status(); st.State != StateError {
		t.Errorf("state = %s", st.State)
	}
	// The script's child went with it.
	b, err := os.ReadFile(filepath.Join(v.dir, "sleep.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	deadline := time.Now().Add(5 * time.Second)
	for alive(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if alive(pid) {
		syscall.Kill(pid, syscall.SIGKILL)
		t.Errorf("the start script's child %d still runs", pid)
	}
}

func TestExecutorPortClash(t *testing.T) {
	v := newVM(t)
	v.setConnect(`echo "Error: remote port forwarding failed for listen port 18123" >&2; exit 255`)
	e, cfg, _ := v.executor("ok", 18123)

	_, _, _, err := agents.New(context.Background(), cfg, "hi", nil)
	var se *StartError
	if !errors.As(err, &se) || se.Step != "connect" {
		t.Fatalf("err = %v, want a StartError from connect", err)
	}
	if want := "runner testvm: connect: port 18123 in use in the VM"; !strings.Contains(err.Error(), want) {
		t.Errorf("message %q, want it to contain %q", err, want)
	}
	if st := e.Status(); st.State != StateError {
		t.Errorf("state = %s", st.State)
	}
}

func TestExecutorConnectFails(t *testing.T) {
	v := newVM(t)
	v.setConnect(`echo "ssh: connect to host 192.168.100.2 port 22: No route to host" >&2; exit 255`)
	_, cfg, _ := v.executor("ok", 18123)

	_, _, _, err := agents.New(context.Background(), cfg, "hi", nil)
	if err == nil || !strings.Contains(err.Error(), "exit status 255: ssh: connect to host 192.168.100.2 port 22: No route to host") {
		t.Fatalf("err = %v", err)
	}
}

// A connect that never says hello runs into the connect timeout.
func TestExecutorConnectTimeout(t *testing.T) {
	v := newVM(t)
	v.setConnect(`echo "Welcome to the VM"; exec sleep 30`)
	e, cfg, _ := v.executor("ok", 0)
	e.opts.ConnectTimeout = 300 * time.Millisecond

	_, _, _, err := agents.New(context.Background(), cfg, "hi", nil)
	if err == nil || !strings.Contains(err.Error(), "connect: no answer from the runner within 300ms") {
		t.Fatalf("err = %v", err)
	}
}

// When the connection drops, the running processes fail, the runner goes
// back to stopped, and the next spawn brings it up again.
func TestExecutorDropAndRestart(t *testing.T) {
	v := newVM(t)
	e, cfg, _ := v.executor("sleep", 0)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	failed := make(chan error, 1)
	go func() {
		_, _, _, err := agents.New(ctx, cfg, "hi", nil)
		failed <- err
	}()
	waitState(t, e, StateConnected)
	// Kill the connect process (the runner, after its execs), as when
	// ssh dies.
	var pid int
	deadline := time.Now().Add(10 * time.Second)
	for pid == 0 && time.Now().Before(deadline) {
		b, _ := os.ReadFile(filepath.Join(v.dir, "connect.pid"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond) // let the spawn reach the runner
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-failed:
		if !errors.Is(err, ErrLost) {
			t.Errorf("the running turn ended with %v, want ErrLost", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the running turn did not end after the drop")
	}
	st := waitState(t, e, StateStopped)
	if !errors.Is(st.Err, ErrLost) {
		t.Errorf("status after the drop = %+v", st)
	}

	fakeclaude.Setup(t, "ok")
	if _, _, _, err := agents.New(context.Background(), cfg, "hi", nil); err != nil {
		t.Fatal(err)
	}
	if n := len(v.lines("start.log")); n != 2 {
		t.Errorf("start ran %d times, want 2", n)
	}
	if n := len(v.lines("connect.log")); n != 2 {
		t.Errorf("connect ran %d times, want 2", n)
	}
}

// When the runner is told to stop during a turn, by a signal or by the Stop
// button, claude is interrupted cleanly and prints a result about that. The
// turn's error says that the runner went away instead.
func TestExecutorRunnerStopped(t *testing.T) {
	for _, how := range []string{"signal", "stop"} {
		t.Run(how, func(t *testing.T) {
			v := newVM(t)
			e, cfg, _ := v.executor("sleep", 0)
			running := make(chan struct{})
			var once sync.Once
			cfg.OnEvent = func(ev agents.Event) {
				if ev.Kind == agents.EventSession {
					once.Do(func() { close(running) })
				}
			}
			type outcome struct {
				s   *agents.Session
				err error
			}
			ended := make(chan outcome, 1)
			go func() {
				s, _, _, err := agents.New(context.Background(), cfg, "hi", nil)
				ended <- outcome{s, err}
			}()
			select {
			case <-running:
			case <-time.After(20 * time.Second):
				t.Fatal("the turn did not start")
			}
			if how == "signal" {
				// The connect script execs the runner, so this is its PID.
				pid, err := strconv.Atoi(v.lines("connect.pid")[0])
				if err != nil {
					t.Fatal(err)
				}
				if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
			} else if err := e.Stop(context.Background()); err != nil {
				t.Fatal(err)
			}
			select {
			case o := <-ended:
				if !errors.Is(o.err, ErrLost) || !strings.Contains(o.err.Error(), "the runner was stopped") || strings.Contains(o.err.Error(), "error_during_execution") {
					t.Errorf("the turn ended with %v", o.err)
				}
				if o.s == nil || o.s.ID() != "sess-new" {
					t.Errorf("session = %v, want sess-new kept", o.s)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("the turn did not end")
			}
			waitState(t, e, StateStopped)
		})
	}
}

func TestExecutorCloseStopsOnlyIfStarted(t *testing.T) {
	for _, started := range []bool{false, true} {
		t.Run("started="+strconv.FormatBool(started), func(t *testing.T) {
			v := newVM(t)
			if !started {
				v.setStart(okStart)
			}
			e, cfg, _ := v.executor("ok", 0)
			if _, _, _, err := agents.New(context.Background(), cfg, "hi", nil); err != nil {
				t.Fatal(err)
			}
			if err := e.Close(context.Background()); err != nil {
				t.Fatal(err)
			}
			stops := v.lines("stop.log")
			if started && (len(stops) != 1 || stops[0] != "now") {
				t.Errorf("stop ran with %q, want once with \"now\"", stops)
			}
			if !started && stops != nil {
				t.Errorf("stop ran (%q) though start didn't start the VM", stops)
			}
			if st := e.Status(); st.State != StateStopped {
				t.Errorf("state after Close = %s", st.State)
			}
			if _, _, _, err := agents.New(context.Background(), cfg, "hi", nil); !errors.Is(err, ErrClosed) {
				t.Errorf("spawn after Close: %v, want ErrClosed", err)
			}
		})
	}
}

// Close before any spawn starts and stops nothing.
func TestExecutorCloseUnused(t *testing.T) {
	v := newVM(t)
	e, _, _ := v.executor("ok", 0)
	if err := e.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v.lines("start.log") != nil || v.lines("stop.log") != nil {
		t.Error("start or stop ran")
	}
}

// Stop (the UI's button) interrupts the running processes, runs stop, and
// the next spawn starts the runner again.
func TestExecutorStop(t *testing.T) {
	v := newVM(t)
	e, cfg, _ := v.executor("sleep", 0)

	failed := make(chan error, 1)
	go func() {
		_, _, _, err := agents.New(context.Background(), cfg, "hi", nil)
		failed <- err
	}()
	waitState(t, e, StateConnected)
	time.Sleep(200 * time.Millisecond)
	if err := e.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-failed:
		// The runner interrupted claude, which reports an error result.
		if err == nil {
			t.Error("the running turn succeeded after Stop")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the running turn did not end after Stop")
	}
	if n := len(v.lines("stop.log")); n != 1 {
		t.Errorf("stop ran %d times", n)
	}
	if st := e.Status(); st.State != StateStopped || st.Err != nil || st.Started {
		t.Errorf("status after Stop = %+v", st)
	}

	fakeclaude.Setup(t, "ok")
	if _, _, _, err := agents.New(context.Background(), cfg, "hi", nil); err != nil {
		t.Fatal(err)
	}
	if n := len(v.lines("start.log")); n != 2 {
		t.Errorf("start ran %d times, want 2", n)
	}
}

// Stop while the runner is starting aborts the start.
func TestExecutorStopWhileStarting(t *testing.T) {
	v := newVM(t)
	v.setStart(`echo started; exec sleep 30`)
	e, cfg, _ := v.executor("ok", 0)

	failed := make(chan error, 1)
	go func() {
		_, _, _, err := agents.New(context.Background(), cfg, "hi", nil)
		failed <- err
	}()
	waitState(t, e, StateStarting)
	time.Sleep(200 * time.Millisecond)
	if err := e.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-failed:
		var se *StartError
		if !errors.As(err, &se) || !strings.Contains(err.Error(), "stopped") {
			t.Errorf("err = %v, want a StartError saying stopped", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the spawn did not end after Stop")
	}
	if st := e.Status(); st.State != StateStopped || st.Err != nil {
		t.Errorf("status = %+v", st)
	}
	// It printed "started" before it was aborted, so stop ran.
	if n := len(v.lines("stop.log")); n != 1 {
		t.Errorf("stop ran %d times, want 1", n)
	}
}

// A caller whose context ends stops waiting; the start goes on.
func TestExecutorConnectContext(t *testing.T) {
	v := newVM(t)
	v.setStart("sleep 0.5\n" + okStart)
	e, _, _ := v.executor("ok", 0)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := e.Connect(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	waitState(t, e, StateConnected)
}

func TestExecutorSessionNotConnected(t *testing.T) {
	v := newVM(t)
	e, _, _ := v.executor("ok", 0)
	if e.SessionExists(t.TempDir(), "x") {
		t.Error("a session exists on a stopped runner")
	}
	if v.lines("start.log") != nil {
		t.Error("SessionExists started the runner")
	}
}

func TestExecutorSessionCostStarts(t *testing.T) {
	v := newVM(t)
	e, _, _ := v.executor("ok", 0)
	dir := t.TempDir()
	// The transcript lies where the fake claude's CLAUDE_CONFIG_DIR says;
	// the runner reads it there.
	path, err := agents.TranscriptPath(dir, "old")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(transcript), 0o600); err != nil {
		t.Fatal(err)
	}
	cost, err := e.SessionCost(dir, "old")
	if err != nil {
		t.Fatal(err)
	}
	if cost != 0.25 {
		t.Errorf("cost = %v", cost)
	}
	if !e.SessionExists(dir, "old") {
		t.Error("the session does not exist")
	}
}

func TestExecutorOnChange(t *testing.T) {
	v := newVM(t)
	command, _ := fakeclaude.Setup(t, "ok")
	opts := v.options(0)
	opts.Claude = command
	var mu sync.Mutex
	var states []State
	var e *Executor
	opts.OnChange = func() {
		mu.Lock()
		s := e.Status().State
		if len(states) == 0 || states[len(states)-1] != s {
			states = append(states, s)
		}
		mu.Unlock()
	}
	e = NewExecutor(opts)
	if _, err := e.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := e.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []State{StateStarting, StateConnected, StateStopped}
	if strings.Join(stateNames(states), ",") != strings.Join(stateNames(want), ",") {
		t.Errorf("states %v, want %v", states, want)
	}
}

func stateNames(s []State) []string {
	var r []string
	for _, x := range s {
		r = append(r, string(x))
	}
	return r
}

// The Stop button runs stop even if the app didn't start the machine,
// and even before any spawn; Close after it doesn't run stop again.
func TestExecutorStopAlwaysRunsStop(t *testing.T) {
	t.Run("connected, not started", func(t *testing.T) {
		v := newVM(t)
		v.setStart(okStart) // no "started": the VM was already running
		e, cfg, _ := v.executor("ok", 0)
		if _, _, _, err := agents.New(context.Background(), cfg, "hi", nil); err != nil {
			t.Fatal(err)
		}
		if err := e.Stop(context.Background()); err != nil {
			t.Fatal(err)
		}
		if stops := v.lines("stop.log"); len(stops) != 1 || stops[0] != "now" {
			t.Errorf("stop ran with %q, want once with \"now\"", stops)
		}
		if st := e.Status(); st.State != StateStopped {
			t.Errorf("state after Stop = %s", st.State)
		}
		if err := e.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		if n := len(v.lines("stop.log")); n != 1 {
			t.Errorf("stop ran %d times after Close, want 1", n)
		}
	})
	t.Run("never connected", func(t *testing.T) {
		v := newVM(t)
		e, _, _ := v.executor("ok", 0)
		if err := e.Stop(context.Background()); err != nil {
			t.Fatal(err)
		}
		if n := len(v.lines("stop.log")); n != 1 {
			t.Errorf("stop ran %d times, want 1", n)
		}
		if v.lines("start.log") != nil {
			t.Error("Stop ran start")
		}
	})
	t.Run("stop fails", func(t *testing.T) {
		v := newVM(t)
		v.script("stop", `echo "virsh: failed to get domain" >&2; exit 1`)
		e, _, _ := v.executor("ok", 0)
		err := e.Stop(context.Background())
		if err == nil || !strings.Contains(err.Error(), "runner testvm: stop: exit status 1: virsh: failed to get domain") {
			t.Errorf("err = %v", err)
		}
	})
}

// A connect command that outlives the runner is killed soon, also if
// something it started in the background holds its output open.
func TestExecutorCloseHangingConnect(t *testing.T) {
	for name, after := range map[string]string{
		"output ends":       `exec >/dev/null; sleep 60`,
		"output stays open": `sleep 60`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v := newVM(t)
			v.setConnect(`
for a; do cmd=$a; done
export THOUGHTTREE_TEST_RUNNER=1
setsid sleep 30 </dev/null >/dev/null &
sh -c "$cmd"
` + after)
			// Not v.executor: its Setenv rules out t.Parallel.
			opts := v.options(0)
			opts.Claude = []string{"true"}
			e := NewExecutor(opts)
			if _, err := e.Connect(context.Background()); err != nil {
				t.Fatal(err)
			}
			begin := time.Now()
			if err := e.Close(context.Background()); err != nil {
				t.Fatal(err)
			}
			if d := time.Since(begin); d < commandGrace || d > commandGrace+stderrGrace+3*time.Second {
				t.Errorf("Close took %v, want about %v", d, commandGrace+stderrGrace)
			}
			if n := len(v.lines("stop.log")); n != 1 {
				t.Errorf("stop ran %d times, want 1", n)
			}
		})
	}
}
