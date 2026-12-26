//go:build !unix

package herdr

import "os/exec"

// own does nothing here: a session of its own is unix's.
func own(*exec.Cmd) {}
