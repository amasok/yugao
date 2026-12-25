//go:build unix

package herdr

import (
	"os/exec"
	"syscall"
)

// own makes cmd run in a session of its own, with no controlling terminal, and be stopped
// with what it started.
func own(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
