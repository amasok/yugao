//go:build unix

package gitrepo

import (
	"os/exec"
	"syscall"
)

// detach runs c in a session of its own, without a controlling terminal: ssh then cannot
// open /dev/tty to ask for a passphrase or to confirm a host key (over the TUI), and fails
// instead of waiting.
func detach(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
