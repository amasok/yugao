//go:build !unix

package usercmd

import (
	"os"
	"os/exec"
	"sync"
	"time"
)

// detach does nothing here: a session of its own is unix's.
func detach(*exec.Cmd) {}

// stderrGrace is how long read waits for the pipe's end after the command ended, where the
// pipe cannot be asked what it holds now: whoever the command started may hold it open.
const stderrGrace = 200 * time.Millisecond

// stderrTail reads a command's standard error to its end, keeping its first MaxStderr
// bytes.
type stderrTail struct {
	mu   sync.Mutex
	buf  []byte
	done chan struct{}
}

// follow reads r, the reading end of the pipe, till its end, and closes it.
func follow(r *os.File) *stderrTail {
	t := &stderrTail{done: make(chan struct{})}
	go func() {
		defer close(t.done)
		defer r.Close()
		var p [4096]byte
		for {
			n, err := r.Read(p[:])
			if n > 0 {
				t.mu.Lock()
				t.buf = keep(t.buf, p[:n])
				t.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	return t
}

// read is what the command has written (the first MaxStderr bytes of it), waiting for the
// pipe's end no longer than stderrGrace.
func (t *stderrTail) read() []byte {
	timer := time.NewTimer(stderrGrace)
	defer timer.Stop()
	select {
	case <-t.done:
	case <-timer.C:
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]byte(nil), t.buf...)
}
