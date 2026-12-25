//go:build !unix

package rex

import "os/exec"

// own does nothing here: a session of its own is unix's.
func own(*exec.Cmd) {}
