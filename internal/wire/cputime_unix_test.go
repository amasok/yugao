//go:build darwin || linux || freebsd || openbsd || dragonfly || solaris

package wire

import (
	"syscall"
	"time"
)

// processCPU is the CPU time the process has run on every thread, and the processes it
// waited for (git) have, in user and system mode (getrusage RUSAGE_SELF and
// RUSAGE_CHILDREN). It does not grow while the process waits for a processor, so other
// processes (go test ./... runs packages side by side) do not add to it. Every goroutine
// of the process counts: a test that bounds it does not run in parallel with others.
func processCPU() time.Duration {
	var d time.Duration
	for _, who := range []int{syscall.RUSAGE_SELF, syscall.RUSAGE_CHILDREN} {
		var ru syscall.Rusage
		if err := syscall.Getrusage(who, &ru); err != nil {
			panic(err)
		}
		d += time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
	}
	return d
}
