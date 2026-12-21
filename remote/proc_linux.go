package remote

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"

	"github.com/severinraez/thoughttree/agents"
	"github.com/severinraez/thoughttree/internal/feed"
)

// runGroup runs p in a process group of its own and waits for it. When ctx
// is cancelled it sends SIGINT to the whole group, so that the tools claude
// started are interrupted too, and SIGKILL to what is left of the group
// after grace; it returns only once the group is gone or has been killed.
// If the runner dies, the kernel interrupts the group's leader.
//
// agents.Local is not enough here: it signals only claude itself, and on the
// host the process it starts is a launcher whose children are not its
// concern.
func runGroup(ctx context.Context, p agents.Proc, grace time.Duration) error {
	cmd := exec.Command(p.Argv[0], p.Argv[1:]...)
	cmd.Dir = p.Dir
	if len(p.Env) > 0 {
		cmd.Env = append(os.Environ(), p.Env...)
	}
	cmd.Stdout = p.Stdout
	cmd.Stderr = p.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGINT}
	// A grandchild that keeps stdout open must not keep Wait waiting.
	cmd.WaitDelay = grace + time.Second

	// The kernel sends Pdeathsig when the thread that started the child
	// ends, so that thread must live as long as the child.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := feed.Start(cmd, p.Stdin); err != nil {
		return err
	}
	pgid := cmd.Process.Pid

	exited := make(chan struct{})
	interrupted := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
		case <-exited:
			return
		}
		_ = syscall.Kill(-pgid, syscall.SIGINT)
		close(interrupted)
		select {
		case <-time.After(grace):
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		case <-exited:
		}
	}()
	err := cmd.Wait()
	close(exited)

	select {
	case <-interrupted:
		// claude has exited, but what it started may still be ending.
		// As long as one of them lives, the group's ID can't be reused,
		// so signalling it is safe.
		deadline := time.Now().Add(grace)
		for groupAlive(pgid) && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
	default:
	}
	return err
}

// groupAlive reports whether the process group still has a member.
func groupAlive(pgid int) bool {
	return !errors.Is(syscall.Kill(-pgid, 0), syscall.ESRCH)
}
