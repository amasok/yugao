//go:build linux || darwin

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/localsock"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/tuiopen"
	"github.com/amasok/yugao/internal/xdg"
)

// The attacks on `yugao tui open` and `yugao tui --lane` (tui-open design.md 2.2・5 章):
// exit codes, --json, and what a hostile socket or argument can put on the terminal.

// atDesk records what the TUI was given.
type atDesk struct {
	mu             sync.Mutex
	state, refusal string
	targets, froms []string
	approvals      []bool
	places         []tuiopen.Place
}

func (d *atDesk) Deliver(p tuiopen.Place, from string, _ time.Time) (string, string, string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.targets, d.froms, d.approvals = append(d.targets, p.Target), append(d.froms, from), append(d.approvals, p.Approval)
	d.places = append(d.places, p)
	if d.state == "" && d.refusal == "" {
		return tuiopen.StateOpened, "", ""
	}
	return d.state, "", d.refusal
}
func (*atDesk) Info() (bool, string, time.Time) { return false, "", time.Time{} }
func (*atDesk) Where() []string                 { return nil }
func (*atDesk) Activity() string                { return tuiopen.ActivityIdle }
func (*atDesk) Quit(time.Time) (bool, string)   { return false, "" }
func (*atDesk) Remade(string)                   {}
func (*atDesk) GaveUp(string)                   {}

// atServe serves a TUI of e that accepts opens (or none), named name ("" none).
func atServe(t *testing.T, e env.Env, name string, accepts bool, d tuiopen.Desk) {
	t.Helper()
	self := tuiopen.Self{PID: os.Getpid(), PPID: os.Getppid(), Lane: name, Accepts: accepts, Home: localsock.HomeMark(e),
		Folder: "/tmp", Started: time.Now().Add(-time.Minute)}
	srv, err := tuiopen.Serve(context.Background(), tuiopen.Dir(xdg.StateDir(e)), self, d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
}

func atOneLine(t *testing.T, label, s string) {
	t.Helper()
	if strings.Count(strings.TrimSuffix(s, "\n"), "\n") != 0 || strings.ContainsAny(s, "\x1b\x07\r") {
		t.Errorf("%s is not one clean line: %q", label, s)
	}
}

// Each refusal of the TUI is exit code 2 with its mark in snake_case, in --json too.
func TestAttackTUIOpenRefusals(t *testing.T) {
	t.Parallel()
	for _, mark := range []string{tuiopen.RefOff, tuiopen.RefTooMany, tuiopen.RefBadTarget, tuiopen.RefOtherRepo,
		tuiopen.RefNotRegistered, tuiopen.RefBadRequest, tuiopen.RefOtherHome} {
		e := tuiOpenEnv(t)
		atServe(t, e, "r", true, &atDesk{refusal: mark})
		out, errOut, code := runTUIOpen(t, e, "--json", "--lane", "r", "acme/api#1")
		var got readmodel.TUIOpened
		want := strings.ReplaceAll(mark, " ", "_")
		if code != 2 || json.Unmarshal([]byte(out), &got) != nil || got.V != 1 || got.Delivered || got.Reason != "refused" ||
			got.Detail != want || got.Lane != "r" || got.PID != os.Getpid() || errOut != "" {
			t.Errorf("%s: %d %q %q", mark, code, out, errOut)
		}
		atOneLine(t, mark+" stdout", out)
		_, errOut, code = runTUIOpen(t, e, "--lane", "r", "acme/api#1")
		if code != 2 || !strings.Contains(errOut, "が断りました: "+mark) {
			t.Errorf("%s text: %d %q", mark, code, errOut)
		}
		atOneLine(t, mark+" stderr", errOut)
	}
}

// A TUI that takes no opens: chosen by no name it is "refused: off" (2), not "not running" (3).
func TestAttackTUIOpenOff(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	atServe(t, e, "", false, &atDesk{})
	out, _, code := runTUIOpen(t, e, "--json", "acme/api#1")
	var got readmodel.TUIOpened
	if code != 2 || json.Unmarshal([]byte(out), &got) != nil || got.Delivered || got.Reason != "refused" || got.Detail != "off" {
		t.Errorf("off: %d %s", code, out)
	}
	if _, errOut, code := runTUIOpen(t, e, "acme/api#1"); code != 2 || !strings.Contains(errOut, "remote_open = false") {
		t.Errorf("off text: %d %q", code, errOut)
	}
}

// --to, --approval and from: what the TUI is given is the place as typed, from "cli", the
// approval as asked.
func TestAttackTUIOpenGiven(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	d := &atDesk{state: tuiopen.StateHeld}
	atServe(t, e, "n", true, d)
	out, _, code := runTUIOpen(t, e, "--json", "--to", itoa(os.Getpid()), "--approval", "acme/api:add-limiter")
	var got readmodel.TUIOpened
	if code != 0 || json.Unmarshal([]byte(out), &got) != nil || !got.Delivered || got.State != "held" || got.ChosenBy != "to" ||
		got.Candidates != 1 || got.Lane != "n" || got.TUI == nil {
		t.Fatalf("--to: %d %s", code, out)
	}
	atOneLine(t, "stdout", out)
	d.mu.Lock()
	if len(d.targets) != 1 || d.targets[0] != "acme/api:add-limiter" || d.froms[0] != "cli" || !d.approvals[0] {
		t.Errorf("given %v %v %v", d.targets, d.froms, d.approvals)
	}
	d.mu.Unlock()
	// Not --to a pid nobody has.
	_, _, code = runTUIOpen(t, e, "--to", "2147480001", "acme/api#1")
	if code != 3 {
		t.Errorf("--to nobody: %d", code)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// A TUI of other folders (another home) is not seen: none runs (3); by name, other_home (3).
func TestAttackTUIOpenOtherHome(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	atServe(t, e, "", true, &atDesk{})
	atServe(t, e, "h", true, &atDesk{})
	vars := map[string]string{}
	for _, kv := range e.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			vars[k] = v
		}
	}
	vars["XDG_CONFIG_HOME"] = filepath.Join(os.TempDir(), "another-config-yugao-test")
	e2 := env.Map(vars)
	if localsock.HomeMark(e2) == localsock.HomeMark(e) {
		t.Skip("the other environment has the same home mark")
	}
	if _, _, code := runTUIOpen(t, e2, "acme/api#1"); code != 3 {
		t.Errorf("no name: %d", code)
	}
	out, _, code := runTUIOpen(t, e2, "--json", "--lane", "h", "acme/api#1")
	var got readmodel.TUIOpened
	if code != 3 || json.Unmarshal([]byte(out), &got) != nil || got.Delivered || got.Reason != "other_home" {
		t.Errorf("by name: %d %s", code, out)
	}
	out, _, code = runTUIOpen(t, e2, "--list", "--json")
	if code != 0 || strings.TrimSpace(out) != `{"v":1,"tuis":[]}` {
		t.Errorf("--list: %d %s", code, out)
	}
}

// A socket that answers nonsense or nothing: exit code 1, nothing on the standard output
// (also with --json), one clean line on the standard error with none of the answer's.
func TestAttackTUIOpenHostileSocket(t *testing.T) {
	t.Parallel()
	for name, answer := range map[string]string{
		"binary": "\x00\x1b[31m\xff\n",
		"mark":   `{"error":"\u001b]0;pwned\u0007 secret"}` + "\n",
		"state":  `{"state":"\u001b[2Jdone"}` + "\n",
		"empty":  "",
		"long":   strings.Repeat("A", 9000) + "\n",
	} {
		e := tuiOpenEnv(t)
		dir := tuiopen.Dir(xdg.StateDir(e))
		if err := tuiopen.EnsureDir(dir); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "l-"+tuiopen.LaneKey("x")+".sock")
		ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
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
				go func() {
					defer c.Close()
					buf := make([]byte, 2048)
					_ = c.SetReadDeadline(time.Now().Add(time.Second))
					_, _ = c.Read(buf)
					_, _ = c.Write([]byte(answer))
				}()
			}
		}()
		for _, args := range [][]string{{"--lane", "x", "acme/api#1"}, {"--json", "--lane", "x", "acme/api#1"}} {
			out, errOut, code := runTUIOpen(t, e, args...)
			if code != 1 || out != "" {
				t.Errorf("%s %v: %d %q", name, args, code, out)
			}
			atOneLine(t, name+" stderr", errOut)
			if strings.Contains(errOut, "pwned") || strings.Contains(errOut, "secret") || strings.Contains(errOut, "AAAA") {
				t.Errorf("%s: the answer is on the terminal: %q", name, errOut)
			}
		}
	}
}

// Arguments that are hostile are refused with 2 on one clean line, nothing on the standard
// output, and nothing is dialled.
func TestAttackTUIOpenHostileArgs(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	d := &atDesk{}
	atServe(t, e, "", true, d)
	for _, args := range [][]string{
		{"acme/api:\x1b[31mred"}, {"acme/api:a\nb"}, {"acme/api#1\n"}, {"--lane", "\x1b[31mx", "acme/api#1"},
		{"--lane", "a\nb", "acme/api#1"}, {"--lane", strings.Repeat("n", 65), "acme/api#1"}, {"--lane", "ü", "acme/api#1"},
		{"acme/api:" + strings.Repeat("あ", 200)},
	} {
		out, errOut, code := runTUIOpen(t, e, args...)
		if code != 2 || out != "" {
			t.Errorf("%q: %d %q", args, code, out)
		}
		atOneLine(t, "stderr", errOut)
	}
	if n := len(d.targets); n != 0 {
		t.Errorf("the TUI was given %d places", n)
	}
}

// Two places are a wrong form like the rest: exit code 2 (design.md 5 章), not cobra's 1.
func TestAttackTUIOpenTwoPlaces(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	d := &atDesk{}
	atServe(t, e, "", true, d)
	for _, args := range [][]string{{"acme/api#1", "acme/api#2"}, {"acme/api#1", "--lane", "x", "extra"}} {
		out, errOut, code := runTUIOpen(t, e, args...)
		if code != 2 || out != "" {
			t.Errorf("%q: %d %q %q", args, code, out, errOut)
		}
	}
	if len(d.targets) != 0 {
		t.Errorf("the TUI was given %v", d.targets)
	}
}

// --list: the folder of a TUI is shown as its real path with the home folder as ~; a table
// of one line a TUI. (The TUI's own folder is resolved by serveRemote.)
func TestAttackServeRemoteFolderResolved(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	real := t.TempDir()
	link := filepath.Join(filepath.Dir(real), filepath.Base(real)+"-link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(link) })
	_, srv, notice, err := serveRemote(context.Background(), e, settings.Config{}, i18n.Ja, "", link)
	if err != nil || srv == nil || notice != "" {
		t.Fatalf("serveRemote: %v %v %q", srv, err, notice)
	}
	t.Cleanup(srv.Close)
	want, _ := filepath.EvalSymlinks(real)
	out, _, code := runTUIOpen(t, e, "--list", "--json")
	var list readmodel.TUIList
	if code != 0 || json.Unmarshal([]byte(out), &list) != nil || len(list.TUIs) != 1 || list.TUIs[0].Folder != want {
		t.Errorf("--list: %d %s (want folder %s)", code, out, want)
	}
}

// serveRemote: a second TUI of a name ends with exit code 4 (with the first's pid); one
// with no socket made ends with 1 when it has a name, and goes on without it when it has none.
func TestAttackServeRemoteCodes(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	_, srv, _, err := serveRemote(context.Background(), e, settings.Config{}, i18n.Ja, "dup", "/tmp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	_, srv2, _, err := serveRemote(context.Background(), e, settings.Config{}, i18n.Ja, "dup", "/tmp")
	var ee *cli.ExitError
	if srv2 != nil || !errors.As(err, &ee) || ee.Code != 4 || !strings.Contains(err.Error(), "dup") {
		t.Errorf("second = %v %v", srv2, err)
	}
	if err != nil && !strings.Contains(i18n.Message(i18n.En, err), itoa(os.Getpid())) {
		t.Errorf("the first's pid is not said: %v", i18n.Message(i18n.En, err))
	}
	// Another name is another TUI.
	_, srv3, _, err := serveRemote(context.Background(), e, settings.Config{}, i18n.Ja, "dup2", "/tmp")
	if err != nil {
		t.Fatal(err)
	}
	srv3.Close()
	// The first one's end frees the name.
	srv.Close()
	_, srv4, _, err := serveRemote(context.Background(), e, settings.Config{}, i18n.Ja, "dup", "/tmp")
	if err != nil {
		t.Fatalf("after the end: %v", err)
	}
	srv4.Close()

	// An unsafe folder (0755): a TUI with no name goes on and says so; a named one ends with 1.
	e2 := tuiOpenEnv(t)
	dir := tuiopen.Dir(xdg.StateDir(e2))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	remote, srv5, notice, err := serveRemote(context.Background(), e2, settings.Config{}, i18n.En, "", "/tmp")
	if err != nil || srv5 != nil || remote != nil || notice == "" {
		t.Errorf("no name: %v %v %q %v", remote, srv5, notice, err)
	}
	atOneLine(t, "notice", notice)
	_, srv6, _, err := serveRemote(context.Background(), e2, settings.Config{}, i18n.En, "named", "/tmp")
	if srv6 != nil || !errors.As(err, &ee) || ee.Code != 1 {
		t.Errorf("named = %v %v", srv6, err)
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o755 {
		t.Errorf("the folder was changed to %v", fi.Mode().Perm())
	}
}

// [ui] remote_open = false still listens (info says it takes none).
func TestAttackServeRemoteOffListens(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	off := false
	cfg := settings.Config{}
	cfg.UI.RemoteOpen = &off
	_, srv, _, err := serveRemote(context.Background(), e, cfg, i18n.Ja, "off", "/tmp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	r, err := tuiopen.ByLane(context.Background(), tuiopen.Dir(xdg.StateDir(e)), "off", localsock.HomeMark(e))
	if err != nil || r.Accepts {
		t.Fatalf("ByName = %+v %v", r, err)
	}
	if _, errOut, code := runTUIOpen(t, e, "--lane", "off", "acme/api#1"); code != 2 || !strings.Contains(errOut, "off") {
		t.Errorf("open: %d %q", code, errOut)
	}
}
