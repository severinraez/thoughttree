package remote

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// commandGrace is how long a host command (start, stop) gets after its
// context ends before what is left of its process group is killed, and how
// long its output may stay open after it exited.
const commandGrace = 5 * time.Second

// stderrGrace is how long the stderr of a connect command may stay open after
// the command exited, because something it left behind still holds it.
const stderrGrace = time.Second

// command returns a host command for start or stop: in its own process
// group, which is killed as a whole when ctx ends, so that a script's
// children (ssh, virsh) go too.
func command(ctx context.Context, argv []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.SysProcAttr = groupAttr(false)
	cmd.Cancel = func() error { killGroup(cmd); return nil }
	cmd.WaitDelay = commandGrace
	return cmd
}

// startLink starts the connect command. Its stderr is logged line by line
// through logLine and its last lines are kept. The process gets its own
// process group, so that a Ctrl-C meant for the app doesn't cut the
// connection before the app closes it, and it is signalled when the app
// dies.
func startLink(argv []string, logLine func(string)) (*link, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.SysProcAttr = groupAttr(true)
	// Plain pipes rather than cmd.StdoutPipe: Wait closes those as soon as
	// the process exits, possibly before the reader has read everything.
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return nil, err
	}
	cmd.Stdin, cmd.Stdout = inR, outW
	l := &link{cmd: cmd, stdin: inW, stdout: outR, stderr: &tail{log: logLine}, exited: make(chan struct{})}
	cmd.Stderr = l.stderr
	cmd.WaitDelay = stderrGrace
	// The kernel sends Pdeathsig when the thread that started the child
	// ends, so that thread must live as long as the child: start and wait
	// on one locked goroutine.
	started := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		err := cmd.Start()
		// The child has its own copies now.
		inR.Close()
		outW.Close()
		if err != nil {
			started <- err
			return
		}
		started <- nil
		l.err = cmd.Wait()
		close(l.exited)
	}()
	if err := <-started; err != nil {
		inW.Close()
		outR.Close()
		return nil, err
	}
	return l, nil
}
