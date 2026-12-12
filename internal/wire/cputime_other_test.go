//go:build !darwin && !linux && !freebsd && !openbsd && !dragonfly && !solaris

package wire

import "time"

var processStart = time.Now()

// processCPU is, where the process's CPU time is not read, the time since the process
// began: a bound in it is then on the clock, as the tests were before #149.
func processCPU() time.Duration { return time.Since(processStart) }
