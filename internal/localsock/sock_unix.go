//go:build unix

package localsock

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// Supported reports whether this system has the sockets (not Windows).
const Supported = true

// staleWait is the wait before the next knock of RemoveStale (times the tries).
const staleWait = 20 * time.Millisecond

// Listener is a socket Listen made: closing it removes the socket only while it is still
// the same socket (device and inode), never a file put in its place.
type Listener struct {
	*net.UnixListener
	path string
	fi   fs.FileInfo
}

// Path is the socket's path.
func (l *Listener) Path() string { return l.path }

// Same reports whether the socket at the path is still the one Listen made (a socket of
// the user's own, the same device and inode): one removed or put in its place is not.
func (l *Listener) Same() bool {
	now, err := os.Lstat(l.path)
	return err == nil && OwnSocket(now) && os.SameFile(l.fi, now)
}

// Close stops listening and removes the socket when it is still the same one.
func (l *Listener) Close() error {
	err := l.UnixListener.Close()
	if l.Same() {
		_ = os.Remove(l.path)
	}
	return err
}

// inDir reports whether path is a name right in the folder dir.
func inDir(dir, path string) bool {
	return filepath.Dir(filepath.Clean(path)) == filepath.Clean(dir)
}

// Listen listens on path, a name right in the folder dir: dir checked (not a link, the
// user's own, 0700), a socket left by a server that died removed only when it is the
// user's own and does not answer, the new socket 0600. A path over MaxPath is
// ErrPathLong, nothing made.
func Listen(dir, path string) (*Listener, error) {
	if !PathOK(path) {
		return nil, ErrPathLong
	}
	if !inDir(dir, path) {
		return nil, ErrUnsafeDir
	}
	if err := CheckDir(dir); err != nil {
		return nil, err
	}
	if err := RemoveStale(path); err != nil {
		return nil, err
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	// The socket is removed by Listener.Close only while it is the same one.
	ln.SetUnlinkOnClose(false)
	// The umask is the whole process's: it is not changed, the socket is made 0600 at once.
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	fi, err := os.Lstat(path)
	if err != nil || !OwnSocket(fi) {
		_ = ln.Close()
		return nil, fmt.Errorf("%w: the socket made is not there", ErrLive)
	}
	return &Listener{UnixListener: ln, path: path, fi: fi}, nil
}

// knock connects to the socket p and closes the connection at once: nil is a socket that
// answers.
func knock(p string) error {
	c, err := net.DialTimeout("unix", p, time.Second)
	if err == nil {
		_ = c.Close()
	}
	return err
}

// RemoveStale removes p when it is a socket of the user's own that refuses a connection
// (a server killed without removing it); nothing there is fine.
func RemoveStale(p string) error { return RemoveStaleWith(p, knock) }

// RemoveStaleWith is RemoveStale with the knock given (a test gives the errors).
// A knock that fails for a passing reason is tried again; any other failure than a refusal
// is taken as live, and the error says why (the log shows it).
func RemoveStaleWith(p string, knock func(string) error) error {
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrLive, err)
	}
	if !OwnSocket(fi) {
		return fmt.Errorf("%w: not a socket of the user's own", ErrLive)
	}
	for i := 1; ; i++ {
		err = knock(p)
		if err == nil || !passingKnockError(err) || i >= StaleTries {
			break
		}
		time.Sleep(time.Duration(i) * staleWait)
	}
	switch {
	case err == nil:
		return fmt.Errorf("%w: it answers", ErrLive)
	case errors.Is(err, fs.ErrNotExist):
		return nil // gone while knocking
	case !errors.Is(err, syscall.ECONNREFUSED):
		return fmt.Errorf("%w: %w", ErrLive, err)
	}
	// The same socket of the user's own is still there (not one put in its place). By
	// device and inode only: a socket made after the old one was removed may get its inode
	// number again (Linux) and pass; the folder (0700, the user's own) and the server's
	// lock are the guard against that, this is the second look.
	now, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || !OwnSocket(now) || !os.SameFile(fi, now) {
		return fmt.Errorf("%w: another file was put in its place", ErrLive)
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// passingKnockError is a knock that failed because the system is busy (no buffer, no file
// left, interrupted, try again): it says nothing about the socket.
func passingKnockError(err error) bool {
	for _, e := range []syscall.Errno{syscall.EAGAIN, syscall.EINTR, syscall.ENOBUFS, syscall.ENOMEM, syscall.EMFILE, syscall.ENFILE} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// RemoveOwn removes p when it is still a socket of the user's own (the listener's close
// removes it already; this is the second look).
func RemoveOwn(p string) {
	if fi, err := os.Lstat(p); err == nil && OwnSocket(fi) {
		_ = os.Remove(p)
	}
}

// ReadLine reads the one line of a request on conn: the peer's uid is checked before
// anything is read (peer reads it; nil is PeerUID), then one line of at most max bytes,
// its '\n' counted, is read within wait. ErrOtherUser is a peer of another uid (nothing
// is to be answered), ErrBadLine a request that is not one line, too big or too slow.
// The line is given without its '\n'.
func ReadLine(conn *net.UnixConn, max int, wait time.Duration, peer func(*net.UnixConn) (int, error)) ([]byte, error) {
	if peer == nil {
		peer = PeerUID
	}
	uid, err := peer(conn)
	if err != nil || uid != os.Getuid() {
		return nil, ErrOtherUser
	}
	_ = conn.SetReadDeadline(time.Now().Add(wait))
	line, err := bufio.NewReaderSize(io.LimitReader(conn, int64(max)+1), max+1).ReadSlice('\n')
	if err != nil || len(line) > max {
		return nil, ErrBadLine
	}
	return bytes.Clone(line[:len(line)-1]), nil
}

// Sockets are the listeners Serve accepts on.
type Sockets struct {
	lns  []*Listener
	done chan struct{}
	wg   sync.WaitGroup
	once sync.Once
}

// Serve accepts on each of lns until ctx is done or Close, handing each connection to
// handle (which closes it) on its own goroutine: at most max at once, a connection more
// is closed at once.
func Serve(ctx context.Context, lns []*Listener, max int, handle func(*net.UnixConn)) *Sockets {
	ss := &Sockets{lns: lns, done: make(chan struct{})}
	sem := make(chan struct{}, max)
	for _, ln := range lns {
		ss.wg.Add(1)
		go func() {
			defer ss.wg.Done()
			for {
				conn, err := ln.AcceptUnix()
				if err != nil {
					if errors.Is(err, net.ErrClosed) {
						return
					}
					time.Sleep(10 * time.Millisecond)
					continue
				}
				select {
				case sem <- struct{}{}:
				default:
					_ = conn.Close()
					continue
				}
				ss.wg.Add(1)
				go func() {
					defer ss.wg.Done()
					defer func() { <-sem }()
					handle(conn)
				}()
			}
		}()
	}
	go func() {
		select {
		case <-ctx.Done():
			ss.Close()
		case <-ss.done:
		}
	}()
	return ss
}

// Close stops listening, removes the sockets (before the caller's lock is let go) and
// waits for the connections being answered.
func (ss *Sockets) Close() {
	ss.once.Do(func() {
		close(ss.done)
		for _, ln := range ss.lns {
			_ = ln.Close() // removes the socket only while it is the same one
		}
		ss.wg.Wait()
	})
}

// Dial connects to the socket path in the folder dir as the server is checked: dir is a
// folder of the user's own, 0700 and not a link, path a socket of the user's own, and the
// peer, once connected, of the user's own uid (a folder made again by someone else).
// ErrUnsafe is one that does not check, ErrNotThere no folder, no socket or no answer
// (and a path over MaxPath, which no Listen makes; it wraps ErrPathLong too).
func Dial(ctx context.Context, dir, path string, timeout time.Duration) (*net.UnixConn, error) {
	return dial(ctx, dir, path, timeout, PeerUID)
}

func dial(ctx context.Context, dir, path string, timeout time.Duration, peer func(*net.UnixConn) (int, error)) (*net.UnixConn, error) {
	if !PathOK(path) {
		return nil, fmt.Errorf("%w: %w", ErrNotThere, ErrPathLong)
	}
	if !inDir(dir, path) {
		return nil, ErrUnsafe
	}
	if err := CheckDir(dir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotThere
		}
		return nil, ErrUnsafe
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, ErrNotThere
	}
	if !OwnSocket(fi) {
		return nil, ErrUnsafe
	}
	d := net.Dialer{Timeout: timeout}
	c, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotThere, err)
	}
	conn := c.(*net.UnixConn)
	if uid, err := peer(conn); err != nil || uid != os.Getuid() {
		_ = conn.Close()
		return nil, ErrUnsafe
	}
	return conn, nil
}
