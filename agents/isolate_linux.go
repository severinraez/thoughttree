package agents

import (
	"os/exec"
	"syscall"
)

// isolate puts claude in its own process group, so that Ctrl-C in the app's
// terminal reaches only the app, which then interrupts claude once. If the app
// dies without doing so, the kernel interrupts claude: it would otherwise
// finish its turn, perhaps while a new app already continues the session.
//
// The kernel does that when the thread that started claude ends, so the caller
// must lock its goroutine to the thread until claude has exited.
func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGINT}
}
