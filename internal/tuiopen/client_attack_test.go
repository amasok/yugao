//go:build linux || darwin

package tuiopen

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The caller's side against sockets that are not the TUI's (design.md 2.3・3.3・4 章).

// atListen listens at path in dir (made private) and gives each connection to h on its
// own goroutine; it stops with the test.
func atListen(t *testing.T, dir, path string, h func(net.Conn)) {
	t.Helper()
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		for _, c := range conns {
			c.Close()
		}
		mu.Unlock()
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
			go h(c)
		}
	}()
}

// atSay reads the request's line and writes data as it is, then closes.
func atSay(data string) func(net.Conn) {
	return func(c net.Conn) {
		defer c.Close()
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, _ = bufio.NewReader(c).ReadString('\n')
		_, _ = c.Write([]byte(data))
	}
}

// atMute reads the request and never answers (a stopped process), until the caller or the
// test closes the connection.
func atMute(c net.Conn) { _, _ = io.Copy(io.Discard, c) }

// atGoodInfo is an info a TUI of this process would answer.
func atGoodInfo(name string) Info {
	pid := os.Getpid()
	now := time.Now().Add(-time.Minute).Format(time.RFC3339)
	return Info{PID: pid, PPID: os.Getppid(), Lane: name, Accepts: true, Home: testHome, StartedAt: now,
		LastInputAt: now, Folder: "/tmp/work"}
}

func atInfoLine(in Info) string {
	b, _ := encodeLine(answer{Info: &in})
	return string(b)
}

// atRunning is a TUI as List found it, for Send.
func atRunning(dir, path string) Running {
	return Running{Info: atGoodInfo(""), dir: dir, path: path, home: testHome}
}

// What Send takes of an answer: only the three states and the marks of design.md 3 章;
// the rest is a wrong form (code 1), and nothing received is in the error.
func TestAttackSendAnswers(t *testing.T) {
	t.Parallel()
	pad := func(n int) string { // an answer of n bytes with its newline
		s := `{"state":"opened"}`
		return s + strings.Repeat(" ", n-1-len(s)) + "\n"
	}
	cases := []struct {
		name, answer string
		state        string
		refused      string // the Detail of a refusal
		bad          bool
	}{
		{name: "opened", answer: `{"state":"opened"}` + "\n", state: StateOpened},
		{name: "held", answer: `{"state":"held"}` + "\n", state: StateHeld},
		{name: "queued", answer: `{"state":"queued"}` + "\n", state: StateQueued},
		{name: "4096 bytes", answer: pad(maxAnswer), state: StateOpened},
		{name: "4097 bytes", answer: pad(maxAnswer + 1), bad: true},
		{name: "20 KiB", answer: pad(20 * 1024), bad: true},
		{name: "no newline", answer: `{"state":"opened"}`, bad: true},
		{name: "empty", answer: ``, bad: true},
		{name: "unknown state", answer: `{"state":"done"}` + "\n", bad: true},
		{name: "state with escape", answer: `{"state":"\u001b[31mopened"}` + "\n", bad: true},
		{name: "unknown key", answer: `{"state":"opened","x":1}` + "\n", bad: true},
		{name: "unknown mark", answer: `{"error":"ZZ-secret \u001b[31m"}` + "\n", bad: true},
		{name: "info to open", answer: atInfoLine(atGoodInfo("")), bad: true},
		{name: "nothing", answer: `{}` + "\n", bad: true},
		{name: "null", answer: `null` + "\n", bad: true},
		{name: "array", answer: `[]` + "\n", bad: true},
		{name: "binary", answer: "\x00\x01\x02\n", bad: true},
	}
	for _, m := range []string{RefBadRequest, RefOtherHome, RefTooMany, RefOff, RefBadTarget, RefOtherRepo, RefNotRegistered} {
		cases = append(cases, struct {
			name, answer string
			state        string
			refused      string
			bad          bool
		}{name: "refusal " + m, answer: `{"error":"` + m + `"}` + "\n", refused: strings.ReplaceAll(m, " ", "_")})
	}
	for _, c := range cases {
		dir := sockDir(t)
		path := filepath.Join(dir, "l-"+LaneKey("x")+".sock")
		atListen(t, dir, path, atSay(c.answer))
		state, _, err := Send(context.Background(), atRunning(dir, path), Place{Target: "acme/api#1", Approval: false}, "cli")
		var f *Failure
		switch {
		case c.bad:
			if err == nil || errors.As(err, &f) || state != "" {
				t.Errorf("%s: %q %v", c.name, state, err)
			} else if strings.Contains(err.Error(), "ZZ-secret") || strings.Contains(err.Error(), "\x1b") {
				t.Errorf("%s: the answer is in the error: %q", c.name, err.Error())
			}
		case c.refused != "":
			if !errors.As(err, &f) || f.Code != 2 || f.Reason != ReasonRefused || f.Detail != c.refused || f.Running == nil {
				t.Errorf("%s: %v", c.name, err)
			}
		default:
			if err != nil || state != c.state {
				t.Errorf("%s: %q %v", c.name, state, err)
			}
		}
	}
}

// A socket that never answers: Send ends by the context's time, as a failure of no form
// (not a refusal), and does not hang.
func TestAttackSendMute(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	path := pidSock(dir, 4242)
	atListen(t, dir, path, atMute)
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err := Send(ctx, atRunning(dir, path), Place{Target: "acme/api#1", Approval: false}, "cli")
	var f *Failure
	if err == nil || errors.As(err, &f) {
		t.Errorf("= %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}

// The path of Send is a link now (the socket was replaced): it is not dialled, and what
// it points at gets no connection.
func TestAttackSendToLink(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	other := sockDir(t)
	real := filepath.Join(other, "real.sock")
	if err := EnsureDir(other); err != nil {
		t.Fatal(err)
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: real, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	path := pidSock(dir, 4242)
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, path); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Send(context.Background(), atRunning(dir, path), Place{Target: "acme/api#1", Approval: false}, "cli"); err == nil {
		t.Error("sent through a link")
	}
	// A path outside the folder is not used either.
	if _, _, err := Send(context.Background(), atRunning(dir, real), Place{Target: "acme/api#1", Approval: false}, "cli"); err == nil {
		t.Error("sent to a path outside the folder")
	}
	// Connections are accepted in the order they were made: the first is this one.
	c, err := net.Dial("unix", real)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = c.Write([]byte("mark"))
	c.Close()
	first, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if b, err := io.ReadAll(first); string(b) != "mark" {
		t.Errorf("the link's target got a connection: %q %v", b, err)
	}
}

// ByName against a TUI whose lock is held but whose socket cannot be asked (design.md
// 4.2 の 2): not_answering (2), never not_running (3), whatever the socket is.
func TestAttackByNameNotAnswering(t *testing.T) {
	t.Parallel()
	cases := map[string]func(t *testing.T, dir, path string){
		"no socket": func(*testing.T, string, string) {},
		"stale socket": func(t *testing.T, dir, path string) {
			ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
			if err != nil {
				t.Fatal(err)
			}
			ln.SetUnlinkOnClose(false)
			ln.Close()
		},
		"a file": func(t *testing.T, dir, path string) {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"a link": func(t *testing.T, dir, path string) {
			if err := os.Symlink(filepath.Join(dir, "nowhere"), path); err != nil {
				t.Fatal(err)
			}
		},
		"listens, says nothing": func(t *testing.T, dir, path string) { atListen(t, dir, path, atMute) },
	}
	for name, set := range cases {
		dir := sockDir(t)
		atHoldLock(t, dir, "frozen")
		set(t, dir, laneSock(dir, "frozen"))
		start := time.Now()
		_, err := ByLane(context.Background(), dir, "frozen", testHome)
		var f *Failure
		if !errors.As(err, &f) || f.Code != 2 || f.Reason != ReasonNotAnswering {
			t.Errorf("%s: %v", name, err)
		}
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("%s: took %v", name, d)
		}
	}
	// The same without the lock held: nothing runs (3).
	dir := sockDir(t)
	path := laneSock(dir, "gone")
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	ln, _ := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	ln.SetUnlinkOnClose(false)
	ln.Close()
	_, err := ByLane(context.Background(), dir, "gone", testHome)
	var f *Failure
	if !errors.As(err, &f) || f.Code != 3 || f.Reason != ReasonNotRunning {
		t.Errorf("not held: %v", err)
	}
	// A stale socket is never removed by a caller's look at a name.
	if _, err := os.Lstat(path); err != nil {
		t.Errorf("a named socket was removed by ByName")
	}
}

// The lock of a name that is a link or a pipe is not held by anyone: not running.
func TestAttackByNameLockForms(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	holder, err := os.OpenFile(filepath.Join(dir, "real.lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if err := syscall.Flock(int(holder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "real.lock"), laneLock(dir, "viaLink")); err != nil {
		t.Fatal(err)
	}
	if lockHeld(laneLock(dir, "viaLink")) {
		t.Error("a link to a held lock counts as held")
	}
	if err := syscall.Mkfifo(laneLock(dir, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() { done <- lockHeld(laneLock(dir, "pipe")) }()
	select {
	case held := <-done:
		if held {
			t.Error("a pipe counts as held")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("lockHeld hung on a pipe")
	}
	if err := os.Mkdir(laneLock(dir, "dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	if lockHeld(laneLock(dir, "dir")) {
		t.Error("a folder counts as held")
	}
}

// What an impostor at a named socket can answer to info, taken as not the TUI asked for.
func TestAttackByNameImpostors(t *testing.T) {
	t.Parallel()
	now := time.Now()
	mod := func(f func(*Info)) string {
		in := atGoodInfo("imp")
		f(&in)
		return atInfoLine(in)
	}
	cases := []struct {
		name, answer string
		reason       string // a Failure's; "" for an error of no form
		code         int
	}{
		{"good", mod(func(*Info) {}), "", 0},
		{"another name", mod(func(i *Info) { i.Lane = "other" }), ReasonLaneMismatch, 3},
		{"no name", mod(func(i *Info) { i.Lane = "" }), ReasonLaneMismatch, 3},
		{"other home in info", mod(func(i *Info) { i.Home = "x" }), ReasonOtherHome, 3},
		{"other home said", `{"error":"other home"}` + "\n", ReasonOtherHome, 3},
		{"another pid than the peer's", mod(func(i *Info) { i.PID = os.Getpid() + 1 }), "", 1},
		{"pid 0", mod(func(i *Info) { i.PID = 0 }), "", 1},
		{"negative ppid", mod(func(i *Info) { i.PPID = -1 }), "", 1},
		{"started ahead", mod(func(i *Info) { i.StartedAt = now.Add(time.Hour).Format(time.RFC3339) }), "", 1},
		{"last input ahead", mod(func(i *Info) { i.LastInputAt = now.Add(2 * time.Minute).Format(time.RFC3339) }), "", 1},
		{"not a time", mod(func(i *Info) { i.LastInputAt = "1700000000" }), "", 1},
		{"relative folder", mod(func(i *Info) { i.Folder = "work" }), "", 1},
		{"escape in folder", mod(func(i *Info) { i.Folder = "/w\x1b]0;x\a" }), "", 1},
		{"bidi in folder", mod(func(i *Info) { i.Folder = "/w‮x" }), "", 1},
		{"folder over 1024", mod(func(i *Info) { i.Folder = "/" + strings.Repeat("x", folderMax) }), "", 1},
		{"bad scope", mod(func(i *Info) { i.Scope = "no-slash" }), "", 1},
		{"no info", `{"state":"opened"}` + "\n", "", 1},
		{"error mark", `{"error":"bad request"}` + "\n", "", 1},
		{"huge", mod(func(i *Info) { i.Folder = "/" + strings.Repeat("x", 5000) }), "", 1},
		{"unknown key", strings.Replace(mod(func(*Info) {}), `{"info":{`, `{"info":{"x":1,`, 1), "", 1},
	}
	for _, c := range cases {
		dir := sockDir(t)
		atListen(t, dir, laneSock(dir, "imp"), atSay(c.answer))
		r, err := ByLane(context.Background(), dir, "imp", testHome)
		var f *Failure
		switch {
		case c.name == "good":
			if err != nil || r.Lane != "imp" || r.PID != os.Getpid() {
				t.Errorf("good: %+v %v", r, err)
			}
		case c.reason != "":
			if !errors.As(err, &f) || f.Reason != c.reason || f.Code != c.code {
				t.Errorf("%s: %v", c.name, err)
			}
		default:
			if err == nil || errors.As(err, &f) || r.PID != 0 {
				t.Errorf("%s: %+v %v", c.name, r, err)
			}
		}
	}
}

// The same impostors among List: each is skipped, none stops the others.
func TestAttackListImpostors(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	good := startServer(t, dir, self("good"), &fakeDesk{}, defaultTiming)
	_ = good
	mod := func(f func(*Info)) string {
		in := atGoodInfo("")
		f(&in)
		return atInfoLine(in)
	}
	// A pid socket whose file is the parent's pid but answers as this process (the peer's pid is ours).
	atListen(t, dir, pidSock(dir, os.Getppid()), atSay(mod(func(i *Info) { i.PID = os.Getppid() })))
	// A pid socket answering with another pid than its file's.
	atListen(t, dir, pidSock(dir, 90001), atSay(mod(func(i *Info) {})))
	// A pid socket that says it has a name.
	atListen(t, dir, pidSock(dir, os.Getpid()), atSay(mod(func(i *Info) { i.Lane = "x" })))
	// A named socket answering as another name.
	atListen(t, dir, laneSock(dir, "other"), atSay(atInfoLine(atGoodInfo("not-other"))))
	// Slow ones.
	atListen(t, dir, pidSock(dir, 90002), atMute)
	// Garbage.
	atListen(t, dir, laneSock(dir, "junk"), atSay("\x00\xff\n"))
	atListen(t, dir, laneSock(dir, "eof"), atSay(""))
	start := time.Now()
	got := List(context.Background(), dir, testHome)
	if len(got) != 1 || got[0].Lane != "good" {
		t.Errorf("List = %+v", got)
	}
	if d := time.Since(start); d > listWait+500*time.Millisecond {
		t.Errorf("took %v", d)
	}
}

// Names that are not of the form of design.md 2.1 are neither read nor removed, even when
// they are dead sockets; the ones of the form with a dead pid are removed; a live process's
// (even one that is not the user's: pid 1) is not.
func TestAttackListNames(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	dead := func(name string) string {
		p := filepath.Join(dir, name)
		ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: p, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		ln.SetUnlinkOnClose(false)
		ln.Close()
		return p
	}
	key := LaneKey("k")
	keep := []string{
		dead("0.sock"), dead("01.sock"), dead("12345678901.sock"), dead("-5.sock"), dead("5.sock.bak"),
		dead("l-g" + key[1:] + ".sock"), dead("l-" + key[:31] + ".sock"), dead("l-" + key + "0.sock"),
		dead("x.sock"), dead(".sock"), dead("l-" + key + ".sock"), dead("1.sock"), dead(".hidden"),
		// a former version's socket of a name (approval-lane design-rename.md 2 章)
		dead("n-" + key + ".sock"), dead("n-" + key + ".lock"),
	}
	gone := []string{dead("2147480001.sock"), dead("2147480002.sock")}
	// A link with the name of a dead pid, to a dead socket outside: neither is touched.
	outside := filepath.Join(filepath.Dir(dir), "outside.sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: outside, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	ln.Close()
	link := filepath.Join(dir, "2147480003.sock")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	keep = append(keep, link, outside)
	if got := List(context.Background(), dir, testHome); len(got) != 0 {
		t.Errorf("List = %+v", got)
	}
	for _, p := range keep {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s was removed", filepath.Base(p))
		}
	}
	for _, p := range gone {
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("%s was left", filepath.Base(p))
		}
	}
}

// Only 128 of the names are read: of 200 dead sockets, the first 128 (in the order of the
// names) are removed and 72 are left.
func TestAttackListReads128(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	var names []string
	for i := range 200 {
		name := fmt.Sprintf("%d.sock", 2147480000+i)
		p := filepath.Join(dir, name)
		ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: p, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		ln.SetUnlinkOnClose(false)
		ln.Close()
		names = append(names, name)
	}
	List(context.Background(), dir, testHome)
	left := 0
	for i, n := range names {
		_, err := os.Lstat(filepath.Join(dir, n))
		switch {
		case i < listRead && err == nil:
			t.Errorf("%s (read) was left", n)
		case i >= listRead && err != nil:
			t.Errorf("%s (not read) was removed", n)
		}
		if err == nil {
			left++
		}
	}
	if left != 200-listRead {
		t.Errorf("%d left", left)
	}
}

// Of 40 TUIs that answer, 32 are kept, all within the second.
func TestAttackListKeeps32(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	for i := range 40 {
		startServer(t, dir, self(fmt.Sprintf("t%d", i)), &fakeDesk{}, defaultTiming)
	}
	start := time.Now()
	got := List(context.Background(), dir, testHome)
	if len(got) != listKeep {
		t.Errorf("List = %d", len(got))
	}
	if d := time.Since(start); d > listWait {
		t.Errorf("took %v", d)
	}
}

// A folder that is not the user's own private one is not read, and nothing in it removed.
func TestAttackListUnsafeFolder(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	startServer(t, dir, self(""), &fakeDesk{}, defaultTiming)
	deadPath := filepath.Join(dir, "2147480009.sock")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: deadPath, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	ln.Close()
	// (the private folder's own reading would remove it: look from the unsafe ones only)
	for _, mode := range []os.FileMode{0o755, 0o750, 0o770, 0o707, 0o777} {
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
		if got := List(context.Background(), dir, testHome); len(got) != 0 {
			t.Errorf("%v: %d listed", mode, len(got))
		}
	}
	if _, err := os.Lstat(deadPath); err != nil {
		t.Error("a dead socket in an unsafe folder was removed")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := List(context.Background(), dir, testHome); len(got) != 1 {
		t.Fatalf("private: %d", len(got))
	}
	// A link to the folder.
	link := filepath.Join(filepath.Dir(dir), "tui-link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if got := List(context.Background(), link, testHome); len(got) != 0 {
		t.Errorf("a link: %d listed", len(got))
	}
	if _, err := ByLane(context.Background(), link, "x", testHome); err == nil {
		t.Error("ByName through a link")
	}
	// A missing folder: nothing, and not made by a caller.
	missing := filepath.Join(filepath.Dir(dir), "missing")
	if got := List(context.Background(), missing, testHome); len(got) != 0 {
		t.Error("missing listed")
	}
	if _, err := os.Lstat(missing); err == nil {
		t.Error("List made the folder")
	}
}

// Choose: the corners of design.md 4.1.
func TestAttackChoose(t *testing.T) {
	t.Parallel()
	t0 := time.Now()
	fail := func(name string, list []Running, scope string, to, code int) {
		t.Helper()
		_, _, _, err := Choose(list, scope, to)
		var f *Failure
		if !errors.As(err, &f) || f.Code != code {
			t.Errorf("%s: %v, want code %d", name, err, code)
		}
	}
	// Nothing at all.
	fail("empty", nil, "acme/api", 0, 3)
	fail("empty to", nil, "acme/api", 5, 3)
	// A pid that is one's pid wins over another's ppid; a pid to a named TUI that takes none.
	a := running(10, 20, "", false, "", true, t0)
	b := running(20, 30, "prj", false, "", false, t0)
	if r, by, _, err := Choose([]Running{a, b}, "acme/api", 20); err != nil || r.PID != 20 || by != ChosenTo {
		t.Errorf("pid beats ppid: %d %s %v", r.PID, by, err)
	}
	// ppid of two: not one.
	fail("two with the ppid", []Running{running(1, 9, "", false, "", true, t0), running(2, 9, "x", false, "", true, t0)}, "acme/api", 9, 3)
	// --to is not turned away for another repository's TUI or one that takes none (the TUI refuses).
	in := running(1, 2, "", true, "acme/web", false, t0)
	if r, _, _, err := Choose([]Running{in}, "acme/api", 1); err != nil || r.PID != 1 {
		t.Errorf("to: %v", err)
	}
	// Scope compared without case; "" scope inside a repository is another's.
	same := running(1, 2, "", true, "Acme/API", true, t0)
	unread := running(2, 3, "", true, "", true, t0.Add(time.Hour))
	if r, by, n, err := Choose([]Running{same, unread}, "acme/api", 0); err != nil || r.PID != 1 || by != ChosenOnly || n != 1 {
		t.Errorf("case: %d %s %d %v", r.PID, by, n, err)
	}
	// A TUI that takes none does not hide one that does; the count is of the candidates.
	off := running(3, 4, "", false, "", false, t0.Add(time.Hour))
	if r, by, n, err := Choose([]Running{off, same}, "acme/api", 0); err != nil || r.PID != 1 || by != ChosenOnly || n != 1 {
		t.Errorf("off and on: %d %s %d %v", r.PID, by, n, err)
	}
	// Inside the repository wins over a more recent one outside; its count is all the candidates.
	out := running(5, 6, "", false, "", true, t0.Add(time.Hour))
	if r, by, n, err := Choose([]Running{out, same}, "acme/api", 0); err != nil || r.PID != 1 || by != ChosenRepo || n != 2 {
		t.Errorf("repo: %d %s %d %v", r.PID, by, n, err)
	}
	// Two inside: the more recent.
	same2 := running(7, 8, "", true, "acme/api", true, t0.Add(time.Minute))
	if r, by, _, err := Choose([]Running{same, same2, out}, "acme/api", 0); err != nil || r.PID != 7 || by != ChosenRepo {
		t.Errorf("two inside: %d %s %v", r.PID, by, err)
	}
	// The same last input: the later start, then the larger pid.
	x := running(1, 1, "", false, "", true, t0)
	y := running(2, 1, "", false, "", true, t0)
	x.started, y.started = t0.Add(time.Second), t0
	if r, _, _, _ := Choose([]Running{y, x}, "acme/api", 0); r.PID != 1 {
		t.Errorf("later start: %d", r.PID)
	}
	// The order of the list does not matter.
	for _, l := range [][]Running{{x, y, same2}, {same2, y, x}, {y, same2, x}} {
		if r, _, _, _ := Choose(l, "acme/api", 0); r.PID != 7 {
			t.Errorf("order: %d", r.PID)
		}
	}
	// Only TUIs that take none: refused (2), not "not running".
	fail("all off", []Running{off, running(9, 9, "", false, "", false, t0)}, "acme/api", 0, 2)
	// Only other repositories' and named: not running (3), though one takes none.
	fail("others", []Running{running(1, 1, "", true, "acme/web", false, t0), b}, "acme/api", 0, 3)
	// SortByUse puts the last used first.
	list := []Running{y, same2, x}
	SortByUse(list)
	if list[0].PID != 7 || list[1].PID != 1 || list[2].PID != 2 {
		t.Errorf("SortByUse: %d %d %d", list[0].PID, list[1].PID, list[2].PID)
	}
}

// A folder with a newline or a tab would break the lines and columns of `--list` (a row
// that is not a TUI's): an answer with one is not taken (design.md 3.3, 8 章).
func TestAttackFolderLineBreak(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for _, folder := range []string{"/w\nx", "/w\tx", "/w\rx"} {
		in := &Info{PID: 10, PPID: 9, Home: testHome, StartedAt: now.Format(time.RFC3339),
			LastInputAt: now.Format(time.RFC3339), Folder: folder}
		if _, ok := checkInfo(in, testHome, 10, "", 0, now); ok {
			t.Errorf("folder %q was taken", folder)
		}
	}
}

// The peer's pid is read while the peer is still there: a TUI closes its end at once after
// its answer, and a pid asked after that (macOS: LOCAL_PEERPID) is not known, which would
// leave the check of design.md 3.3 (the peer's pid is info.pid) never made.
func TestAttackPeerPIDChecked(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	in := atGoodInfo("pp")
	in.PID = os.Getpid() + 1                                     // (this process answers, and says it is another)
	atListen(t, dir, laneSock(dir, "pp"), atSay(atInfoLine(in))) // closes after its answer, as the TUI does
	if r, err := ByLane(context.Background(), dir, "pp", testHome); err == nil {
		t.Errorf("ByName took an answer of another pid than the peer's: %d", r.PID)
	}
	pin := atGoodInfo("")
	pin.PID = os.Getppid()
	atListen(t, dir, pidSock(dir, os.Getppid()), atSay(atInfoLine(pin)))
	for _, r := range List(context.Background(), dir, testHome) {
		t.Errorf("List took %d (the peer is %d)", r.PID, os.Getpid())
	}
}

// The corners of the answer's check (design.md 3.3): the minute ahead, the 1024 bytes.
func TestAttackCheckInfoEdges(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0).UTC()
	in := func(f func(*Info)) *Info {
		i := &Info{PID: 10, PPID: 9, Home: testHome, StartedAt: now.Format(time.RFC3339), LastInputAt: now.Format(time.RFC3339), Folder: "/w"}
		f(i)
		return i
	}
	ok := func(name string, i *Info, pid int, key string, peer int, want bool) {
		t.Helper()
		if _, got := checkInfo(i, testHome, pid, key, peer, now); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	ok("59s ahead", in(func(i *Info) { i.LastInputAt = now.Add(59 * time.Second).Format(time.RFC3339) }), 10, "", 0, true)
	ok("60s ahead", in(func(i *Info) { i.LastInputAt = now.Add(60 * time.Second).Format(time.RFC3339) }), 10, "", 0, false)
	ok("in another zone", in(func(i *Info) { i.StartedAt = now.In(time.FixedZone("x", 9*3600)).Format(time.RFC3339) }), 10, "", 0, true)
	ok("a zone that is ahead", in(func(i *Info) {
		i.StartedAt = now.Add(2 * time.Minute).In(time.FixedZone("x", 9*3600)).Format(time.RFC3339)
	}), 10, "", 0, false)
	ok("a long time ago", in(func(i *Info) { i.StartedAt = "1999-01-01T00:00:00Z" }), 10, "", 0, true)
	ok("a date only", in(func(i *Info) { i.StartedAt = "2026-12-18" }), 10, "", 0, false)
	ok("empty time", in(func(i *Info) { i.LastInputAt = "" }), 10, "", 0, false)
	ok("1024 bytes of folder", in(func(i *Info) { i.Folder = "/" + strings.Repeat("x", folderMax-1) }), 10, "", 0, true)
	ok("1025 bytes of folder", in(func(i *Info) { i.Folder = "/" + strings.Repeat("x", folderMax) }), 10, "", 0, false)
	ok("root folder", in(func(i *Info) { i.Folder = "/" }), 10, "", 0, true)
	ok("empty folder", in(func(i *Info) { i.Folder = "" }), 10, "", 0, false)
	ok("tag character", in(func(i *Info) { i.Folder = "/w\U000e0041" }), 10, "", 0, false)
	ok("negative pid", in(func(i *Info) { i.PID = -10 }), -10, "", 0, false)
	ok("pid of the peer", in(func(*Info) {}), 10, "", 10, true)
	ok("another peer", in(func(*Info) {}), 10, "", 11, false)
	ok("nil", nil, 10, "", 0, false)
	ok("name of 64", in(func(i *Info) { i.Lane = strings.Repeat("a", 64) }), 0, LaneKey(strings.Repeat("a", 64)), 0, true)
	ok("name of 65", in(func(i *Info) { i.Lane = strings.Repeat("a", 65) }), 0, LaneKey(strings.Repeat("a", 65)), 0, false)
	ok("empty name on a named socket", in(func(*Info) {}), 0, LaneKey(""), 0, false)
	ok("another case of the name", in(func(i *Info) { i.Lane = "Prj" }), 0, LaneKey("prj"), 0, false)
	ok("scope with a space", in(func(i *Info) { i.Scope = "acme /api" }), 10, "", 0, false)
	ok("home of another case", in(func(i *Info) { i.Home = strings.ToUpper(testHome) }), 10, "", 0, false)
}
