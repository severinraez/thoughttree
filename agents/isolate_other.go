//go:build !linux

package agents

import "os/exec"

// isolate does nothing here. See isolate_linux.go.
func isolate(*exec.Cmd) {}
