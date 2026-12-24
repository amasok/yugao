//go:build unix

package localsock

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testsupport/await"
)

func me(*net.UnixConn) (int, error) { return os.Getuid(), nil }

// --- ReadLine ---

// The peer is asked once and before any byte is read: a request from another uid is left
// unread on the connection.
func TestReadLineAttackPeerFirstAndOnce(t *testing.T) {
	ln, p := listen(t, shortDir(t))
	s, c := pair(t, ln, p)
	_, _ = c.Write([]byte("secret\n"))
	var calls int
	other := func(*net.UnixConn) (int, error) { calls++; return os.Getuid() + 1, nil }
	if _, err := ReadLine(s, 1024, time.Second, other); !errors.Is(err, ErrOtherUser) || calls != 1 {
		t.Fatalf("err %v, peer asked %d times", err, calls)
	}
	// Nothing was consumed: the bytes are still there to read.
	_ = s.SetReadDeadline(time.Now().Add(time.Second))
	b := make([]byte, 16)
	n, err := s.Read(b)
	if err != nil || string(b[:n]) != "secret\n" {
		t.Errorf("the other user's bytes were read: %q %v", b[:n], err)
	}
}

func TestReadLineAttackForms(t *testing.T) {
	ln, p := listen(t, shortDir(t))
	cases := []struct {
		name  string
		max   int
		write string
		want  string
		bad   bool
	}{
		{"empty line", 1024, "\n", "", false},
		{"crlf keeps the CR", 1024, "ab\r\n", "ab\r", false},
		{"bytes after the newline are not part of it", 1024, "ab\ncd\n", "ab", false},
		{"a lot after the newline", 1024, "ab\n" + strings.Repeat("z", 100000), "ab", false},
		{"NUL inside", 1024, "a\x00b\n", "a\x00b", false},
		{"exactly max with newline", 8, "1234567\n", "1234567", false},
		{"max bytes then newline is one over", 8, "12345678\n", "", true},
		{"max+1 bytes without newline", 8, "123456789", "", true},
		{"max bytes without newline then end", 8, "12345678", "", true},
		{"max 1: only the newline", 1, "\n", "", false},
		{"max 1: one byte and newline", 1, "a\n", "", true},
		{"newline far past max", 8, strings.Repeat("a", 5000) + "\n", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, c := pair(t, ln, p)
			go func() { _, _ = c.Write([]byte(tc.write)); _ = c.CloseWrite() }()
			line, err := ReadLine(s, tc.max, time.Second, me)
			if tc.bad {
				if !errors.Is(err, ErrBadLine) {
					t.Fatalf("want ErrBadLine, got %q %v", line, err)
				}
				return
			}
			if err != nil || string(line) != tc.want {
				t.Fatalf("got %q %v, want %q", line, err, tc.want)
			}
		})
	}
}

// The wait is for the whole line, not for each byte: a peer that sends a byte now and then
// is cut off at the wait.
func TestReadLineAttackTrickle(t *testing.T) {
	ln, p := listen(t, shortDir(t))
	s, c := pair(t, ln, p)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(40 * time.Millisecond):
				if _, err := c.Write([]byte("a")); err != nil {
					return
				}
			}
		}
	}()
	start := time.Now()
	_, err := ReadLine(s, 1024, 300*time.Millisecond, me)
	if !errors.Is(err, ErrBadLine) || time.Since(start) > 2*time.Second {
		t.Errorf("trickle: %v after %v", err, time.Since(start))
	}
}

func TestReadLineAttackClosedAndZeroWait(t *testing.T) {
	ln, p := listen(t, shortDir(t))
	t.Run("closed without a byte", func(t *testing.T) {
		s, c := pair(t, ln, p)
		c.Close()
		if _, err := ReadLine(s, 1024, time.Second, me); !errors.Is(err, ErrBadLine) {
			t.Errorf("%v", err)
		}
	})
	t.Run("a wait already over", func(t *testing.T) {
		s, c := pair(t, ln, p)
		_, _ = c.Write([]byte("x\n")) // there to be read once Write returns
		if _, err := ReadLine(s, 1024, 0, me); !errors.Is(err, ErrBadLine) {
			t.Errorf("%v", err)
		}
	})
	t.Run("the line is a copy", func(t *testing.T) {
		s, c := pair(t, ln, p)
		_, _ = c.Write([]byte("abc\n"))
		line, err := ReadLine(s, 1024, time.Second, me)
		if err != nil {
			t.Fatal(err)
		}
		line[0] = 'X'
		if string(line) != "Xbc" || cap(line) > 1024 {
			t.Errorf("%q cap %d", line, cap(line))
		}
	})
}

// --- Listen ---

func TestListenAttackUmaskDoesNotWiden(t *testing.T) {
	old := syscall.Umask(0)
	defer syscall.Umask(old)
	d := shortDir(t)
	_, p := listen(t, d)
	fi, err := os.Lstat(p)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("umask 0: %v %v", fi.Mode(), err)
	}
}

func TestListenAttackPathLength(t *testing.T) {
	d := shortDir(t)
	pad := func(n int) string { return filepath.Join(d, strings.Repeat("a", n-len(d)-1)) }
	p := pad(MaxPath)
	if !PathOK(p) || len(p) != MaxPath {
		t.Fatalf("setup: %d", len(p))
	}
	ln, err := Listen(d, p)
	if err != nil {
		t.Fatalf("a path of the most bytes: %v", err)
	}
	ln.Close()
	long := pad(MaxPath + 1)
	if PathOK(long) {
		t.Fatal("one over is ok")
	}
	// Refused by Listen itself on every system (Linux's sun_path would take it).
	if ln, err := Listen(d, long); !errors.Is(err, ErrPathLong) {
		if err == nil {
			ln.Close()
		}
		t.Errorf("a path over the limit: %v", err)
	}
	if exists(long) {
		t.Error("a file is left for the too long path")
	}
	if c, err := Dial(context.Background(), d, long, time.Second); !errors.Is(err, ErrNotThere) || !errors.Is(err, ErrPathLong) {
		if err == nil {
			c.Close()
		}
		t.Errorf("dial a path over the limit: %v", err)
	}
}

func TestListenAttackFolders(t *testing.T) {
	base := shortDir(t)
	t.Run("a link to a good folder", func(t *testing.T) {
		good := filepath.Join(base, "g")
		if err := os.Mkdir(good, 0o700); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(base, "l")
		if err := os.Symlink(good, link); err != nil {
			t.Fatal(err)
		}
		if _, err := Listen(link, filepath.Join(link, "s")); !errors.Is(err, ErrUnsafeDir) || exists(filepath.Join(good, "s")) {
			t.Errorf("link: %v", err)
		}
	})
	for _, m := range []os.FileMode{0o750, 0o770, 0o701, 0o707, 0o755} {
		t.Run(m.String(), func(t *testing.T) {
			d := filepath.Join(base, "m"+m.String())
			if err := os.Mkdir(d, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(d, m); err != nil {
				t.Fatal(err)
			}
			if _, err := Listen(d, filepath.Join(d, "s")); !errors.Is(err, ErrUnsafeDir) || exists(filepath.Join(d, "s")) {
				t.Errorf("%v: %v", m, err)
			}
		})
	}
	t.Run("a file for a folder", func(t *testing.T) {
		f := filepath.Join(base, "file")
		if err := os.WriteFile(f, nil, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := Listen(f, filepath.Join(f, "s")); !errors.Is(err, ErrUnsafeDir) {
			t.Errorf("%v", err)
		}
	})
	t.Run("no folder", func(t *testing.T) {
		d := filepath.Join(base, "none")
		if _, err := Listen(d, filepath.Join(d, "s")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%v", err)
		}
	})
}

// --- RemoveStale ---

// What is not the user's own socket is never removed: a link to a dead socket, a dangling
// link, a folder, a pipe, a file.
func TestRemoveStaleAttackNeverRemovesOthers(t *testing.T) {
	d := shortDir(t)
	dead := filepath.Join(d, "dead")
	deadSocket(t, dead)
	mk := map[string]func(p string){
		"link to a dead socket": func(p string) { _ = os.Symlink(dead, p) },
		"dangling link":         func(p string) { _ = os.Symlink(filepath.Join(d, "nothing"), p) },
		"folder":                func(p string) { _ = os.Mkdir(p, 0o700) },
		"pipe":                  func(p string) { _ = syscall.Mkfifo(p, 0o600) },
		"file":                  func(p string) { _ = os.WriteFile(p, []byte("x"), 0o600) },
	}
	for name, f := range mk {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(d, strings.ReplaceAll(name, " ", "_"))
			f(p)
			if _, err := os.Lstat(p); err != nil {
				t.Fatal(err)
			}
			var knocks int
			err := RemoveStaleWith(p, func(string) error { knocks++; return knockErr(p, syscall.ECONNREFUSED) })
			if !errors.Is(err, ErrLive) || knocks != 0 {
				t.Errorf("err %v, knocks %d", err, knocks)
			}
			if !exists(p) {
				t.Error("removed")
			}
			if _, err := Listen(d, p); !errors.Is(err, ErrLive) || !exists(p) {
				t.Errorf("Listen over it: %v", err)
			}
		})
	}
	if !exists(dead) {
		t.Error("the dead socket the links pointed at was removed")
	}
}

// A socket that answers is not taken, and still answers afterwards.
func TestRemoveStaleAttackLiveStaysLive(t *testing.T) {
	d := shortDir(t)
	ln, p := listen(t, d)
	for range 3 {
		if err := RemoveStale(p); !errors.Is(err, ErrLive) {
			t.Fatalf("%v", err)
		}
	}
	accepted := make(chan struct{})
	go func() {
		if c, err := ln.Accept(); err == nil {
			c.Close()
			close(accepted)
		}
	}()
	c, err := net.Dial("unix", p)
	if err != nil {
		t.Fatalf("the live socket stopped answering: %v", err)
	}
	c.Close()
	<-accepted
	if _, err := Listen(d, p); !errors.Is(err, ErrLive) {
		t.Errorf("a second listener on a live socket: %v", err)
	}
}

// A file put in the place while the knock is going is not removed.
func TestRemoveStaleAttackFileSwappedIn(t *testing.T) {
	p := filepath.Join(shortDir(t), "s")
	deadSocket(t, p)
	err := RemoveStaleWith(p, func(string) error {
		_ = os.Remove(p)
		_ = os.WriteFile(p, []byte("precious"), 0o600)
		return knockErr(p, syscall.ECONNREFUSED)
	})
	b, rerr := os.ReadFile(p)
	if !errors.Is(err, ErrLive) || rerr != nil || string(b) != "precious" {
		t.Errorf("err %v, file %q %v", err, b, rerr)
	}
}

// A link put in the place while the knock is going is not followed or removed.
func TestRemoveStaleAttackLinkSwappedIn(t *testing.T) {
	d := shortDir(t)
	p := filepath.Join(d, "s")
	other := filepath.Join(d, "other")
	deadSocket(t, p)
	deadSocket(t, other)
	err := RemoveStaleWith(p, func(string) error {
		_ = os.Remove(p)
		_ = os.Symlink(other, p)
		return knockErr(p, syscall.ECONNREFUSED)
	})
	if !errors.Is(err, ErrLive) || !exists(other) {
		t.Errorf("err %v, other left %v", err, exists(other))
	}
	if fi, lerr := os.Lstat(p); lerr != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was removed: %v", lerr)
	}
}

// A dead socket in a folder of the same name is replaced by a new server, which then
// answers (the real knock).
func TestRemoveStaleAttackDeadIsReplaced(t *testing.T) {
	d := shortDir(t)
	p := filepath.Join(d, "s")
	deadSocket(t, p)
	ln, err := Listen(d, p)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		if c, err := ln.Accept(); err == nil {
			c.Close()
		}
	}()
	c, err := Dial(context.Background(), d, p, time.Second)
	if err != nil {
		t.Fatalf("dial the replacement: %v", err)
	}
	c.Close()
}

// --- Dial ---

func TestDialAttack(t *testing.T) {
	base := shortDir(t)
	good := filepath.Join(base, "g")
	if err := os.Mkdir(good, 0o700); err != nil {
		t.Fatal(err)
	}
	ln, p := listen(t, good)
	ctx := context.Background()

	t.Run("peer cannot be read", func(t *testing.T) {
		var got *net.UnixConn
		bad := func(c *net.UnixConn) (int, error) { got = c; return -1, errors.New("no") }
		if _, err := dial(ctx, good, p, time.Second, bad); !errors.Is(err, ErrUnsafe) {
			t.Fatalf("%v", err)
		}
		// The connection was closed: the server end sees the end of it.
		s, err := ln.AcceptUnix()
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		_ = s.SetReadDeadline(time.Now().Add(time.Second))
		if _, err := s.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
			t.Errorf("the refused connection is left open: %v", err)
		}
		if got == nil {
			t.Error("peer not asked")
		}
	})
	t.Run("a file for the folder", func(t *testing.T) {
		f := filepath.Join(base, "file")
		if err := os.WriteFile(f, nil, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := Dial(ctx, f, filepath.Join(f, "s"), time.Second); !errors.Is(err, ErrUnsafe) {
			t.Errorf("%v", err)
		}
	})
	t.Run("loose folders", func(t *testing.T) {
		for _, m := range []os.FileMode{0o750, 0o770, 0o701, 0o707} {
			d := filepath.Join(base, "m"+m.String())
			if err := os.Mkdir(d, 0o700); err != nil {
				t.Fatal(err)
			}
			_, q := listen(t, d)
			if err := os.Chmod(d, m); err != nil {
				t.Fatal(err)
			}
			if _, err := Dial(ctx, d, q, time.Second); !errors.Is(err, ErrUnsafe) {
				t.Errorf("%v: %v", m, err)
			}
		}
	})
	t.Run("a folder of the right name but a link", func(t *testing.T) {
		link := filepath.Join(base, "lk")
		if err := os.Symlink(good, link); err != nil {
			t.Fatal(err)
		}
		// The socket is really there, through the link: still refused.
		if _, err := Dial(ctx, link, filepath.Join(link, "s.sock"), time.Second); !errors.Is(err, ErrUnsafe) {
			t.Errorf("%v", err)
		}
	})
	t.Run("a link to a dead socket", func(t *testing.T) {
		dead := filepath.Join(good, "dead2")
		deadSocket(t, dead)
		l := filepath.Join(good, "to-dead")
		if err := os.Symlink(dead, l); err != nil {
			t.Fatal(err)
		}
		if _, err := Dial(ctx, good, l, time.Second); !errors.Is(err, ErrUnsafe) {
			t.Errorf("%v", err)
		}
	})
	t.Run("a pipe", func(t *testing.T) {
		f := filepath.Join(good, "pipe")
		if err := syscall.Mkfifo(f, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Dial(ctx, good, f, time.Second); !errors.Is(err, ErrUnsafe) {
			t.Errorf("%v", err)
		}
	})
	t.Run("a folder in place of the socket", func(t *testing.T) {
		f := filepath.Join(good, "dir")
		if err := os.Mkdir(f, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := Dial(ctx, good, f, time.Second); !errors.Is(err, ErrUnsafe) {
			t.Errorf("%v", err)
		}
	})
	t.Run("a context already over", func(t *testing.T) {
		cctx, cancel := context.WithCancel(ctx)
		cancel()
		c, err := Dial(cctx, good, p, time.Second)
		if err == nil {
			c.Close()
			t.Fatal("dialed with a canceled context")
		}
		if !errors.Is(err, ErrNotThere) {
			t.Errorf("%v", err)
		}
	})
	t.Run("the folder is a socket's own other uid", func(t *testing.T) {
		other := func(*net.UnixConn) (int, error) { return 0 + os.Getuid() + 1, nil }
		if _, err := dial(ctx, good, p, time.Second, other); !errors.Is(err, ErrUnsafe) {
			t.Errorf("%v", err)
		}
	})
}

// --- Serve ---

// serveWith serves ln with handle and max.
func serveWith(t *testing.T, ctx context.Context, max int, handle func(*net.UnixConn), lns ...*Listener) *Sockets {
	t.Helper()
	ss := Serve(ctx, lns, max, handle)
	t.Cleanup(ss.Close)
	return ss
}

// Never more than max handlers at once, however many connect at once, and every slot comes
// back (a long run of connections one after another is all served).
func TestServeAttackPeakAndSlotsReturn(t *testing.T) {
	ln, p := listen(t, shortDir(t))
	var cur, peak, served, refused atomic.Int32
	// The places are held until all the connections past the bound were closed.
	serveWith(t, context.Background(), 3, func(c *net.UnixConn) {
		defer c.Close()
		n := cur.Add(1)
		for {
			o := peak.Load()
			if n <= o || peak.CompareAndSwap(o, n) {
				break
			}
		}
		await.Poll(func() bool { return refused.Load() >= 30-3 && peak.Load() >= 3 })
		served.Add(1)
		cur.Add(-1)
		_, _ = c.Write([]byte("s"))
	}, ln)
	var wg sync.WaitGroup
	for range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := net.Dial("unix", p)
			if err != nil {
				refused.Add(1)
				return
			}
			_ = c.SetReadDeadline(time.Now().Add(await.Max))
			if n, _ := c.Read(make([]byte, 1)); n == 0 {
				refused.Add(1)
			}
			c.Close()
		}()
	}
	wg.Wait()
	if peak.Load() != 3 {
		t.Errorf("peak %d, want the bound 3", peak.Load())
	}
	if served.Load() == 0 {
		t.Error("none served")
	}
	// Slots are given back (just after the answer): sequential connections are all served.
	await.Until(t, "a place given back", func() bool {
		c, err := net.Dial("unix", p)
		if err != nil {
			return false
		}
		defer c.Close()
		_ = c.SetReadDeadline(time.Now().Add(await.Max))
		n, _ := c.Read(make([]byte, 1))
		return n == 1
	})
	before := served.Load()
	for range 10 {
		c, err := net.Dial("unix", p)
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, _ = c.Read(make([]byte, 1)) // closed by the handler
		c.Close()
	}
	if got := served.Load() - before; got != 10 {
		t.Errorf("sequential: %d of 10 served", got)
	}
}

// The bound is for all the listeners together.
func TestServeAttackBoundIsShared(t *testing.T) {
	d1, d2 := shortDir(t), shortDir(t)
	ln1, p1 := listen(t, d1)
	ln2, p2 := listen(t, d2)
	release := make(chan struct{})
	var in atomic.Int32
	serveWith(t, context.Background(), 1, func(c *net.UnixConn) {
		defer c.Close()
		in.Add(1)
		<-release
	}, ln1, ln2)
	defer close(release)
	c1, err := net.Dial("unix", p1)
	if err != nil {
		t.Fatal(err)
	}
	defer c1.Close()
	await.Until(t, "a connection being handled", func() bool { return in.Load() == 1 })
	c2, err := net.Dial("unix", p2)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	_ = c2.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := c2.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("the other listener's connection was not closed: %v", err)
	}
	if in.Load() != 1 {
		t.Errorf("handled %d", in.Load())
	}
}

// Close removes the sockets and stops new connections at once, then waits for the handlers
// still answering.
func TestServeAttackCloseWaitsForHandlers(t *testing.T) {
	ln, p := listen(t, shortDir(t))
	release := make(chan struct{})
	var in atomic.Int32
	ss := Serve(context.Background(), []*Listener{ln}, 2, func(c *net.UnixConn) {
		defer c.Close()
		in.Add(1)
		<-release
	})
	c, err := net.Dial("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	await.Until(t, "a connection being handled", func() bool { return in.Load() == 1 })
	closed := make(chan struct{})
	go func() { ss.Close(); close(closed) }()
	await.Until(t, "the socket's removal", func() bool { return !exists(p) })
	await.Until(t, "Close waits for the handler", func() bool {
		select {
		case <-closed:
			t.Fatal("Close returned while a handler was running")
			return true
		default:
			return await.Blocked("sync.(*WaitGroup).Wait(", "localsock.(*Sockets).Close(", "localsock.TestServeAttackCloseWaitsForHandlers")
		}
	})
	if c2, err := net.Dial("unix", p); err == nil {
		c2.Close()
		t.Error("a new connection was accepted while closing")
	}
	close(release)
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not return after the handler ended")
	}
}

func TestServeAttackCloseManyTimesAtOnce(t *testing.T) {
	ln, p := listen(t, shortDir(t))
	ss := Serve(context.Background(), []*Listener{ln}, 2, func(c *net.UnixConn) { c.Close() })
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); ss.Close() }()
	}
	wg.Wait()
	ss.Close()
	if exists(p) {
		t.Error("the socket is left")
	}
}

// Close keeps a file that is not the user's own socket: it is not the server's to remove.
func TestServeAttackCloseKeepsFileInThePlace(t *testing.T) {
	d := shortDir(t)
	ln, p := listen(t, d)
	ss := Serve(context.Background(), []*Listener{ln}, 2, func(c *net.UnixConn) { c.Close() })
	// The listener's own close unlinks p; a file put there afterwards (a race the lock is
	// for) must stay when Close looks again, so close the listener first as Close does.
	_ = ln.Close()
	if err := os.WriteFile(p, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	ss.Close()
	if b, err := os.ReadFile(p); err != nil || string(b) != "keep" {
		t.Errorf("the file was removed: %q %v", b, err)
	}
}

func TestServeAttackContextStops(t *testing.T) {
	t.Run("during a handler", func(t *testing.T) {
		ln, p := listen(t, shortDir(t))
		ctx, cancel := context.WithCancel(context.Background())
		release := make(chan struct{})
		var in atomic.Int32
		ss := Serve(ctx, []*Listener{ln}, 2, func(c *net.UnixConn) {
			defer c.Close()
			in.Add(1)
			<-release
		})
		c, err := net.Dial("unix", p)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		await.Until(t, "a connection being handled", func() bool { return in.Load() == 1 })
		cancel()
		await.Until(t, "the socket's removal", func() bool { return !exists(p) })
		close(release)
		ss.Close() // returns: the handler is done
	})
	t.Run("already over", func(t *testing.T) {
		ln, p := listen(t, shortDir(t))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		Serve(ctx, []*Listener{ln}, 1, func(c *net.UnixConn) { c.Close() })
		await.Until(t, "the socket's removal", func() bool { return !exists(p) })
	})
	t.Run("Close then the context", func(t *testing.T) {
		ln, p := listen(t, shortDir(t))
		ctx, cancel := context.WithCancel(context.Background())
		ss := Serve(ctx, []*Listener{ln}, 1, func(c *net.UnixConn) { c.Close() })
		ss.Close()
		cancel()
		ss.Close()
		if exists(p) {
			t.Error("left")
		}
	})
	t.Run("no listeners", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		ss := Serve(ctx, nil, 1, func(c *net.UnixConn) { c.Close() })
		cancel()
		ss.Close()
	})
}
