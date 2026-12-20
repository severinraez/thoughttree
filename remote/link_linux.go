package remote

import (
	"os/exec"
	"syscall"
)

// groupAttr puts a host command in a process group of its own; with
// deathSig, the kernel sends it SIGTERM when the app dies.
func groupAttr(deathSig bool) *syscall.SysProcAttr {
	a := &syscall.SysProcAttr{Setpgid: true}
	if deathSig {
		a.Pdeathsig = syscall.SIGTERM
	}
	return a
}

// killGroup kills cmd's process group.
func killGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
