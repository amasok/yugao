//go:build unix

package usercmd

import (
	"os"
	"os/exec"
	"sync"
	"syscall"
)

// detach makes cmd run in a session of its own: with no controlling terminal, it cannot
// open /dev/tty and write on the TUI's screen, and the terminal's signals do not reach it.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// stderrTail reads a command's standard error to its end (so that the command, and what
// it started, never waits on a full pipe), keeping its first MaxStderr bytes.
//
// Every read is one system call made with mu held (readOnce), by the follower or by read:
// so read can take what the pipe holds at that moment, in order, without waiting for
// whoever still has the pipe open.
type stderrTail struct {
	rc syscall.RawConn

	mu  sync.Mutex
	buf []byte
	end bool
}

// How one read went.
type readState int

const (
	readMore  readState = iota // something was read
	readAgain                  // nothing to read now
	readEnd                    // the end (no one has the pipe open), or an error
)

// follow reads r, the reading end of the pipe, till its end, and closes it.
func follow(r *os.File) *stderrTail {
	t := &stderrTail{}
	rc, err := r.SyscallConn()
	if err != nil {
		t.end = true
		r.Close()
		return t
	}
	t.rc = rc
	go func() {
		defer r.Close()
		for {
			st := readEnd
			err := rc.Read(func(fd uintptr) bool {
				st = t.readOnce(int(fd))
				return st != readAgain // (readAgain: wait till there is something)
			})
			if err != nil || st == readEnd {
				return
			}
		}
	}()
	return t
}

// readOnce reads the pipe fd (which does not block) once.
func (t *stderrTail) readOnce(fd int) readState {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.end {
		return readEnd
	}
	var p [4096]byte
	for {
		n, err := syscall.Read(fd, p[:])
		switch {
		case n > 0:
			t.buf = keep(t.buf, p[:n])
			return readMore
		case err == syscall.EINTR:
			continue
		case err == syscall.EAGAIN:
			return readAgain
		}
		t.end = true
		return readEnd
	}
}

// full reports whether MaxStderr bytes are kept: nothing read from now on is.
func (t *stderrTail) full() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.buf) >= MaxStderr
}

// read is what the command has written so far (the first MaxStderr bytes of it): what the
// follower read and what the pipe holds now. It does not wait for the pipe's end.
func (t *stderrTail) read() []byte {
	if t.rc != nil {
		// (an error: the follower has closed the pipe, at its end)
		_ = t.rc.Control(func(fd uintptr) {
			// Till the pipe is empty or enough is kept: whoever goes on writing to it does
			// not keep this waiting (the follower reads the rest).
			for !t.full() && t.readOnce(int(fd)) == readMore {
			}
		})
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]byte(nil), t.buf...)
}
