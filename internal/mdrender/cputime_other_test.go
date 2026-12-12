//go:build !darwin && !linux && !freebsd && !openbsd && !dragonfly && !solaris

package mdrender

import "time"

var processStart = time.Now()

// threadCPU is, where the thread's CPU time is not read, the time since the process began:
// cpuTime then measures the time on the clock, as the tests did before #149.
func threadCPU() time.Duration { return time.Since(processStart) }
