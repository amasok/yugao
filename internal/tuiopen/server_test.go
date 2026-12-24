//go:build linux || darwin

package tuiopen

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/localsock"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// sockDir is a short private folder for the sockets (a socket's path is at most 103 bytes).
func sockDir(t *testing.T) string {
	t.Helper()
	// /tmp when there is one: $TMPDIR may be too long for a named socket's path.
	base := ""
	if fi, err := os.Stat("/tmp"); err == nil && fi.IsDir() {
		base = "/tmp"
	}
	d, err := os.MkdirTemp(base, "yt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return filepath.Join(d, "tui")
}

// fakeDesk is the TUI's side: it answers state (or refusal) and records what it got.
type fakeDesk struct {
	mu      sync.Mutex
	state   string
	why     string
	refusal string
	hold    func() // Deliver answers once it returns (nil: at once)
	got     []string
	inside  bool
	scope   string
	last    time.Time
	remade  int
	gaveUp  int
	tops    []string
	doing   string
	quit    func(until time.Time) (bool, string) // nil: stays, with no word
	untils  []time.Time
}

func (d *fakeDesk) Quit(until time.Time) (bool, string) {
	d.mu.Lock()
	d.untils = append(d.untils, until)
	quit := d.quit
	d.mu.Unlock()
	if quit == nil {
		return false, ""
	}
	return quit(until)
}

func (d *fakeDesk) Activity() string { d.mu.Lock(); defer d.mu.Unlock(); return d.doing }

func (d *fakeDesk) Where() []string { d.mu.Lock(); defer d.mu.Unlock(); return d.tops }

func (d *fakeDesk) Deliver(p Place, from string, at time.Time) (string, string, string) {
	d.mu.Lock()
	target := p.Target
	if p.Approvals {
		target = "approvals:" + p.ApprovalsLane
	}
	if p.Tab != "" {
		target += " tab:" + p.Tab
	}
	d.got = append(d.got, from+" "+target)
	state, why, ref, hold := d.state, d.why, d.refusal, d.hold
	d.mu.Unlock()
	if hold != nil {
		hold()
	}
	if state == "" && ref == "" {
		state = StateOpened
	}
	return state, why, ref
}

func (d *fakeDesk) Info() (bool, string, time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.inside, d.scope, d.last
}

func (d *fakeDesk) Remade(string) { d.mu.Lock(); d.remade++; d.mu.Unlock() }
func (d *fakeDesk) GaveUp(string) { d.mu.Lock(); d.gaveUp++; d.mu.Unlock() }

func (d *fakeDesk) counts() (int, int, int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.got), d.remade, d.gaveUp
}

const testHome = "0123456789abcdef0123456789abcdef"

func self(name string) Self {
	return Self{PID: os.Getpid(), PPID: os.Getppid(), Lane: name, Accepts: true, Home: testHome,
		Folder: "/tmp/work", Started: time.Now().Add(-time.Minute)}
}

func startServer(t *testing.T, dir string, s Self, d Desk, tm timing) *Server {
	t.Helper()
	srv, err := serve(context.Background(), dir, s, d, tm)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	return srv
}

// raw sends line (a newline added when nl) and reads the one line answered ("" none).
func raw(t *testing.T, path, line string, nl bool) string {
	t.Helper()
	c, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if nl {
		line += "\n"
	}
	if _, err := c.Write([]byte(line)); err != nil {
		// A server that refuses at once (another user) may close before the line is
		// written: that is no answer, as a close after it is.
		if errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET) {
			return ""
		}
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	got, _ := bufio.NewReader(c).ReadString('\n')
	return strings.TrimSuffix(got, "\n")
}

func openLine(from, target string) string {
	b, _ := json.Marshal(request{V: 1, Op: "open", Home: testHome, From: from, Target: target})
	return string(b)
}

const infoLine = `{"v":1,"op":"info","home":"` + testHome + `"}`

// The checks of design.md 3.1, each refusal a short mark that holds nothing received.
func TestServerRefusals(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	d := &fakeDesk{}
	srv := startServer(t, dir, self(""), d, defaultTiming)
	cases := map[string]string{
		`{"v":1,"op":"info","home":"` + testHome + `","x":1}`:            `{"error":"bad request"}`,
		`{"v":2,"op":"info","home":"` + testHome + `"}`:                  `{"error":"bad request"}`,
		`{"v":1,"op":"close","home":"` + testHome + `"}`:                 `{"error":"bad request"}`,
		`{"v":1,"op":"open","home":"` + testHome + `","target":"a/b#1"}`: `{"error":"bad request"}`,
		openLine("agent", "a/b#1"):                                       `{"error":"bad request"}`,
		openLine("mcp:", "a/b#1"):                                        `{"error":"bad request"}`,
		openLine("mcp:a b", "a/b#1"):                                     `{"error":"bad request"}`,
		`{"v":1,"op":"info","home":"other"}`:                             `{"error":"other home"}`,
		openLine("cli", "a/b:"+strings.Repeat("x", 300)):                 `{"error":"bad target"}`,
		openLine("cli", "add-limiter"):                                   `{"error":"bad target"}`,
		`{"v":1,"op":"info","home":"` + testHome + `"} {}`:               `{"error":"bad request"}`,
		strings.Repeat(" ", maxRequest) + infoLine:                       `{"error":"bad request"}`,
		`{"v":1,"op":"info","home":"<b>&` + testHome + `"}`:              `{"error":"other home"}`,
	}
	for line, want := range cases {
		if got := raw(t, srv.path, line, true); got != want {
			t.Errorf("%.60q = %s, want %s", line, got, want)
		}
	}
	if n, _, _ := d.counts(); n != 0 {
		t.Errorf("the desk got %d", n)
	}
	if got := raw(t, srv.path, openLine("cli", "acme/api#42"), true); got != `{"state":"opened"}` {
		t.Errorf("open = %s", got)
	}
}

// A line with no newline in 2 seconds is refused.
func TestServerSlowLine(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	srv := startServer(t, dir, self(""), &fakeDesk{}, defaultTiming)
	if got := raw(t, srv.path, infoLine, false); got != `{"error":"bad request"}` {
		t.Errorf("= %s", got)
	}
}

// info answers what the TUI is (design.md 3.2), its last use the start's when none.
func TestServerInfo(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	s := self("")
	srv := startServer(t, dir, s, &fakeDesk{inside: true, scope: "acme/api"}, defaultTiming)
	var a answer
	if err := json.Unmarshal([]byte(raw(t, srv.path, infoLine, true)), &a); err != nil || a.Info == nil {
		t.Fatalf("%+v %v", a, err)
	}
	in := a.Info
	if in.PID != s.PID || in.PPID != s.PPID || !in.Inside || in.Scope != "acme/api" || !in.Accepts || in.Home != testHome ||
		in.LastInputAt != in.StartedAt || in.Folder != "/tmp/work" {
		t.Errorf("info = %+v", in)
	}
	if fi, err := os.Lstat(srv.path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("socket mode: %v %v", fi, err)
	}
	if fi, err := os.Lstat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("folder mode: %v %v", fi, err)
	}
}

// [ui] remote_open = false: open is off, info says it takes none.
func TestServerOff(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	s := self("")
	s.Accepts = false
	srv := startServer(t, dir, s, &fakeDesk{}, defaultTiming)
	if got := raw(t, srv.path, openLine("cli", "acme/api#1"), true); got != `{"error":"off"}` {
		t.Errorf("open = %s", got)
	}
	if got := raw(t, srv.path, infoLine, true); !strings.Contains(got, `"accepts":false`) {
		t.Errorf("info = %s", got)
	}
}

// open is counted per kind of from, 10 a minute; info is not counted.
func TestServerRate(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	srv := startServer(t, dir, self(""), &fakeDesk{}, defaultTiming)
	for range openRate {
		raw(t, srv.path, infoLine, true)
		if got := raw(t, srv.path, openLine("cli", "acme/api#1"), true); got != `{"state":"opened"}` {
			t.Fatalf("open = %s", got)
		}
	}
	if got := raw(t, srv.path, openLine("cli", "acme/api#1"), true); got != `{"error":"too many"}` {
		t.Errorf("11th = %s", got)
	}
	if got := raw(t, srv.path, openLine("mcp:claude", "acme/api#1"), true); got != `{"state":"opened"}` {
		t.Errorf("mcp = %s", got)
	}
	if got := raw(t, srv.path, infoLine, true); !strings.HasPrefix(got, `{"info"`) {
		t.Errorf("info = %s", got)
	}
}

// Four connections are answered at once; a fifth is closed at once.
func TestServerFifthConnection(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	release := make(chan struct{})
	d := &fakeDesk{hold: func() { <-release }}
	srv := startServer(t, dir, self(""), d, defaultTiming)
	var held []net.Conn
	defer func() {
		close(release)
		for _, c := range held {
			_ = c.SetReadDeadline(time.Now().Add(await.Max))
			if got, err := bufio.NewReader(c).ReadString('\n'); got != `{"state":"opened"}`+"\n" {
				t.Errorf("one of the four = %q, %v", got, err)
			}
			c.Close()
		}
	}()
	for range maxConns {
		c, err := net.Dial("unix", srv.path)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
		if _, err := c.Write([]byte(openLine("cli", "acme/api#1") + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	await.Until(t, "four being answered", func() bool { n, _, _ := d.counts(); return n == maxConns })
	c, err := net.Dial("unix", srv.path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = c.Write([]byte(infoLine + "\n"))
	_ = c.SetReadDeadline(time.Now().Add(await.Max))
	got, err := bufio.NewReader(c).ReadString('\n')
	if got != "" || err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("fifth = %q, %v (want closed)", got, err)
	}
}

// Another user is not answered at all.
func TestServerOtherUser(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	tm := defaultTiming
	tm.peer = func(*net.UnixConn) (int, error) { return os.Getuid() + 1, nil }
	d := &fakeDesk{}
	srv := startServer(t, dir, self(""), d, tm)
	if got := raw(t, srv.path, openLine("cli", "acme/api#1"), true); got != "" {
		t.Errorf("= %s", got)
	}
	if n, _, _ := d.counts(); n != 0 {
		t.Error("delivered")
	}
}

// A second TUI of a name is refused (with the first's pid); once the first ends, the name
// is free. A caller's brief look at the lock does not stop a start.
func TestServerNameLock(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	first, err := serve(context.Background(), dir, self("prj-security"), &fakeDesk{}, defaultTiming)
	if err != nil {
		t.Fatal(err)
	}
	_, err = serve(context.Background(), dir, self("prj-security"), &fakeDesk{}, defaultTiming)
	var taken *LaneTakenError
	if !errors.As(err, &taken) || taken.PID != os.Getpid() {
		t.Fatalf("second = %v", err)
	}
	if !lockHeld(laneLock(dir, "prj-security")) {
		t.Error("the lock is not held")
	}
	first.Close()
	if _, err := os.Lstat(laneSock(dir, "prj-security")); err == nil {
		t.Error("the socket is left")
	}
	// A look with LOCK_SH, over once the next start met it and waits to try again.
	f, err := os.OpenFile(laneLock(dir, "prj-security"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	go func() {
		await.Poll(func() bool {
			return await.Blocked("[sleep", "tuiopen.(*Server).lockLane", "tuiopen.TestServerNameLock(")
		})
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}()
	tm := defaultTiming
	tm.lockGap = 300 * time.Millisecond // time for the goroutine above on a loaded machine
	again, err := serve(context.Background(), dir, self("prj-security"), &fakeDesk{}, tm)
	if err != nil {
		t.Fatalf("after the first: %v", err)
	}
	again.Close()
}

// The named socket removed or replaced is made again; when it cannot be (3 times), the
// name is let go.
func TestServerRemakes(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	d := &fakeDesk{}
	tm := defaultTiming
	tm.watch, tm.remakeGap = 20*time.Millisecond, 20*time.Millisecond
	srv := startServer(t, dir, self("n1"), d, tm)
	if err := os.Remove(srv.path); err != nil {
		t.Fatal(err)
	}
	await.Until(t, "the socket made again", func() bool { _, r, _ := d.counts(); return r == 1 })
	if got := raw(t, srv.path, infoLine, true); !strings.HasPrefix(got, `{"info"`) {
		t.Fatalf("after remaking: %s", got)
	}
	// A folder with a file in it cannot be removed: given up.
	if err := os.Remove(srv.path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(srv.path, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	await.Until(t, "the socket given up", func() bool { _, _, g := d.counts(); return g == 1 })
	if lockHeld(laneLock(dir, "n1")) {
		t.Error("the name is still held")
	}
}

// A socket of the user's own left at the path (a TUI gone) is removed first; another file
// stops the start.
func TestServerOldSocket(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	path := pidSock(dir, os.Getpid())
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	ln.Close()
	srv := startServer(t, dir, self(""), &fakeDesk{}, defaultTiming)
	srv.Close()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := serve(context.Background(), dir, self(""), &fakeDesk{}, defaultTiming); !errors.Is(err, ErrInTheWay) {
		t.Errorf("a file in the way: %v", err)
	}
}

// The folder must be private: a link, or one others may open, is refused.
func TestServerFolderChecks(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Serve(context.Background(), dir, self(""), &fakeDesk{}); !errors.Is(err, localsock.ErrUnsafeDir) {
		t.Errorf("0755: %v", err)
	}
	link := filepath.Join(filepath.Dir(dir), "link")
	real := filepath.Join(filepath.Dir(dir), "real")
	os.Mkdir(real, 0o700)
	os.Symlink(real, link)
	if _, err := Serve(context.Background(), link, self(""), &fakeDesk{}); !errors.Is(err, localsock.ErrUnsafeDir) {
		t.Errorf("a link: %v", err)
	}
}
