//go:build linux || darwin

package tuiopen

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// List finds the TUIs that answer, and ByName and Send reach them.
func TestListByNameSend(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	d := &fakeDesk{state: StateHeld}
	startServer(t, dir, self(""), &fakeDesk{}, defaultTiming)
	startServer(t, dir, self("prj"), d, defaultTiming)
	ctx := context.Background()
	list := List(ctx, dir, testHome)
	if len(list) != 2 {
		t.Fatalf("List = %+v", list)
	}
	if got := List(ctx, dir, "another home"); len(got) != 0 {
		t.Errorf("another home: %+v", got)
	}
	r, err := ByLane(ctx, dir, "prj", testHome)
	if err != nil || r.Lane != "prj" {
		t.Fatalf("ByName = %+v, %v", r, err)
	}
	state, _, err := Send(ctx, r, Place{Target: "acme/api#42", Approval: true}, "mcp:claude")
	if err != nil || state != StateHeld {
		t.Errorf("Send = %q, %v", state, err)
	}
	if n, _, _ := d.counts(); n != 1 {
		t.Errorf("delivered %d", n)
	}
	// The TUI's refusal: refused, its mark in snake_case.
	d.mu.Lock()
	d.refusal = RefOtherRepo
	d.mu.Unlock()
	_, _, err = Send(ctx, r, Place{Target: "acme/api#42", Approval: false}, "cli")
	var f *Failure
	if !errors.As(err, &f) || f.Code != 2 || f.Reason != ReasonRefused || f.Detail != "other_repo" || f.Running == nil {
		t.Errorf("refused = %v", err)
	}
	if _, err := ByLane(ctx, dir, "prj", "another home"); !errors.As(err, &f) || f.Reason != ReasonOtherHome || f.Code != 3 {
		t.Errorf("other home = %v", err)
	}
}

// ByName: none (3), a lock held with no socket answering (2), another name answering (3).
func TestByNameFailures(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	ctx := context.Background()
	var f *Failure
	if _, err := ByLane(ctx, dir, "none", testHome); !errors.As(err, &f) || f.Code != 3 || f.Reason != ReasonNotRunning {
		t.Errorf("none = %v", err)
	}
	srv := startServer(t, dir, self("a"), &fakeDesk{}, defaultTiming)
	// Its socket moved to b's name: b's answers with a.
	if err := os.Rename(srv.path, laneSock(dir, "b")); err != nil {
		t.Fatal(err)
	}
	if _, err := ByLane(ctx, dir, "b", testHome); !errors.As(err, &f) || f.Code != 3 || f.Reason != ReasonLaneMismatch {
		t.Errorf("mismatch = %v", err)
	}
	// c's lock is held, with no socket: not answering.
	f2, err := os.OpenFile(laneLock(dir, "c"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f2.Close()
	if err := syscall.Flock(int(f2.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := ByLane(ctx, dir, "c", testHome); !errors.As(err, &f) || f.Code != 2 || f.Reason != ReasonNotAnswering {
		t.Errorf("not answering = %v", err)
	}
	if d := time.Since(start); d < 2*lockTryGap {
		t.Errorf("not tried again: %v", d)
	}
}

// What List leaves and removes (design.md 2.3).
func TestListCleansUp(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	dead := filepath.Join(dir, "2147483646.sock") // no such process
	mine := pidSock(dir, os.Getpid())             // a process that is there
	named := filepath.Join(dir, "l-"+LaneKey("x")+".sock")
	for _, p := range []string{dead, mine, named} {
		ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: p, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		ln.SetUnlinkOnClose(false)
		ln.Close()
	}
	file := filepath.Join(dir, "12345.sock")
	other := filepath.Join(dir, "notes.txt")
	for _, p := range []string{file, other} {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := List(context.Background(), dir, testHome); len(got) != 0 {
		t.Errorf("List = %+v", got)
	}
	if _, err := os.Lstat(dead); err == nil {
		t.Error("the dead pid's socket is left")
	}
	for _, p := range []string{mine, named, file, other} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s removed", filepath.Base(p))
		}
	}
}

// List reads 128 sockets at most and keeps 32 TUIs; it stops after a second.
func TestListLimits(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	// 40 sockets that answer forever slowly: the reading ends within the second.
	for i := range 40 {
		p := filepath.Join(dir, strconv.Itoa(1000000+i)+".sock")
		ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: p, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				t.Cleanup(func() { c.Close() })
			}
		}()
	}
	start := time.Now()
	if got := List(context.Background(), dir, testHome); len(got) != 0 {
		t.Errorf("List = %d", len(got))
	}
	if d := time.Since(start); d > listWait+500*time.Millisecond {
		t.Errorf("List took %v", d)
	}
}

func TestCheckInfo(t *testing.T) {
	t.Parallel()
	now := time.Now()
	good := func() *Info {
		return &Info{PID: 10, PPID: 9, Home: testHome, StartedAt: now.Format(time.RFC3339), LastInputAt: now.Format(time.RFC3339),
			Folder: "/w", Scope: "acme/api"}
	}
	if _, ok := checkInfo(good(), testHome, 10, "", 0, now); !ok {
		t.Fatal("good refused")
	}
	bad := map[string]func(*Info) (pid int, key string, peer int){
		"pid differs":      func(*Info) (int, string, int) { return 11, "", 0 },
		"peer pid differs": func(*Info) (int, string, int) { return 10, "", 12 },
		"named on pid":     func(i *Info) (int, string, int) { i.Lane = "x"; return 10, "", 0 },
		"key differs":      func(i *Info) (int, string, int) { i.Lane = "x"; return 0, LaneKey("y"), 0 },
		"bad name":         func(i *Info) (int, string, int) { i.Lane = "a b"; return 0, LaneKey("a b"), 0 },
		"home":             func(i *Info) (int, string, int) { i.Home = "x"; return 10, "", 0 },
		"ahead": func(i *Info) (int, string, int) {
			i.LastInputAt = now.Add(time.Hour).Format(time.RFC3339)
			return 10, "", 0
		},
		"started ahead": func(i *Info) (int, string, int) {
			i.StartedAt = now.Add(2 * time.Minute).Format(time.RFC3339)
			return 10, "", 0
		},
		"not a time":  func(i *Info) (int, string, int) { i.StartedAt = "yesterday"; return 10, "", 0 },
		"relative":    func(i *Info) (int, string, int) { i.Folder = "w"; return 10, "", 0 },
		"long folder": func(i *Info) (int, string, int) { i.Folder = "/" + strings.Repeat("x", folderMax); return 10, "", 0 },
		"escape":      func(i *Info) (int, string, int) { i.Folder = "/w\x1b[31m"; return 10, "", 0 },
		"scope":       func(i *Info) (int, string, int) { i.Scope = "acme"; return 10, "", 0 },
		"ppid":        func(i *Info) (int, string, int) { i.PPID = 0; return 10, "", 0 },
	}
	for name, f := range bad {
		in := good()
		pid, key, peer := f(in)
		if _, ok := checkInfo(in, testHome, pid, key, peer, now); ok {
			t.Errorf("%s taken", name)
		}
	}
	in := good()
	in.Lane = "prj"
	if _, ok := checkInfo(in, testHome, 0, LaneKey("prj"), 10, now); !ok {
		t.Error("named refused")
	}
}

func running(pid, ppid int, name string, inside bool, scope string, accepts bool, last time.Time) Running {
	return Running{Info: Info{PID: pid, PPID: ppid, Lane: name, Inside: inside, Scope: scope, Accepts: accepts}, last: last, started: last}
}

// The choice with no name (design.md 4.1).
func TestChoose(t *testing.T) {
	t.Parallel()
	t0 := time.Now()
	a := running(1, 100, "", false, "", true, t0)
	b := running(2, 200, "", true, "acme/api", true, t0.Add(-time.Hour))
	c := running(3, 300, "", false, "", true, t0.Add(time.Second))
	other := running(4, 400, "", true, "acme/web", true, t0.Add(time.Hour))
	named := running(5, 200, "prj", false, "", true, t0.Add(time.Hour))
	off := running(6, 600, "", false, "", false, t0.Add(time.Hour))
	check := func(name string, list []Running, to, want int, by string, code int) {
		t.Helper()
		r, gotBy, _, err := Choose(list, "ACME/api", to)
		var f *Failure
		switch {
		case code != 0:
			if !errors.As(err, &f) || f.Code != code {
				t.Errorf("%s: %v, want code %d", name, err, code)
			}
		case err != nil || r.PID != want || gotBy != by:
			t.Errorf("%s = %d %s %v, want %d %s", name, r.PID, gotBy, err, want, by)
		}
	}
	check("only", []Running{a, other, named}, 0, 1, ChosenOnly, 0)
	check("repo", []Running{a, b, c}, 0, 2, ChosenRepo, 0)
	check("recent", []Running{a, c}, 0, 3, ChosenRecent, 0)
	check("to pid", []Running{a, named}, 5, 5, ChosenTo, 0)
	check("to ppid", []Running{a, c}, 300, 3, ChosenTo, 0)
	check("to ppid twice", []Running{b, named}, 200, 0, "", 3)
	check("to none", []Running{a}, 77, 0, "", 3)
	check("off only", []Running{off, other}, 0, 0, "", 2)
	check("none", []Running{other, named}, 0, 0, "", 3)
	// The same last use: the start, then the pid.
	x, y := running(7, 1, "", false, "", true, t0), running(8, 1, "", false, "", true, t0)
	check("pid", []Running{x, y}, 0, 8, ChosenRecent, 0)
}
