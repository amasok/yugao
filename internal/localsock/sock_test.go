//go:build unix

package localsock

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

// deadSocket leaves a socket file at p that refuses connections (a server killed without
// removing it).
func deadSocket(t *testing.T, p string) {
	t.Helper()
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)
	if err := syscall.Bind(fd, &syscall.SockaddrUnix{Name: p}); err != nil {
		t.Fatal(err)
	}
}

// knockErr is the error a dial to the socket p returns with errno e.
func knockErr(p string, e syscall.Errno) error {
	return &net.OpError{Op: "dial", Net: "unix", Addr: &net.UnixAddr{Name: p, Net: "unix"}, Err: os.NewSyscallError("connect", e)}
}

func listen(t *testing.T, d string) (*Listener, string) {
	t.Helper()
	p := filepath.Join(d, "s.sock")
	ln, err := Listen(d, p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln, p
}

func TestListen(t *testing.T) {
	d := shortDir(t)
	_, p := listen(t, d)
	fi, err := os.Lstat(p)
	if err != nil || fi.Mode().Perm() != 0o600 || !OwnSocket(fi) {
		t.Fatalf("socket %v %v", fi, err)
	}
	// A live socket and another file are in the way; a dead socket is made again.
	if _, err := Listen(d, p); !errors.Is(err, ErrLive) {
		t.Errorf("live: %v", err)
	}
	f := filepath.Join(d, "f")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(d, f); !errors.Is(err, ErrLive) || !exists(f) {
		t.Errorf("file: %v", err)
	}
	dead := filepath.Join(d, "dead")
	deadSocket(t, dead)
	ln, err := Listen(d, dead)
	if err != nil {
		t.Fatalf("dead: %v", err)
	}
	ln.Close()
	// A folder that does not check.
	open := filepath.Join(d, "open")
	if err := os.Mkdir(open, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(open, filepath.Join(open, "s")); !errors.Is(err, ErrUnsafeDir) {
		t.Errorf("0755: %v", err)
	}
}

// The knock on a socket left (#184): a refusal after passing errors removes it; any other
// error, or a socket put in its place, leaves it, and the error says why.
func TestRemoveStaleKnock(t *testing.T) {
	t.Run("busy then refused", func(t *testing.T) {
		p := filepath.Join(shortDir(t), "s")
		deadSocket(t, p)
		var n int
		err := RemoveStaleWith(p, func(string) error {
			n++
			if n < 3 {
				return knockErr(p, syscall.EAGAIN)
			}
			return knockErr(p, syscall.ECONNREFUSED)
		})
		if err != nil || n != 3 || exists(p) {
			t.Errorf("err %v, knocks %d, left %v", err, n, exists(p))
		}
	})
	t.Run("always busy", func(t *testing.T) {
		p := filepath.Join(shortDir(t), "s")
		deadSocket(t, p)
		var n int
		err := RemoveStaleWith(p, func(string) error { n++; return knockErr(p, syscall.ENOBUFS) })
		if !errors.Is(err, ErrLive) || n != StaleTries || !exists(p) {
			t.Errorf("err %v, knocks %d, left %v", err, n, exists(p))
		}
		if !strings.Contains(err.Error(), syscall.ENOBUFS.Error()) {
			t.Errorf("the reason is not said: %v", err)
		}
	})
	t.Run("another error", func(t *testing.T) {
		p := filepath.Join(shortDir(t), "s")
		deadSocket(t, p)
		var n int
		err := RemoveStaleWith(p, func(string) error { n++; return knockErr(p, syscall.EPERM) })
		if !errors.Is(err, ErrLive) || n != 1 || !exists(p) {
			t.Errorf("err %v, knocks %d, left %v", err, n, exists(p))
		}
	})
	t.Run("answers", func(t *testing.T) {
		p := filepath.Join(shortDir(t), "s")
		deadSocket(t, p)
		if err := RemoveStaleWith(p, func(string) error { return nil }); !errors.Is(err, ErrLive) || !exists(p) {
			t.Errorf("err %v, left %v", err, exists(p))
		}
	})
	t.Run("gone while knocking", func(t *testing.T) {
		p := filepath.Join(shortDir(t), "s")
		deadSocket(t, p)
		err := RemoveStaleWith(p, func(string) error {
			_ = os.Remove(p)
			return knockErr(p, syscall.ENOENT)
		})
		if err != nil {
			t.Errorf("err %v", err)
		}
	})
	t.Run("replaced while knocking", func(t *testing.T) {
		p := filepath.Join(shortDir(t), "s")
		deadSocket(t, p)
		var ln *net.UnixListener
		err := RemoveStaleWith(p, func(string) error {
			// Moved aside, not removed: a removed socket's inode number may be given at
			// once to the new one (Linux).
			if err := os.Rename(p, p+".old"); err != nil {
				t.Fatal(err)
			}
			var err error
			ln, err = net.ListenUnix("unix", &net.UnixAddr{Name: p, Net: "unix"})
			if err != nil {
				t.Fatal(err)
			}
			return knockErr(p, syscall.ECONNREFUSED)
		})
		defer ln.Close()
		if !errors.Is(err, ErrLive) || !exists(p) {
			t.Errorf("a socket put in its place was removed: err %v, left %v", err, exists(p))
		}
	})
	t.Run("nothing there", func(t *testing.T) {
		if err := RemoveStale(filepath.Join(shortDir(t), "none")); err != nil {
			t.Errorf("err %v", err)
		}
	})
}

func TestRemoveOwn(t *testing.T) {
	d := shortDir(t)
	f := filepath.Join(d, "f")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	RemoveOwn(f)
	if !exists(f) {
		t.Error("a file that is not a socket was removed")
	}
	p := filepath.Join(d, "s")
	deadSocket(t, p)
	RemoveOwn(p)
	if exists(p) {
		t.Error("the socket is left")
	}
}

// pair is a connection served by ln and the caller's end of it.
func pair(t *testing.T, ln *Listener, p string) (server, client *net.UnixConn) {
	t.Helper()
	c, err := net.Dial("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ln.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close(); s.Close() })
	return s, c.(*net.UnixConn)
}

func TestReadLine(t *testing.T) {
	ln, p := listen(t, shortDir(t))
	me := func(*net.UnixConn) (int, error) { return os.Getuid(), nil }
	t.Run("one line", func(t *testing.T) {
		s, c := pair(t, ln, p)
		_, _ = c.Write([]byte(`{"v":1}` + "\n"))
		line, err := ReadLine(s, 1024, time.Second, nil)
		if err != nil || string(line) != `{"v":1}` {
			t.Errorf("%q %v", line, err)
		}
	})
	t.Run("another uid", func(t *testing.T) {
		// Nothing is written: the uid is checked before anything is read, so the refusal
		// comes at once, not after the wait.
		s, _ := pair(t, ln, p)
		other := func(*net.UnixConn) (int, error) { return os.Getuid() + 1, nil }
		start := time.Now()
		if _, err := ReadLine(s, 1024, 3*time.Second, other); !errors.Is(err, ErrOtherUser) || time.Since(start) > time.Second {
			t.Errorf("other uid: %v after %v", err, time.Since(start))
		}
		unread := func(*net.UnixConn) (int, error) { return os.Getuid(), errors.New("no") }
		if _, err := ReadLine(s, 1024, time.Second, unread); !errors.Is(err, ErrOtherUser) {
			t.Errorf("uid unread: %v", err)
		}
	})
	t.Run("the edge of the size", func(t *testing.T) {
		s, c := pair(t, ln, p)
		_, _ = c.Write([]byte(strings.Repeat("a", 1023) + "\n"))
		if line, err := ReadLine(s, 1024, time.Second, me); err != nil || len(line) != 1023 {
			t.Errorf("1024 bytes: %d %v", len(line), err)
		}
	})
	t.Run("over 1 KiB", func(t *testing.T) {
		s, c := pair(t, ln, p)
		go func() { _, _ = c.Write([]byte(strings.Repeat("a", 1024) + "\n")) }()
		if _, err := ReadLine(s, 1024, time.Second, me); !errors.Is(err, ErrBadLine) {
			t.Errorf("1025 bytes: %v", err)
		}
	})
	t.Run("no newline", func(t *testing.T) {
		s, c := pair(t, ln, p)
		_, _ = c.Write([]byte(`{"v":1}`))
		_ = c.CloseWrite()
		if _, err := ReadLine(s, 1024, time.Second, me); !errors.Is(err, ErrBadLine) {
			t.Errorf("no newline: %v", err)
		}
	})
	t.Run("too slow", func(t *testing.T) {
		s, c := pair(t, ln, p)
		_, _ = c.Write([]byte(`{"v":`))
		start := time.Now()
		_, err := ReadLine(s, 1024, 200*time.Millisecond, me)
		if !errors.Is(err, ErrBadLine) || time.Since(start) > 2*time.Second {
			t.Errorf("slow: %v after %v", err, time.Since(start))
		}
	})
}

func TestServeBoundsAndClose(t *testing.T) {
	d := shortDir(t)
	ln, p := listen(t, d)
	release := make(chan struct{})
	var mu sync.Mutex
	var served int
	ss := Serve(context.Background(), []*Listener{ln}, 2, func(c *net.UnixConn) {
		defer c.Close()
		mu.Lock()
		served++
		mu.Unlock()
		<-release
	})
	var conns []net.Conn
	for range 2 {
		c, err := net.Dial("unix", p)
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
	}
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return served == 2 })
	// A third is closed at once.
	c3, err := net.Dial("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	_ = c3.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := c3.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("the third connection is not closed: %v", err)
	}
	close(release)
	for _, c := range conns {
		c.Close()
	}
	ss.Close()
	ss.Close()
	if exists(p) {
		t.Error("the socket is left after Close")
	}
}

// Closing removes the socket only while it is the one Listen made: a file or another
// socket put at the path (the socket removed meanwhile) stays (design.md 2.2, 8 章).
func TestListenerCloseKeepsWhatIsPutInItsPlace(t *testing.T) {
	t.Run("a file", func(t *testing.T) {
		ln, p := listen(t, shortDir(t))
		if !ln.Same() || ln.Path() != p {
			t.Fatalf("same %v, path %q", ln.Same(), ln.Path())
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if ln.Same() {
			t.Error("a file is taken as the same socket")
		}
		ss := Serve(context.Background(), []*Listener{ln}, 1, func(c *net.UnixConn) { c.Close() })
		ss.Close()
		if !exists(p) {
			t.Error("the file put in the socket's place was removed")
		}
	})
	t.Run("another socket", func(t *testing.T) {
		ln, p := listen(t, shortDir(t))
		// Moved aside, not removed: a removed socket's inode number may be given at once to
		// the new one (Linux).
		if err := os.Rename(p, p+".old"); err != nil {
			t.Fatal(err)
		}
		other, err := net.ListenUnix("unix", &net.UnixAddr{Name: p, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		other.SetUnlinkOnClose(false)
		defer other.Close()
		_ = ln.Close()
		if !exists(p) {
			t.Error("another server's socket was removed")
		}
	})
	t.Run("its own", func(t *testing.T) {
		ln, p := listen(t, shortDir(t))
		_ = ln.Close()
		if exists(p) {
			t.Error("its own socket is left")
		}
	})
}

// A socket's path must be right in the folder checked: a path elsewhere is refused before
// anything is made or dialed.
func TestPathOutsideTheFolder(t *testing.T) {
	base := shortDir(t)
	good := filepath.Join(base, "g")
	if err := os.Mkdir(good, 0o700); err != nil {
		t.Fatal(err)
	}
	_, p := listen(t, good)
	open := filepath.Join(base, "o")
	if err := os.Mkdir(open, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o777); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{filepath.Join(open, "s"), filepath.Join(good, "sub", "s"), filepath.Join(good, "..", "o", "s")} {
		if _, err := Listen(good, q); !errors.Is(err, ErrUnsafeDir) || exists(q) {
			t.Errorf("listen %s: %v", q, err)
		}
	}
	// The socket in good, dialed with another folder given.
	if _, err := Dial(context.Background(), open, p, time.Second); !errors.Is(err, ErrUnsafe) {
		t.Errorf("dial outside: %v", err)
	}
}

func TestServeStopsWithContext(t *testing.T) {
	ln, p := listen(t, shortDir(t))
	ctx, cancel := context.WithCancel(context.Background())
	Serve(ctx, []*Listener{ln}, 1, func(c *net.UnixConn) { c.Close() })
	cancel()
	waitFor(t, func() bool { return !exists(p) })
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("not in time")
}

func TestDial(t *testing.T) {
	base := shortDir(t)
	good := filepath.Join(base, "g")
	if err := os.Mkdir(good, 0o700); err != nil {
		t.Fatal(err)
	}
	_, p := listen(t, good)
	ctx := context.Background()
	c, err := Dial(ctx, good, p, time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	c.Close()

	t.Run("a linked folder", func(t *testing.T) {
		link := filepath.Join(base, "l")
		if err := os.Symlink(good, link); err != nil {
			t.Fatal(err)
		}
		if _, err := Dial(ctx, link, filepath.Join(link, "s.sock"), time.Second); !errors.Is(err, ErrUnsafe) {
			t.Errorf("link: %v", err)
		}
	})
	t.Run("a folder of 0755", func(t *testing.T) {
		open := filepath.Join(base, "o")
		if err := os.Mkdir(open, 0o700); err != nil {
			t.Fatal(err)
		}
		_, q := listen(t, open)
		if err := os.Chmod(open, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := Dial(ctx, open, q, time.Second); !errors.Is(err, ErrUnsafe) {
			t.Errorf("0755: %v", err)
		}
	})
	t.Run("not a socket", func(t *testing.T) {
		f := filepath.Join(good, "f")
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Dial(ctx, good, f, time.Second); !errors.Is(err, ErrUnsafe) {
			t.Errorf("file: %v", err)
		}
		link := filepath.Join(good, "sl")
		if err := os.Symlink(p, link); err != nil {
			t.Fatal(err)
		}
		if _, err := Dial(ctx, good, link, time.Second); !errors.Is(err, ErrUnsafe) {
			t.Errorf("linked socket: %v", err)
		}
	})
	t.Run("another user's socket", func(t *testing.T) {
		// A socket of another user cannot be made without root: its peer is read as
		// another uid.
		other := func(*net.UnixConn) (int, error) { return os.Getuid() + 1, nil }
		if _, err := dial(ctx, good, p, time.Second, other); !errors.Is(err, ErrUnsafe) {
			t.Errorf("other uid: %v", err)
		}
	})
	t.Run("not there", func(t *testing.T) {
		if _, err := Dial(ctx, filepath.Join(base, "none"), filepath.Join(base, "none", "s"), time.Second); !errors.Is(err, ErrNotThere) {
			t.Errorf("no folder: %v", err)
		}
		if _, err := Dial(ctx, good, filepath.Join(good, "none"), time.Second); !errors.Is(err, ErrNotThere) {
			t.Errorf("no socket: %v", err)
		}
		dead := filepath.Join(good, "dead")
		deadSocket(t, dead)
		if _, err := Dial(ctx, good, dead, time.Second); !errors.Is(err, ErrNotThere) {
			t.Errorf("dead socket: %v", err)
		}
	})
}
