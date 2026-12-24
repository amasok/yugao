//go:build linux || darwin

package tuiopen

import (
	"bufio"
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

// The attacks on the TUI's socket (Issue #217, tui-open design.md 2・3 章, 8 章).

// atClock is the server's clock in these tests.
type atClock struct{ ns atomic.Int64 }

func (c *atClock) set(t time.Time)     { c.ns.Store(t.UnixNano()) }
func (c *atClock) add(d time.Duration) { c.ns.Add(int64(d)) }
func (c *atClock) now() time.Time      { return time.Unix(0, c.ns.Load()) }

// atHoldLock holds the name's lock as a TUI of another process would.
func atHoldLock(t *testing.T, dir, name string) {
	t.Helper()
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(laneLock(dir, name), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
}

// atRawAll sends data as it is and reads everything the server answers until it closes.
func atRawAll(t *testing.T, path, data string) string {
	t.Helper()
	c, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Write([]byte(data)); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	b, _ := io.ReadAll(c)
	return string(b)
}

// A socket's file is 0600, the folder 0700, the name's lock 0600, whatever the folder was
// made under (design.md 2.1・2.2 の 3).
func TestAttackServeModes(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	srv := startServer(t, dir, self("modes"), &fakeDesk{}, defaultTiming)
	for _, p := range []string{srv.path, laneLock(dir, "modes")} {
		if fi, err := os.Lstat(p); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", filepath.Base(p), fi, err)
		}
	}
	if fi, err := os.Lstat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("folder: %v %v", fi, err)
	}
	// A folder that is there already as 0700 is used as it is; the files made are 0600.
	srv2 := startServer(t, dir, self(""), &fakeDesk{}, defaultTiming)
	if fi, err := os.Lstat(srv2.path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("pid socket: %v %v", fi, err)
	}
}

// Anything at the socket's path that is not a socket of the user's own stops the start,
// and is left as it was (a link, a folder, a pipe, a file).
func TestAttackInTheWay(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(filepath.Dir(dir), "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := pidSock(dir, os.Getpid())
	makers := map[string]func() error{
		"link":      func() error { return os.Symlink(victim, path) },
		"dead link": func() error { return os.Symlink(filepath.Join(dir, "nowhere"), path) },
		"folder":    func() error { return os.Mkdir(path, 0o700) },
		"pipe":      func() error { return syscall.Mkfifo(path, 0o600) },
		"file":      func() error { return os.WriteFile(path, []byte("x"), 0o600) },
	}
	for name, mk := range makers {
		_ = os.Remove(path)
		if err := mk(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := serve(context.Background(), dir, self(""), &fakeDesk{}, defaultTiming); !errors.Is(err, ErrInTheWay) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("%s was removed", name)
		}
	}
	if b, err := os.ReadFile(victim); err != nil || string(b) != "keep" {
		t.Errorf("the link's target changed: %q %v", b, err)
	}
	if fi, _ := os.Stat(victim); fi.Mode().Perm() != 0o644 {
		t.Errorf("the link's target's mode changed: %v", fi.Mode())
	}
}

// A named socket replaced by a link is made again as a socket: the link goes, what it
// points at is left (design.md 2.2 の 6).
func TestAttackReplacedByLink(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	d := &fakeDesk{}
	tm := defaultTiming
	tm.watch, tm.remakeGap = 20*time.Millisecond, 20*time.Millisecond
	srv := startServer(t, dir, self("lnk"), d, tm)
	victim := filepath.Join(filepath.Dir(dir), "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(srv.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, srv.path); err != nil {
		t.Fatal(err)
	}
	await.Until(t, "the socket made again", func() bool { _, r, _ := d.counts(); return r == 1 })
	if fi, err := os.Lstat(srv.path); err != nil || fi.Mode().Type() != os.ModeSocket {
		t.Fatalf("the path after remaking: %v %v", fi, err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep" {
		t.Errorf("the link's target changed: %q", b)
	}
	if got := raw(t, srv.path, infoLine, true); !strings.HasPrefix(got, `{"info"`) {
		t.Errorf("after remaking: %s", got)
	}
}

// The socket removed only while it is the one made: another file put there is left.
func TestAttackCloseLeavesOthers(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", "other"} {
		dir := sockDir(t)
		tm := defaultTiming
		tm.watch = time.Hour // (no remaking before the close)
		srv, err := serve(context.Background(), dir, self(name), &fakeDesk{}, tm)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(srv.path); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(srv.path, []byte("mine now"), 0o600); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		srv.Close() // (twice is as once)
		if b, err := os.ReadFile(srv.path); err != nil || string(b) != "mine now" {
			t.Errorf("name %q: the file put there: %q %v", name, b, err)
		}
		if name != "" && lockHeld(laneLock(dir, name)) {
			t.Error("the lock is held after Close")
		}
	}
}

// The name's lock is a link: the start fails and what the link points at is not touched.
func TestAttackLockIsLink(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(filepath.Dir(dir), "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, laneLock(dir, "lk")); err != nil {
		t.Fatal(err)
	}
	srv, err := serve(context.Background(), dir, self("lk"), &fakeDesk{}, defaultTiming)
	if err == nil {
		srv.Close()
		t.Fatal("started on a link as its lock")
	}
	var taken *LaneTakenError
	if errors.As(err, &taken) {
		t.Errorf("a link is not a TUI that runs: %v", err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep" {
		t.Errorf("the target changed: %q", b)
	}
	if fi, _ := os.Stat(victim); fi.Mode().Perm() != 0o644 {
		t.Errorf("the target's mode changed: %v", fi.Mode())
	}
	if _, err := os.Lstat(laneSock(dir, "lk")); err == nil {
		t.Error("a socket was made")
	}
}

// The name's lock held by another that does not answer: refused with no pid; no socket is
// made nor removed; names that differ (case too) are separate TUIs.
func TestAttackNameHeldNoAnswer(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	atHoldLock(t, dir, "held")
	_, err := serve(context.Background(), dir, self("held"), &fakeDesk{}, defaultTiming)
	var taken *LaneTakenError
	if !errors.As(err, &taken) || taken.PID != 0 || taken.Lane != "held" {
		t.Fatalf("= %v", err)
	}
	if _, err := os.Lstat(laneSock(dir, "held")); err == nil {
		t.Error("a socket was made without the lock")
	}
	for _, n := range []string{"Held", "held2", "held."} {
		startServer(t, dir, self(n), &fakeDesk{}, defaultTiming)
	}
	if LaneKey("Held") == LaneKey("held") {
		t.Error("the case of a name is not kept")
	}
}

// Many starts of one name at once: exactly one holds it, the others are refused.
func TestAttackNameRace(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	var wg sync.WaitGroup
	var won, refused atomic.Int32
	var mu sync.Mutex
	var srvs []*Server
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			srv, err := serve(context.Background(), dir, self("race"), &fakeDesk{}, defaultTiming)
			var taken *LaneTakenError
			switch {
			case err == nil:
				won.Add(1)
				mu.Lock()
				srvs = append(srvs, srv)
				mu.Unlock()
			case errors.As(err, &taken):
				refused.Add(1)
			default:
				t.Errorf("start: %v", err)
			}
		}()
	}
	wg.Wait()
	t.Cleanup(func() {
		for _, s := range srvs {
			s.Close()
		}
	})
	if won.Load() != 1 || refused.Load() != 7 {
		t.Errorf("won %d, refused %d", won.Load(), refused.Load())
	}
}

// A path that does not fit a socket's address is not listened on, and no file is left.
func TestAttackPathTooLong(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(sockDir(t), strings.Repeat("d", 80))
	for _, name := range []string{"", "long"} {
		if _, err := serve(context.Background(), dir, self(name), &fakeDesk{}, defaultTiming); !errors.Is(err, ErrPathLong) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		t.Errorf("left: %s", e.Name())
	}
}

// Requests that are not of the form are all `bad request` (or `bad target`), and nothing
// received is in the answer.
func TestAttackRequestForms(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	d := &fakeDesk{}
	clock := &atClock{}
	clock.set(time.Unix(1_800_000_000, 0))
	tm := defaultTiming
	tm.now = clock.now
	srv := startServer(t, dir, self(""), d, tm)
	h := `"home":"` + testHome + `"`
	bad := []string{
		`null`, `[]`, `"info"`, `1`, `{}`, `{`, `}`, ``, ` `, `{"v":1}`,
		`{"v":"1","op":"info",` + h + `}`,
		`{"v":1.0,"op":"info",` + h + `}`,
		`{"v":1.5,"op":"info",` + h + `}`,
		`{"v":2,"op":"info",` + h + `}`,
		`{"v":0,"op":"info",` + h + `}`,
		`{"v":-1,"op":"info",` + h + `}`,
		`{"v":1,"v":2,"op":"info",` + h + `}`,
		`{"v":1,"op":"INFO",` + h + `}`,
		`{"v":1,"op":"info ",` + h + `}`,
		`{"v":1,"op":"",` + h + `}`,
		`{"v":1,"op":"open",` + h + `,"from":"CLI","target":"a/b#1"}`,
		`{"v":1,"op":"open",` + h + `,"from":"cli ","target":"a/b#1"}`,
		`{"v":1,"op":"open",` + h + `,"from":"mcp:` + strings.Repeat("a", 65) + `","target":"a/b#1"}`,
		`{"v":1,"op":"open",` + h + `,"from":"mcp:\u00e9","target":"a/b#1"}`,
		`{"v":1,"op":"open",` + h + `,"from":"mcp:a:b","target":"a/b#1"}`,
		`{"v":1,"op":"open",` + h + `,"from":"cli\n","target":"a/b#1"}`,
		`{"v":1,"op":"open",` + h + `,"from":1,"target":"a/b#1"}`,
		`{"v":1,"op":"open",` + h + `,"from":"cli","target":"a/b#1","approval":"yes"}`,
		`{"v":1,"op":"open",` + h + `,"from":"cli","target":1}`,
		`{"v":1,"op":"info",` + h + `,"approval":true,"extra":null}`,
		`{"v":1,"op":"info",` + h + `}}`,
		`{"v":1,"op":"info",` + h + `},`,
		`{"v":1,"op":"info",` + h + `}` + "\x00",
		"\xef\xbb\xbf" + `{"v":1,"op":"info",` + h + `}`,
		`{"v":1,"op":"info",` + h + `} x`,
	}
	for _, line := range bad {
		got := raw(t, srv.path, line, true)
		if got != `{"error":"bad request"}` {
			t.Errorf("%.70q = %s", line, got)
		}
	}
	// Targets that are not of the form: `bad target`, with nothing of them in the answer.
	for _, target := range []string{"a/b", "a/b#", "a/b#0", "a/b#01", "a/b#2147483648", "a/b#-1", "a/b#1x", "a/b:",
		"a/b:\x1b[31mx", "a/b:x y", "a/b:-x", "a/b:x#1", "../b#1", "a/../b#1", "a/b/c#1", "a/b:" + strings.Repeat("x", 256),
		"a/b#" + strings.Repeat("1", 400), "a b/c#1", "ａ/b#1"} {
		clock.add(2 * openWindow) // (a bad target is counted: a new minute for each)
		got := raw(t, srv.path, openLine("cli", target), true)
		if got != `{"error":"bad target"}` {
			t.Errorf("target %.40q = %s", target, got)
		}
	}
	// Section 4 (approval-lane design-ui.md 2.1): exactly one of target and approvals, a
	// lane only with approvals (bad request), and the lane of its form (bad target).
	o := `{"v":1,"op":"open",` + h + `,"from":"cli"`
	for line, want := range map[string]string{
		o + `}`:             `{"error":"bad request"}`,
		o + `,"target":""}`: `{"error":"bad request"}`,
		o + `,"target":"a/b#1","approvals":true}`:                                   `{"error":"bad request"}`,
		o + `,"approval":true,"approvals":true}`:                                    `{"error":"bad request"}`,
		o + `,"approvals_lane":"prj-a"}`:                                            `{"error":"bad request"}`,
		o + `,"target":"a/b#1","approvals_lane":"prj-a"}`:                           `{"error":"bad request"}`,
		o + `,"approvals":"yes"}`:                                                   `{"error":"bad request"}`,
		o + `,"approvals":true,"approvals_lane":"../x"}`:                            `{"error":"bad target"}`,
		o + `,"approvals":true,"approvals_lane":"-x"}`:                              `{"error":"bad target"}`,
		o + `,"approvals":true,"approvals_lane":"a b"}`:                             `{"error":"bad target"}`,
		o + `,"approvals":true,"approvals_lane":"\u001b[31m"}`:                      `{"error":"bad target"}`,
		o + `,"approvals":true,"approvals_lane":"` + strings.Repeat("a", 65) + `"}`: `{"error":"bad target"}`,
	} {
		clock.add(2 * openWindow)
		if got := raw(t, srv.path, line, true); got != want {
			t.Errorf("%.90q = %s, want %s", line, got, want)
		}
	}
	if n, _, _ := d.counts(); n != 0 {
		t.Errorf("the desk got %d", n)
	}
	clock.add(2 * openWindow)
	if got := raw(t, srv.path, o+`,"approvals":true,"approvals_lane":"prj-a"}`, true); got != `{"state":"opened"}` {
		t.Errorf("approvals = %s", got)
	}
	if d.got[0] != "cli approvals:prj-a" {
		t.Errorf("the desk got %q", d.got)
	}
	d.mu.Lock()
	d.got = nil
	d.mu.Unlock()
	clock.add(2 * openWindow)
	// A good one still passes after all that.
	if got := raw(t, srv.path, openLine("mcp:Claude_Code-1.2", "a/b:x"), true); got != `{"state":"opened"}` {
		t.Errorf("good = %s", got)
	}
}

// 1 KiB with its newline is the most: 1024 bytes are taken, 1025 are not.
func TestAttackLineBoundary(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	srv := startServer(t, dir, self(""), &fakeDesk{}, defaultTiming)
	pad := func(total int) string { // total bytes with the newline
		return strings.Repeat(" ", total-1-len(infoLine)) + infoLine
	}
	if got := raw(t, srv.path, pad(maxRequest), true); !strings.HasPrefix(got, `{"info"`) {
		t.Errorf("1024 = %.60s", got)
	}
	if got := raw(t, srv.path, pad(maxRequest+1), true); got != `{"error":"bad request"}` {
		t.Errorf("1025 = %s", got)
	}
	// Far more with no newline at all: answered, the server not stuck.
	if c, err := net.Dial("unix", srv.path); err == nil {
		_, _ = c.Write([]byte(strings.Repeat("x", 64*1024))) // (the server may close first)
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		b, _ := io.ReadAll(c)
		c.Close()
		if s := strings.TrimSpace(string(b)); s != "" && s != `{"error":"bad request"}` {
			t.Errorf("64 KiB = %.60s", s)
		}
	}
	if got := raw(t, srv.path, infoLine, true); !strings.HasPrefix(got, `{"info"`) {
		t.Errorf("after = %.60s", got)
	}
}

// Only the first line is read: what follows the newline is not a second request, and the
// connection answers once.
func TestAttackSecondLine(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	d := &fakeDesk{}
	srv := startServer(t, dir, self(""), d, defaultTiming)
	got := atRawAll(t, srv.path, infoLine+"\n"+openLine("cli", "a/b#1")+"\n"+openLine("cli", "a/b#2")+"\n")
	if strings.Count(got, "\n") != 1 || !strings.HasPrefix(got, `{"info"`) {
		t.Errorf("answers = %q", got)
	}
	if n, _, _ := d.counts(); n != 0 {
		t.Errorf("the desk got %d", n)
	}
}

// Connections that say nothing hold their places for 2 seconds at most, then the places
// are free again.
func TestAttackSilentConnections(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	srv := startServer(t, dir, self(""), &fakeDesk{}, defaultTiming)
	var held []net.Conn
	for range maxConns {
		c, err := net.Dial("unix", srv.path)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	defer func() {
		for _, c := range held {
			c.Close()
		}
	}()
	start := time.Now()
	for _, c := range held {
		_ = c.SetReadDeadline(time.Now().Add(4 * time.Second))
		got, _ := bufio.NewReader(c).ReadString('\n')
		if strings.TrimSpace(got) != `{"error":"bad request"}` {
			t.Errorf("silent = %q", got)
		}
	}
	if d := time.Since(start); d > readWait+time.Second {
		t.Errorf("took %v", d)
	}
	if got := raw(t, srv.path, infoLine, true); !strings.HasPrefix(got, `{"info"`) {
		t.Errorf("after = %.60s", got)
	}
}

// 10 opens a minute of one kind of from, by the server's clock: the window slides, the
// kinds are apart, info and bad requests are not counted, a refusal does not renew it.
func TestAttackRateWindow(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	clock := &atClock{}
	clock.set(time.Unix(1_800_000_000, 0))
	tm := defaultTiming
	tm.now = clock.now
	srv := startServer(t, dir, self(""), &fakeDesk{}, tm)
	open := func(from string) string { return raw(t, srv.path, openLine(from, "acme/api#1"), true) }
	for range 20 { // not counted
		raw(t, srv.path, infoLine, true)
		raw(t, srv.path, `{"v":9}`, true)
	}
	for i := range openRate {
		if got := open("cli"); got != `{"state":"opened"}` {
			t.Fatalf("open %d = %s", i, got)
		}
		clock.add(time.Second) // 10 seconds in all
	}
	if got := open("cli"); got != `{"error":"too many"}` {
		t.Fatalf("11th = %s", got)
	}
	// The first of them was 10 seconds ago: it leaves the window 50 seconds from now (60 after).
	clock.add(49 * time.Second)
	if got := open("cli"); got != `{"error":"too many"}` {
		t.Errorf("at 59s = %s", got)
	}
	clock.add(time.Second)
	if got := open("cli"); got != `{"state":"opened"}` {
		t.Errorf("at 60s = %s", got)
	}
	if got := open("cli"); got != `{"error":"too many"}` {
		t.Errorf("one more = %s", got)
	}
	// Every mcp:<name> is one kind.
	for i := range openRate {
		if got := open("mcp:a"); got != `{"state":"opened"}` {
			t.Fatalf("mcp %d = %s", i, got)
		}
	}
	for _, from := range []string{"mcp:b", "mcp:a", "mcp:Z"} {
		if got := open(from); got != `{"error":"too many"}` {
			t.Errorf("%s = %s", from, got)
		}
	}
	if got := raw(t, srv.path, infoLine, true); !strings.HasPrefix(got, `{"info"`) {
		t.Errorf("info while limited = %.60s", got)
	}
	// A clock set far back (a jump): the old stamps are then in the future; the count is
	// not stuck for good, and nothing panics.
	clock.add(-24 * time.Hour)
	_ = open("cli")
	clock.add(48 * time.Hour)
	if got := open("cli"); got != `{"state":"opened"}` {
		t.Errorf("after a day = %s", got)
	}
}

// Refused forms (bad request, other home) do not use a place of the count; a bad target
// does (the count is taken before the target is read, design.md 3.1 の 4・6).
func TestAttackRateOrder(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	srv := startServer(t, dir, self(""), &fakeDesk{}, defaultTiming)
	for range 15 {
		raw(t, srv.path, `{"v":1,"op":"open","home":"`+testHome+`","from":"agent","target":"a/b#1"}`, true)
		raw(t, srv.path, `{"v":1,"op":"open","home":"other","from":"cli","target":"a/b#1"}`, true)
	}
	for range openRate {
		if got := raw(t, srv.path, openLine("cli", "nope"), true); got != `{"error":"bad target"}` {
			t.Fatalf("= %s", got)
		}
	}
	if got := raw(t, srv.path, openLine("cli", "a/b#1"), true); got != `{"error":"too many"}` {
		t.Errorf("after 10 bad targets = %s", got)
	}
}

// Many callers at once: at most 10 places reach the desk in a minute, the race detector
// quiet, every connection answered or closed.
func TestAttackConcurrentOpens(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	var opened, many, empty atomic.Int32
	// The first places are held until four fill the server and another is closed at once.
	d := &fakeDesk{hold: func() { await.Poll(func() bool { return empty.Load() > 0 }) }}
	srv := startServer(t, dir, self(""), d, defaultTiming)
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10 {
				c, err := net.DialTimeout("unix", srv.path, time.Second)
				if err != nil {
					continue
				}
				_, _ = c.Write([]byte(openLine("cli", "acme/api#1") + "\n"))
				_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
				got, _ := bufio.NewReader(c).ReadString('\n')
				c.Close()
				switch strings.TrimSpace(got) {
				case `{"state":"opened"}`:
					opened.Add(1)
				case `{"error":"too many"}`:
					many.Add(1)
				case "":
					empty.Add(1)
				default:
					t.Errorf("answer = %q", got)
				}
			}
		}()
	}
	wg.Wait()
	n, _, _ := d.counts()
	if n != int(opened.Load()) || n > openRate {
		t.Errorf("the desk got %d, %d were answered opened (at most %d)", n, opened.Load(), openRate)
	}
	t.Logf("opened %d, too many %d, closed %d", opened.Load(), many.Load(), empty.Load())
}

// The TUI's own clock for `last_input_at`: never before its start; a time ahead of the
// server's is passed on as it is and the caller (List) takes that TUI as not there.
func TestAttackInfoTimes(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	s := self("")
	d := &fakeDesk{last: s.Started.Add(-time.Hour)}
	srv := startServer(t, dir, s, d, defaultTiming)
	if got := raw(t, srv.path, infoLine, true); !strings.Contains(got, `"last_input_at":"`+s.Started.Format(time.RFC3339)+`"`) {
		t.Errorf("before the start: %s", got)
	}
	if got := List(context.Background(), dir, testHome); len(got) != 1 {
		t.Fatalf("List = %d", len(got))
	}
	d.mu.Lock()
	d.last = time.Now().Add(59 * time.Second)
	d.mu.Unlock()
	if got := List(context.Background(), dir, testHome); len(got) != 1 {
		t.Errorf("59s ahead: %d", len(got))
	}
	d.mu.Lock()
	d.last = time.Now().Add(5 * time.Minute)
	d.mu.Unlock()
	if got := List(context.Background(), dir, testHome); len(got) != 0 {
		t.Errorf("5 minutes ahead is listed: %+v", got)
	}
}

// The context's end stops the answering; Close after it frees the lock and the path.
func TestAttackContextEnd(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	ctx, cancel := context.WithCancel(context.Background())
	srv, err := serve(ctx, dir, self("ctx"), &fakeDesk{}, defaultTiming)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	await.Until(t, "no answer after the context's end", func() bool {
		c, err := net.DialTimeout("unix", srv.path, 100*time.Millisecond)
		if err != nil {
			return true
		}
		_ = c.SetDeadline(time.Now().Add(200 * time.Millisecond))
		_, _ = c.Write([]byte(infoLine + "\n"))
		b, _ := io.ReadAll(c)
		c.Close()
		return len(b) == 0
	})
	done := make(chan struct{})
	go func() { srv.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not return")
	}
	if lockHeld(laneLock(dir, "ctx")) {
		t.Error("the lock is held")
	}
	if _, err := os.Lstat(srv.path); err == nil {
		t.Error("the socket is left")
	}
}
