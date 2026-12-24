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
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// `yugao tui quit`'s way (#308, openspec/changes/archive/2026-12-24-tui-quit design.md 2・4・5 章).

func quitLine(more string) string {
	return fmt.Sprintf(`{"v":1,"op":"quit","home":%q,"until":%d%s}`, testHome, time.Now().Add(time.Second).UnixMilli(), more)
}

// shortQuit are Quit's waits, short.
var shortQuit = quitWaits{until: 100 * time.Millisecond, answer: 300 * time.Millisecond,
	end: 300 * time.Millisecond, lane: 100 * time.Millisecond, gap: 20 * time.Millisecond}

// closeHeld is a timing whose held connections end with the test, not with the process.
func closeHeld(t *testing.T) timing {
	tm := defaultTiming
	tm.hold = func(c *net.UnixConn) { t.Cleanup(func() { c.Close() }) }
	return tm
}

func TestQuitRequest(t *testing.T) {
	t.Parallel()
	d := &fakeDesk{}
	srv := startServer(t, sockDir(t), self(""), d, closeHeld(t))
	now := time.Now()
	for name, line := range map[string]string{
		"no until":       `{"v":1,"op":"quit","home":"` + testHome + `"}`,
		"until 0":        `{"v":1,"op":"quit","home":"` + testHome + `","until":0}`,
		"until negative": `{"v":1,"op":"quit","home":"` + testHome + `","until":-1}`,
		"until text":     `{"v":1,"op":"quit","home":"` + testHome + `","until":"1"}`,
		"too far ahead":  fmt.Sprintf(`{"v":1,"op":"quit","home":%q,"until":%d}`, testHome, now.Add(time.Minute).UnixMilli()),
		"far too far":    `{"v":1,"op":"quit","home":"` + testHome + `","until":9223372036854775807}`,
		"a target":       quitLine(`,"target":"acme/api#1"`),
		"from":           quitLine(`,"from":"cli"`),
		"why":            quitLine(`,"why":true`),
		"a key unknown":  quitLine(`,"force":true`),
		"v 2":            strings.Replace(quitLine(""), `"v":1`, `"v":2`, 1),
		"info's until":   strings.Replace(quitLine(""), `"quit"`, `"info"`, 1),
		"where's until":  strings.Replace(quitLine(""), `"quit"`, `"where"`, 1),
		"status' until":  strings.Replace(quitLine(""), `"quit"`, `"status"`, 1),
		"open's until":   strings.Replace(quitLine(`,"from":"cli","target":"acme/api#1"`), `"quit"`, `"open"`, 1),
	} {
		if got := raw(t, srv.path, line, true); got != `{"error":"bad request"}` {
			t.Errorf("%s: %s", name, got)
		}
	}
	if got := raw(t, srv.path, strings.Replace(quitLine(""), testHome, strings.Repeat("f", 32), 1), true); got != `{"error":"other home"}` {
		t.Errorf("another home: %s", got)
	}
	if len(d.untils) != 0 || len(d.got) != 0 {
		t.Fatalf("the TUI was asked: %v %v", d.untils, d.got)
	}
	// What it stays for, and a word not known is not passed on. Not counted: more than 10.
	for why, want := range map[string]string{
		ActivityWriting: `{"state":"kept","why":"writing"}`, ActivityBusy: `{"state":"kept","why":"busy"}`,
		QuitRecentInput: `{"state":"kept","why":"recent_input"}`, QuitNotAnswering: `{"state":"kept","why":"not_answering"}`,
		"": `{"state":"kept"}`, "x\x1b[31m": `{"state":"kept"}`, QuitOff: `{"state":"kept"}`,
	} {
		d.mu.Lock()
		d.quit = func(time.Time) (bool, string) { return false, why }
		d.mu.Unlock()
		for range 3 {
			if got := raw(t, srv.path, quitLine(""), true); got != want {
				t.Errorf("%q: %s", why, got)
			}
		}
	}
	if u := d.untils[0]; u.Before(now) || u.After(now.Add(quitUntilMax)) {
		t.Errorf("until %v", u)
	}
}

// remote_open = false refuses it, and the TUI is not asked.
func TestQuitOff(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	s := self("")
	s.Accepts = false
	d := &fakeDesk{}
	startServer(t, dir, s, d, defaultTiming)
	list := List(context.Background(), dir, testHome)
	if len(list) != 1 {
		t.Fatalf("list %v", list)
	}
	out, err := quitWith(context.Background(), list[0], shortQuit)
	if err != nil || out != (readmodel.TUIQuit{V: 1, State: QuitKept, Reason: QuitOff, PID: os.Getpid()}) || len(d.untils) != 0 {
		t.Errorf("%+v %v, asked %d", out, err, len(d.untils))
	}
}

// The connection answered closing outlasts Close: only the process's end ends it.
func TestQuitHeldPastClose(t *testing.T) {
	t.Parallel()
	d := &fakeDesk{quit: func(time.Time) (bool, string) { return true, "" }}
	srv := startServer(t, sockDir(t), self(""), d, closeHeld(t))
	c, err := net.Dial("unix", srv.path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintln(c, quitLine(""))
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if got, err := bufio.NewReader(c).ReadString('\n'); got != `{"state":"closing"}`+"\n" {
		t.Fatalf("%q %v", got, err)
	}
	closed := make(chan struct{})
	go func() { srv.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("Close waits for the connection held")
	}
	_ = c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	var ne net.Error
	if _, err := c.Read(make([]byte, 1)); !errors.As(err, &ne) || !ne.Timeout() {
		t.Errorf("the connection ended with Close: %v", err)
	}
}

// What Quit makes of the answers, a hostile one too.
func TestQuitAnswers(t *testing.T) {
	t.Parallel()
	pid := os.Getpid()
	kept := func(reason string) readmodel.TUIQuit {
		return readmodel.TUIQuit{V: 1, State: QuitKept, Reason: reason, PID: pid}
	}
	for name, c := range map[string]struct {
		says string
		want readmodel.TUIQuit // (V 0: an error)
	}{
		"writing":         {`{"state":"kept","why":"writing"}` + "\n", kept("writing")},
		"mute":            {`{"state":"kept","why":"not_answering"}` + "\n", kept("not_answering")},
		"no why":          {`{"state":"kept"}` + "\n", kept("")},
		"why not known":   {`{"state":"kept","why":"\u001b[31mx"}` + "\n", kept("")},
		"why of others":   {`{"state":"kept","why":"ambiguous"}` + "\n", kept("")},
		"a key not known": {`{"state":"kept","why":"busy","more":1}` + "\n", kept("busy")},
		"old":             {`{"error":"bad request"}` + "\n", kept("old_tui")},
		"off":             {`{"error":"off"}` + "\n", kept("off")},
		"other home":      {`{"error":"other home"}` + "\n", readmodel.TUIQuit{V: 1, State: QuitNotRunning, Reason: ReasonOtherHome}},
		"error not known": {`{"error":"\u001b[31mx"}` + "\n", readmodel.TUIQuit{}},
		"both":            {`{"error":"off","state":"closing"}` + "\n", readmodel.TUIQuit{}},
		"opened":          {`{"state":"opened"}` + "\n", readmodel.TUIQuit{}},
		"empty":           {`{}` + "\n", readmodel.TUIQuit{}},
		"not JSON":        {"x\n", readmodel.TUIQuit{}},
		"half a line":     {`{"state":"closing"}`, readmodel.TUIQuit{}},
		"too long":        {strings.Repeat(" ", maxAnswer+1) + "\n", readmodel.TUIQuit{}},
		"closing, ended":  {`{"state":"closing"}` + "\n", readmodel.TUIQuit{V: 1, State: QuitClosed, PID: pid}},
		"cut twice":       {"", kept("not_answering")},
	} {
		dir := sockDir(t)
		path := pidSock(dir, pid)
		atListen(t, dir, path, atSay(c.says))
		out, err := quitWith(context.Background(), atRunning(dir, path), shortQuit)
		if out != c.want || (err != nil) != (c.want.V == 0) {
			t.Errorf("%s: %+v %v", name, out, err)
		}
		if err != nil && strings.Contains(err.Error(), "\x1b") {
			t.Errorf("%s: what it said is in the error: %q", name, err)
		}
	}
}

func TestQuitConnections(t *testing.T) {
	t.Parallel()
	pid := os.Getpid()
	try := func(name string, h func(net.Conn), r func(*Running), want string) {
		t.Helper()
		dir := sockDir(t)
		path := pidSock(dir, pid)
		var asked atomic.Int32
		if h != nil {
			atListen(t, dir, path, func(c net.Conn) {
				if h == nil {
					return
				}
				asked.Add(1)
				h(c)
			})
		}
		run := atRunning(dir, path)
		if r != nil {
			r(&run)
		}
		start := time.Now()
		out, err := quitWith(context.Background(), run, shortQuit)
		if got := out.State + "/" + out.Reason; err != nil || got != want {
			t.Errorf("%s: %s %v, want %s", name, got, err, want)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%s: took %v", name, d)
		}
	}
	try("no socket", nil, nil, "not_running/")
	try("mute", atMute, nil, "kept/not_answering")
	// It answered closing and does not end.
	try("closing on", func(c net.Conn) {
		_, _ = bufio.NewReader(c).ReadString('\n')
		fmt.Fprintln(c, `{"state":"closing"}`)
	}, nil, "closing/")
	// Cut once, then answered.
	var n atomic.Int32
	try("cut once", func(c net.Conn) {
		if n.Add(1) == 1 {
			c.Close()
			return
		}
		atSay(`{"state":"kept","why":"busy"}` + "\n")(c)
	}, nil, "kept/busy")
	// Another process's TUI took the place: nothing is sent to it.
	var sent atomic.Bool
	try("another took its place", func(c net.Conn) {
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		if s, _ := bufio.NewReader(c).ReadString('\n'); s != "" {
			sent.Store(true)
		}
	}, func(r *Running) { r.PID = 1 }, "not_running/")
	if sent.Load() {
		t.Error("the request was sent to another TUI")
	}
	// Stopped by the caller while the TUI ends.
	dir := sockDir(t)
	path := pidSock(dir, pid)
	atListen(t, dir, path, func(c net.Conn) {
		_, _ = bufio.NewReader(c).ReadString('\n')
		fmt.Fprintln(c, `{"state":"closing"}`)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	w := shortQuit
	w.end = time.Minute
	if out, err := quitWith(ctx, atRunning(dir, path), w); err == nil || out.State != "" {
		t.Errorf("stopped: %+v %v", out, err)
	}
}

// TestQuitHelperTUI is a TUI's process for TestQuitProcess: once it answered closing it lets
// its lane go, as cmd/yugao does, says LETGO, and ends when its standard input does.
func TestQuitHelperTUI(t *testing.T) {
	dir := os.Getenv("YUGAO_TEST_QUIT_DIR")
	if dir == "" {
		t.Skip("helper process")
	}
	end := make(chan struct{})
	d := &fakeDesk{quit: func(time.Time) (bool, string) { close(end); return true, "" }}
	srv, err := Serve(context.Background(), dir, self(os.Getenv("YUGAO_TEST_QUIT_LANE")), d)
	if err != nil {
		fmt.Println("ERR", err)
		os.Exit(3)
	}
	fmt.Println("READY")
	select {
	case <-end:
	case <-time.After(time.Minute):
		os.Exit(4)
	}
	srv.Close()
	// A connection nothing holds is closed by its finalizer: it has run once those of what
	// was dropped after it have, twice over.
	for range 2 {
		ran := make(chan struct{})
		runtime.SetFinalizer(new([16]byte), func(*[16]byte) { close(ran) })
		await.Until(t, "a finalizer", func() bool {
			runtime.GC()
			select {
			case <-ran:
				return true
			default:
				return false
			}
		})
	}
	fmt.Println("LETGO")
	_, _ = io.Copy(io.Discard, os.Stdin)
	os.Exit(0)
}

// quitTUI is a process of quitHelper.
type quitTUI struct {
	pid int
	out *bufio.Scanner
	end func() // lets it end
}

// says waits until the process says word.
func (q quitTUI) says(t *testing.T, word string) {
	t.Helper()
	for q.out.Scan() {
		if strings.Contains(q.out.Text(), word) {
			return
		}
		if strings.Contains(q.out.Text(), "ERR") {
			t.Fatal(q.out.Text())
		}
	}
	t.Fatalf("the helper ended without %s", word)
}

// quitHelper starts a TUI's process of lane, which ends once it was asked to and end is
// called (or with the test).
func quitHelper(t *testing.T, dir, lane string) quitTUI {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestQuitHelperTUI$", "-test.count=1")
	cmd.Env = append(os.Environ(), "YUGAO_TEST_QUIT_DIR="+dir, "YUGAO_TEST_QUIT_LANE="+lane)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	q := quitTUI{pid: cmd.Process.Pid, out: bufio.NewScanner(out), end: func() { in.Close() }}
	q.says(t, "READY")
	return q
}

// closed is said once the process is gone and the lane free: the same lane can be taken at
// once, again and again.
func TestQuitProcess(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	for range 3 {
		tui := quitHelper(t, dir, "prj")
		r, out, ok, err := QuitLane(context.Background(), dir, "prj", testHome)
		if !ok || err != nil || r.PID != tui.pid {
			t.Fatalf("%+v %+v %v", r, out, err)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			out, err = Quit(context.Background(), r)
		}()
		// The lane is free, and only the process is left: Quit waits for its end.
		tui.says(t, "LETGO")
		await.Until(t, "Quit waits for the process's end", func() bool {
			select {
			case <-done:
				t.Fatalf("said %+v (%v) before the process ended", out, err)
				return true
			default:
				return await.Blocked("tuiopen.ended(", "tuiopen.TestQuitProcess")
			}
		})
		tui.end()
		await.Closed(t, "Quit's answer", done)
		if err != nil || out != (readmodel.TUIQuit{V: 1, State: QuitClosed, PID: r.PID, Lane: "prj"}) {
			t.Fatalf("%+v %v", out, err)
		}
		srv, err := Serve(context.Background(), dir, self("prj"), &fakeDesk{})
		if err != nil {
			t.Fatalf("the lane is not free: %v", err)
		}
		srv.Close()
	}
	// With no lane; one that takes too long is closing, and its socket is gone meanwhile.
	quitHelper(t, dir, "")
	list := List(context.Background(), dir, testHome)
	if len(list) != 1 {
		t.Fatalf("list %+v", list)
	}
	if out, err := quitWith(context.Background(), list[0], shortQuit); err != nil || out.State != QuitClosing || out.PID != list[0].PID {
		t.Errorf("slow to end: %+v %v", out, err)
	}
}

func TestQuitLane(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	at := func(h func(net.Conn)) (string, string) {
		dir := sockDir(t)
		if h != nil {
			atListen(t, dir, laneSock(dir, "prj"), h)
		}
		_, out, ok, err := QuitLane(ctx, dir, "prj", testHome)
		if ok || err != nil || out.Lane != "prj" || out.V != 1 {
			t.Errorf("%+v %v %v", out, ok, err)
		}
		return out.State, out.Reason
	}
	other := atGoodInfo("other")
	home := atGoodInfo("prj")
	home.Home = strings.Repeat("f", 32)
	for name, c := range map[string]struct {
		h             func(net.Conn)
		state, reason string
	}{
		"none":          {nil, QuitNotRunning, ""},
		"another lane":  {atSay(atInfoLine(other)), QuitNotRunning, ReasonLaneMismatch},
		"another home":  {atSay(atInfoLine(home)), QuitNotRunning, ReasonOtherHome},
		"other home":    {atSay(`{"error":"other home"}` + "\n"), QuitNotRunning, ReasonOtherHome},
		"mute":          {atMute, QuitKept, QuitNotAnswering},
		"cut each time": {atSay(""), QuitKept, QuitNotAnswering},
	} {
		if state, reason := at(c.h); state != c.state || reason != c.reason {
			t.Errorf("%s: %s/%s", name, state, reason)
		}
	}
	var n atomic.Int32
	dir := sockDir(t)
	atListen(t, dir, laneSock(dir, "prj"), func(c net.Conn) {
		if n.Add(1) == 1 {
			c.Close()
			return
		}
		atSay(atInfoLine(atGoodInfo("prj")))(c)
	})
	if r, _, ok, err := QuitLane(ctx, dir, "prj", testHome); !ok || err != nil || r.Lane != "prj" {
		t.Errorf("cut once: %+v %v %v", r, ok, err)
	}
	dir = sockDir(t)
	atListen(t, dir, laneSock(dir, "prj"), atSay("x\n"))
	if _, _, ok, err := QuitLane(ctx, dir, "prj", testHome); ok || err == nil {
		t.Error("an answer not of the form is no error")
	}
}

// The TUIs that do not answer are counted; a socket nobody listens on, another home's and
// the ones listed are not.
func TestQuitSilent(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	alive := func() int { // a process of its own that is there
		cmd := exec.Command("sleep", "60")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		return cmd.Process.Pid
	}
	mute, junk, cut, refused, others, listed := alive(), alive(), alive(), alive(), alive(), alive()
	atListen(t, dir, pidSock(dir, mute), atMute)
	atListen(t, dir, pidSock(dir, junk), atSay("x\n"))
	atListen(t, dir, pidSock(dir, cut), atSay(""))
	atListen(t, dir, pidSock(dir, others), atSay(`{"error":"other home"}`+"\n"))
	atListen(t, dir, pidSock(dir, listed), atMute)
	atListen(t, dir, laneSock(dir, "prj"), atMute) // (a lane's is not one of them)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: pidSock(dir, refused), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	ln.Close()
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	atListen(t, dir, pidSock(dir, gone.Process.Pid), atMute)
	list := []Running{{Info: Info{PID: listed}}}
	want := []int{mute, junk, cut}
	slices.Sort(want)
	start := time.Now()
	if got := Silent(context.Background(), dir, testHome, list); !slices.Equal(got, want) {
		t.Errorf("silent %v, want %v (refused %d, others %d, gone %d)", got, want, refused, others, gone.Process.Pid)
	}
	if d := time.Since(start); d > listWait+2*time.Second {
		t.Errorf("took %v", d)
	}
	// With no time to ask, what is there is counted.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := Silent(ctx, dir, testHome, list); !slices.Contains(got, others) || !slices.Contains(got, mute) {
		t.Errorf("no time: %v", got)
	}
	if got := Silent(context.Background(), filepath.Join(dir, "none"), testHome, nil); got != nil {
		t.Errorf("no folder: %v", got)
	}
}

func TestQuitChoose(t *testing.T) {
	t.Parallel()
	tui := func(pid, ppid int, lane string, accepts bool) Running {
		return Running{Info: Info{PID: pid, PPID: ppid, Lane: lane, Accepts: accepts}}
	}
	a, b, lane, off := tui(10, 1, "", true), tui(20, 2, "", true), tui(30, 3, "prj", true), tui(40, 4, "", false)
	for name, c := range map[string]struct {
		list   []Running
		silent []int
		to     int
		want   string // the pid chosen, or state/reason/pid/candidates
	}{
		"none":                 {nil, nil, 0, "not_running//0/0"},
		"only a lane's":        {[]Running{lane}, nil, 0, "not_running//0/0"},
		"one":                  {[]Running{a, lane, off}, nil, 0, "10"},
		"two":                  {[]Running{a, b}, nil, 0, "kept/ambiguous/0/2"},
		"one and a silent":     {[]Running{a}, []int{9}, 0, "kept/ambiguous/0/2"},
		"a silent":             {[]Running{lane}, []int{9}, 0, "kept/not_answering/9/0"},
		"a silent and off":     {[]Running{off}, []int{9}, 0, "kept/not_answering/9/0"},
		"two silent":           {nil, []int{8, 9}, 0, "kept/ambiguous/0/2"},
		"off":                  {[]Running{off, lane}, nil, 0, "kept/off/0/0"},
		"to its pid":           {[]Running{a, b}, nil, 20, "20"},
		"to its parent":        {[]Running{a, b}, nil, 1, "10"},
		"to a lane's":          {[]Running{a, lane}, nil, 30, "30"},
		"to one off":           {[]Running{a, off}, nil, 40, "40"},
		"to nobody":            {[]Running{a, b}, nil, 5, "not_running//0/0"},
		"to a silent":          {[]Running{a}, []int{9}, 9, "kept/not_answering/9/0"},
		"to a parent of two":   {[]Running{a, tui(11, 1, "", true)}, nil, 1, "kept/ambiguous/0/2"},
		"to one, others there": {[]Running{a, b}, []int{9}, 10, "10"},
		"to a silent's child":  {[]Running{tui(12, 9, "", true)}, []int{9}, 9, "kept/not_answering/9/0"},
	} {
		r, out, ok := ChooseQuit(c.list, c.silent, c.to)
		got := fmt.Sprintf("%s/%s/%d/%d", out.State, out.Reason, out.PID, out.Candidates)
		if ok {
			got = strconv.Itoa(r.PID)
		}
		if got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}
