//go:build !linux

package remote

import (
	"os/exec"
	"syscall"
)

// groupAttr does nothing: only on Linux do host commands get a process group
// of their own.
func groupAttr(bool) *syscall.SysProcAttr { return nil }

// killGroup kills cmd's process.
func killGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
