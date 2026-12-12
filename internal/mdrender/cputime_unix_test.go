//go:build darwin || linux || freebsd || openbsd || dragonfly || solaris

package mdrender

import (
	"time"

	"golang.org/x/sys/unix"
)

// threadCPU is the CPU time the calling thread has run (CLOCK_THREAD_CPUTIME_ID). It does not
// grow while the thread waits for a processor, so other processes do not add to it.
func threadCPU() time.Duration {
	var ts unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_THREAD_CPUTIME_ID, &ts); err != nil {
		panic(err)
	}
	return time.Duration(ts.Nano())
}
