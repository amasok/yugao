//go:build unix

package webui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The socket of the cross-repo web (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 2 章).

// sockEnv is an environment whose SocketDirs are under a short folder of the test's own
// (a socket's path is at most 103 bytes: the system's temporary folder is too deep on
// macOS): with $XDG_RUNTIME_DIR when rt.
type sockEnv struct {
	base  string
	rtEnv env.Env // with XDG_RUNTIME_DIR
	stEnv env.Env // without
	dirs  []string
}

func newSockEnv(t *testing.T) *sockEnv {
	t.Helper()
	base, err := os.MkdirTemp("/tmp", "yw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(base) })
	rt, st, home := filepath.Join(base, "rt"), filepath.Join(base, "st"), filepath.Join(base, "h")
	for _, d := range []string{rt, filepath.Join(rt, "yugao"), st, filepath.Join(st, "yugao"), filepath.Join(st, "yugao", "run"), home} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	se := &sockEnv{base: base,
		rtEnv: env.Map(map[string]string{"HOME": home, "XDG_RUNTIME_DIR": rt, "XDG_STATE_HOME": st}),
		stEnv: env.Map(map[string]string{"HOME": home, "XDG_STATE_HOME": st})}
	se.dirs = SocketDirs(se.rtEnv)
	if len(se.dirs) != 2 || len(SocketDirs(se.stEnv)) != 1 {
		t.Fatalf("dirs %q", se.dirs)
	}
	return se
}

// mark gives a server the mark of se's folders, which its openers send.
func (se *sockEnv) mark(opt *Options) { opt.HomeMark = HomeMark(se.rtEnv) }

// raw is the request req with the mark of se's folders put in its JSON object, so that it is
// not refused for lacking it; a line with no object, or one without a version, is as it is.
func (se *sockEnv) raw(req string) string {
	end := strings.LastIndex(req, "}")
	if end < 0 || !strings.Contains(req, `"v"`) {
		return req
	}
	return req[:end] + `,"home":"` + HomeMark(se.rtEnv) + `"` + req[end:]
}

// opened is the URLs the web's process opened (no real browser).
type opened struct {
	mu   sync.Mutex
	urls []string
	err  error
}

func (o *opened) open(u string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.urls = append(o.urls, u)
	return o.err
}

func (o *opened) list() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string(nil), o.urls...)
}

// syncBuffer is a log the server writes from its goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func serveSockets(t *testing.T, c *crossFixture, dirs []string) *Sockets {
	t.Helper()
	ss, err := ServeSockets(context.Background(), dirs, c.srv)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ss.Close)
	return ss
}

// A web with XDG_RUNTIME_DIR listens in both folders; an opener without it finds the
// web; the URL is the running web's port and path, with a token used once.
func TestSocketURLFromAnotherEnvironment(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	ss := serveSockets(t, c, se.dirs)
	if len(ss.Paths()) != 2 {
		t.Fatalf("paths %q", ss.Paths())
	}
	for _, p := range ss.Paths() {
		fi, err := os.Lstat(p)
		if err != nil || fi.Mode().Type() != fs.ModeSocket || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v", p, fi.Mode(), err)
		}
		di, _ := os.Lstat(filepath.Dir(p))
		if di.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v", filepath.Dir(p), di.Mode())
		}
	}
	u, err := RequestURL(context.Background(), se.stEnv, tokenTestPath)
	if err != nil {
		t.Fatal(err)
	}
	pu, err := url.Parse(u)
	if err != nil || pu.Host != "localhost:"+itoa(c.srv.Port()) || pu.EscapedPath() != tokenTestPath || !strings.HasPrefix(pu.RawQuery, "t=") {
		t.Fatalf("url %s", u)
	}
	if code, _, _ := getStatus(t, freshClient(t), c.srv, tokenTestPath+"?"+pu.RawQuery); code != 200 {
		t.Errorf("first use = %d", code)
	}
	if code, _, _ := getStatus(t, freshClient(t), c.srv, tokenTestPath+"?"+pu.RawQuery); code != 403 {
		t.Errorf("second use = %d", code)
	}
	// "/" too.
	if u, err := RequestURL(context.Background(), se.rtEnv, "/"); err != nil || !strings.Contains(u, "/?t=") {
		t.Errorf("/ = %s %v", u, err)
	}
}

// open has the web's process open the URL: the opener gets no URL.
func TestSocketOpenByTheWeb(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	o := &opened{}
	c := newCross(t, se.mark, func(opt *Options) { opt.OpenURL = o.open })
	serveSockets(t, c, se.dirs)
	if err := RequestOpen(context.Background(), se.rtEnv, tokenTestPath); err != nil {
		t.Fatal(err)
	}
	got := o.list()
	if len(got) != 1 || !strings.HasPrefix(got[0], c.srv.Origin()+tokenTestPath+"?t=") {
		t.Fatalf("opened %q", got)
	}
	o.err = errors.New("no display")
	if err := RequestOpen(context.Background(), se.rtEnv, tokenTestPath); ErrorCode(err) != CodeNoBrowser {
		t.Errorf("no browser: %v", err)
	}
	se2 := newSockEnv(t)
	c2 := newCross(t, se2.mark) // no OpenURL
	serveSockets(t, c2, se2.dirs)
	if err := RequestOpen(context.Background(), se2.rtEnv, tokenTestPath); ErrorCode(err) != CodeNoBrowser {
		t.Errorf("no opener: %v", err)
	}
}

// The path is checked, the section opened and the change looked for.
func TestSocketRefusals(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	c.src.list.Sections = append(c.src.list.Sections, SectionIn{Scope: "acme/held", Status: readmodel.CrossOK, Approvals: 1},
		SectionIn{Scope: "acme/old", Status: readmodel.CrossOlder})
	c.src.openErr["acme/held"] = &app.StoreStateError{Status: readmodel.WebHeld, Reason: termsafe.TextOf("ほかの yugao web")}
	serveSockets(t, c, se.dirs)
	for path, want := range map[string]string{
		"/c/acme/api/" + crossChange:                       CodeBadPath,
		"/c/acme%2Fapi/" + crossChange + "?x":              CodeBadPath,
		"/api/screens":                                     CodeBadPath,
		"/c/acme%2Fother/" + crossChange:                   CodeNotRegistered,
		"/c/acme%2Fapi/chg_01HYYYYYYYYYYYYYYYYYYYYYYY":     CodeNoChange,
		"/c/acme%2Fheld/" + crossChange:                    readmodel.WebHeld,
		"/c/acme%2Fold/" + crossChange:                     readmodel.CrossOlder,
		"/c/acme%2Fapi%2F..%2Fx/" + crossChange:            CodeBadPath,
		"/c/acme%2Fapi/" + crossChange + "/../../etc/x":    CodeBadPath,
		"/c/acme%2Fapi/" + crossChange + "#" + crossChange: CodeBadPath,
	} {
		_, err := RequestURL(context.Background(), se.rtEnv, path)
		var sock *SocketError
		if !errors.As(err, &sock) || sock.Code != want || strings.Contains(sock.Message, "/") {
			t.Errorf("%s: %v, want %s", path, err, want)
		}
	}
}

// At most 10 requests a minute, whoever asks: the 11th is busy, and a minute later it
// takes requests again.
func TestSocketRate(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	serveSockets(t, c, se.dirs)
	for i := range socketCallsPerMinute {
		if _, err := RequestURL(context.Background(), se.rtEnv, "/"); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if _, err := RequestURL(context.Background(), se.rtEnv, "/"); ErrorCode(err) != CodeBusy {
		t.Fatalf("11th: %v", err)
	}
	c.now.add(61e9)
	if _, err := RequestURL(context.Background(), se.rtEnv, "/"); err != nil {
		t.Errorf("a minute later: %v", err)
	}
}

// A peer of another uid is closed before anything is read.
func TestSocketRefusesAnotherUID(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark, func(o *Options) {
		o.peerUID = func(*net.UnixConn) (int, error) { return os.Getuid() + 1, nil }
	})
	ss := serveSockets(t, c, se.dirs)
	conn, err := net.Dial("unix", ss.Paths()[0])
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, _ = conn.Write([]byte(se.raw(`{"v":1,"op":"url","path":"/"}`) + "\n"))
	if line, err := bufio.NewReader(conn).ReadString('\n'); err == nil || line != "" {
		t.Errorf("answered %q", line)
	}
	if _, err := RequestURL(context.Background(), se.rtEnv, "/"); err == nil {
		t.Error("RequestURL got an answer")
	}
	if len(c.srv.gate.order) != 0 {
		t.Error("a token was made")
	}
}

// A request of another form, or too long, is refused.
func TestSocketRequestForm(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	ss := serveSockets(t, c, se.dirs)
	for _, req := range []string{
		`{"v":2,"op":"url","path":"/"}`, `{"v":1,"op":"approve","path":"/"}`, `{"v":1,"op":"url","path":"/","x":1}`,
		`not json`, `{"v":1,"op":"url","path":"/` + strings.Repeat("a", 2000) + `"}`,
	} {
		conn, err := net.Dial("unix", ss.Paths()[0])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = conn.Write([]byte(se.raw(req) + "\n"))
		line, _ := bufio.NewReader(conn).ReadString('\n')
		conn.Close()
		var a socketAnswer
		if err := json.Unmarshal([]byte(line), &a); err != nil || a.Error == "" || a.URL != "" {
			t.Errorf("%.40s: %q", req, line)
		}
	}
}

// At most maxSocketConns connections are served at once: one more, while they say
// nothing, is closed at once (not after the read's wait).
func TestSocketConnectionsBounded(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	ss := serveSockets(t, c, se.dirs[:1])
	var held []net.Conn
	t.Cleanup(func() {
		for _, h := range held {
			h.Close()
		}
	})
	for range 4 { // design-open.md 2.3: 4 at once
		h, err := net.Dial("unix", ss.Paths()[0])
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, h)
	}
	// Connections are accepted, and take their places, in the order they were made.
	extra, err := net.Dial("unix", ss.Paths()[0])
	if err != nil {
		t.Fatal(err)
	}
	defer extra.Close()
	start := time.Now()
	_ = extra.SetReadDeadline(time.Now().Add(socketReadWait + time.Second))
	_, _ = extra.Write([]byte(se.raw(`{"v":1,"op":"url","path":"/"}`) + "\n"))
	line, _ := bufio.NewReader(extra).ReadString('\n')
	if line != "" || time.Since(start) > socketReadWait/2 {
		t.Errorf("one past the bound was served: %q after %v", line, time.Since(start))
	}
}

// The folder must be the user's own 0700 one, not a link: the server makes no socket in
// one that is not, and the opener does not use it.
func TestSocketFolderChecks(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	open := filepath.Join(se.base, "open")
	if err := os.Mkdir(open, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(se.base, "link")
	if err := os.Symlink(se.dirs[0], link); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{open, link, filepath.Join(se.base, "none")} {
		if _, err := ServeSockets(context.Background(), []string{d}, c.srv); err == nil {
			t.Errorf("%s: served", d)
		}
	}
	// The opener: the runtime folder made 0755 (with a socket of another server in it).
	ss := serveSockets(t, c, se.dirs[:1])
	if err := os.Chmod(se.dirs[0], 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := RequestURL(context.Background(), se.rtEnv, "/"); ErrorCode(err) != CodeUnsafeSocket {
		t.Errorf("0755: %v", err)
	}
	_ = os.Chmod(se.dirs[0], 0o700)
	ss.Close()
	if _, err := os.Lstat(ss.Paths()[0]); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("socket left after Close: %v", err)
	}
	if _, err := RequestURL(context.Background(), se.rtEnv, "/"); ErrorCode(err) != CodeNotRunning {
		t.Errorf("after Close: %v", err)
	}
}

// A socket left by a killed web (it refuses connections) is made again; a live one and
// another file are not removed.
func TestSocketStaleAndLive(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	p := filepath.Join(se.dirs[0], SocketFile)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: p, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	// Live: not removed.
	var log syncBuffer
	c := newCross(t, se.mark, func(o *Options) { o.Log = &log })
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("log:\n%s", log.String())
		}
	})
	if _, err := ServeSockets(context.Background(), se.dirs[:1], c.srv); err == nil {
		t.Fatal("served over a live socket")
	}
	if _, err := os.Lstat(p); err != nil {
		t.Fatalf("the live socket was removed: %v", err)
	}
	// Killed: the file stays, nothing answers.
	ln.Close()
	deadSocket(t, p)
	ss := serveSockets(t, c, se.dirs[:1])
	if _, err := RequestURL(context.Background(), se.rtEnv, "/"); err != nil {
		t.Errorf("after the stale one: %v", err)
	}
	ss.Close()
	// Another file: not removed.
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ServeSockets(context.Background(), se.dirs[:1], c.srv); err == nil {
		t.Error("served over a file")
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != "x" {
		t.Errorf("the file was touched: %q %v", b, err)
	}
}

// deadSocket leaves a socket of the user's own at p that nothing listens on (a killed web's).
// It is bound and never listens (#184): a listener closed here may still answer for a
// moment when another test forks (git) and the child holds its descriptor until exec.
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

// The knock on a socket left (#184): a refusal after passing errors removes it; any other
// error, or a socket put in its place, leaves it, and the error says why.
func TestRemoveStaleKnock(t *testing.T) {
	t.Parallel()
	exists := func(p string) bool { _, err := os.Lstat(p); return err == nil }
	t.Run("busy then refused", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(newSockEnv(t).dirs[0], SocketFile)
		deadSocket(t, p)
		var n int
		err := removeStaleWith(p, func(string) error {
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
		t.Parallel()
		p := filepath.Join(newSockEnv(t).dirs[0], SocketFile)
		deadSocket(t, p)
		var n int
		err := removeStaleWith(p, func(string) error { n++; return knockErr(p, syscall.ENOBUFS) })
		if !errors.Is(err, errLiveSocket) || n != staleTries || !exists(p) {
			t.Errorf("err %v, knocks %d, left %v", err, n, exists(p))
		}
		if !strings.Contains(err.Error(), syscall.ENOBUFS.Error()) {
			t.Errorf("the reason is not said: %v", err)
		}
	})
	t.Run("another error", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(newSockEnv(t).dirs[0], SocketFile)
		deadSocket(t, p)
		var n int
		err := removeStaleWith(p, func(string) error { n++; return knockErr(p, syscall.EPERM) })
		if !errors.Is(err, errLiveSocket) || n != 1 || !exists(p) {
			t.Errorf("err %v, knocks %d, left %v", err, n, exists(p))
		}
		if !strings.Contains(err.Error(), syscall.EPERM.Error()) {
			t.Errorf("the reason is not said: %v", err)
		}
	})
	t.Run("answers", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(newSockEnv(t).dirs[0], SocketFile)
		deadSocket(t, p)
		if err := removeStaleWith(p, func(string) error { return nil }); !errors.Is(err, errLiveSocket) || !exists(p) {
			t.Errorf("err %v, left %v", err, exists(p))
		}
	})
	t.Run("gone while knocking", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(newSockEnv(t).dirs[0], SocketFile)
		deadSocket(t, p)
		err := removeStaleWith(p, func(string) error {
			_ = os.Remove(p)
			return knockErr(p, syscall.ENOENT)
		})
		if err != nil {
			t.Errorf("err %v", err)
		}
	})
	t.Run("replaced while knocking", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(newSockEnv(t).dirs[0], SocketFile)
		deadSocket(t, p)
		var ln *net.UnixListener
		err := removeStaleWith(p, func(string) error {
			// Moved aside, not removed: a removed socket's inode number may be given at
			// once to the new one (Linux), and the two would be the same file by number.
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
		if !errors.Is(err, errLiveSocket) || !exists(p) {
			t.Errorf("a socket put in its place was removed: err %v, left %v", err, exists(p))
		}
	})
}

// A path longer than a socket's address makes no socket there.
func TestSocketPathTooLong(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	long := filepath.Join(se.base, strings.Repeat("d", 100))
	if err := os.Mkdir(long, 0o700); err != nil {
		t.Fatal(err)
	}
	c := newCross(t, se.mark)
	_, err := ServeSockets(context.Background(), []string{long}, c.srv)
	if ErrorCode(err) != CodeSocketTooLong {
		t.Errorf("err %v", err)
	}
	// The opener with no folder short enough says so at once (not "not running").
	e := env.Map(map[string]string{"HOME": se.base, "XDG_RUNTIME_DIR": long, "XDG_STATE_HOME": long})
	if _, err := RequestURL(context.Background(), e, "/"); ErrorCode(err) != CodeSocketTooLong {
		t.Errorf("opener: %v", err)
	}
}

// The server's stop removes its sockets.
func TestSocketRemovedOnStop(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	ss := serveSockets(t, c, se.dirs)
	c.srv.Close()
	ss.Close()
	for _, p := range ss.Paths() {
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s left: %v", p, err)
		}
	}
}

// A server made without the mark serves no socket: every opener would be taken otherwise
// (#340).
func TestSocketsNeedHomeMark(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t)
	if ss, err := ServeSockets(context.Background(), se.dirs, c.srv); !errors.Is(err, errNoHomeMark) || ss != nil {
		t.Errorf("served without a mark: %v, %v", ss, err)
	}
	for _, d := range se.dirs {
		if _, err := os.Lstat(filepath.Join(d, SocketFile)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: a socket was made: %v", d, err)
		}
	}
}

// A web started with other folders of the tool's own files (another XDG_CONFIG_HOME)
// answers only an opener of the same folders: the others are refused (other_home), with
// nothing opened and no token made.
func TestSocketOtherHomeRefused(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	o := &opened{}
	other := env.Map(map[string]string{"HOME": filepath.Join(se.base, "h"), "XDG_RUNTIME_DIR": filepath.Join(se.base, "rt"),
		"XDG_STATE_HOME": filepath.Join(se.base, "st"), "XDG_CONFIG_HOME": filepath.Join(se.base, "cfg")})
	if HomeMark(other) == HomeMark(se.rtEnv) || HomeMark(se.stEnv) != HomeMark(se.rtEnv) {
		t.Fatal("marks")
	}
	c := newCross(t, func(opt *Options) { opt.OpenURL = o.open; opt.HomeMark = HomeMark(other) })
	ss := serveSockets(t, c, se.dirs)
	before := tokenCount(c)
	if err := RequestOpen(context.Background(), se.rtEnv, tokenTestPath); ErrorCode(err) != CodeOtherHome {
		t.Fatalf("open: %v", err)
	}
	if _, err := RequestURL(context.Background(), se.stEnv, "/"); ErrorCode(err) != CodeOtherHome ||
		!strings.Contains(err.Error(), "止め") {
		t.Fatalf("url: %v", err)
	}
	if got := o.list(); len(got) != 0 || tokenCount(c) != before {
		t.Fatalf("opened %q, tokens %d", got, tokenCount(c))
	}
	// A request without the mark (an older opener) is refused too, in its own words.
	line, _ := rawAsk(t, ss.Paths()[0], []byte(`{"v":1,"op":"url","path":"/"}`+"\n"))
	if a := answerOf(t, line); a.Error != CodeOldOpener || a.URL != "" {
		t.Fatalf("no mark: %q", line)
	}
	// The opener of the same folders is answered.
	if err := RequestOpen(context.Background(), other, tokenTestPath); err != nil {
		t.Fatal(err)
	}
	if got := o.list(); len(got) != 1 {
		t.Fatalf("opened %q", got)
	}
}
