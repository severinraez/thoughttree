package agents

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"

	"github.com/severinraez/thoughttree/internal/feed"
)

// Executor runs claude and reads the transcripts claude keeps, wherever claude
// runs. Config.Exec picks one; nil means Local, which runs claude on this
// machine.
type Executor interface {
	// Run runs p and waits until it has exited and its output has been
	// written. The error is nil if it exited with status 0; for another
	// exit status it should be an *exec.ExitError or wrap a description of
	// it.
	//
	// When ctx is cancelled, Run interrupts p as Ctrl-C would (SIGINT), so
	// that claude can write its result; if p has not exited after a grace
	// period, Run kills it.
	//
	// If the executor interrupted p for a reason of its own, the error wraps
	// ErrInterrupted and says why.
	Run(ctx context.Context, p Proc) error

	// SessionExists reports whether claude has stored a conversation for
	// the session with the given ID, started in dir. See the function
	// SessionExists.
	SessionExists(dir, sessionID string) bool

	// SessionCost returns the session's cumulative cost in USD as claude
	// last recorded it in the transcript. See TranscriptUsage.
	SessionCost(dir, sessionID string) (float64, error)
}

// ErrInterrupted is wrapped by the error of an Executor's Run that interrupted
// the process itself, without its ctx being cancelled. What claude prints then
// is only about the interrupt, so the executor's error is reported instead.
var ErrInterrupted = errors.New("interrupted")

// Proc is one process for an Executor to run.
type Proc struct {
	// Argv is the program and its arguments. It is not empty.
	Argv []string
	// Dir is the working directory. Empty means the executor's current
	// directory.
	Dir string
	// Env holds extra environment variables as "KEY=value", added to the
	// executor's own environment. Nil means that environment unchanged.
	Env []string
	// Stdin is the process's standard input; nil means none. It may stay open
	// while the process runs, and is passed on as it comes. Run does not wait
	// for its end once the process has exited, and may leave a goroutine
	// reading it: the caller must end it after Run returns.
	Stdin io.Reader
	// Stdout and Stderr receive the process's output; nil discards it.
	Stdout, Stderr io.Writer
}

// Local is the Executor that runs claude on this machine and reads the
// transcripts in this machine's claude config dir.
type Local struct{}

// Run implements Executor. On Linux claude runs in its own process group and
// is interrupted if the app dies (see isolate).
func (Local) Run(ctx context.Context, p Proc) error {
	cmd := exec.CommandContext(ctx, p.Argv[0], p.Argv[1:]...)
	cmd.Dir = p.Dir
	if len(p.Env) > 0 {
		cmd.Env = append(os.Environ(), p.Env...)
	}
	cmd.Stdout = p.Stdout
	cmd.Stderr = p.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = interruptGrace
	isolate(cmd)
	// For isolate: the thread that starts claude must live as long as claude.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := feed.Start(cmd, p.Stdin); err != nil {
		return err
	}
	return cmd.Wait()
}

// SessionExists implements Executor.
func (Local) SessionExists(dir, sessionID string) bool {
	return SessionExists(dir, sessionID)
}

// SessionCost implements Executor.
func (Local) SessionCost(dir, sessionID string) (float64, error) {
	u, err := TranscriptUsage(dir, sessionID)
	return u.CostUSD, err
}

// executor returns cfg.Exec, or Local if it is nil.
func (cfg Config) executor() Executor {
	if cfg.Exec != nil {
		return cfg.Exec
	}
	return Local{}
}

// SessionExists reports whether the session with the given ID, started in
// cfg.Dir, can be resumed, asking cfg's executor. See the function
// SessionExists.
func (cfg Config) SessionExists(sessionID string) bool {
	return cfg.executor().SessionExists(cfg.Dir, sessionID)
}
