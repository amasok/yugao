//go:build linux || darwin

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/localsock"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/tuiopen"
	"github.com/amasok/yugao/internal/xdg"
)

// `yugao tui open` (tui-open design.md 5 章): its exit codes and its --json.

// openDesk is a running TUI's side: it answers state, or refusal.
type openDesk struct{ state, why, refusal string }

func (d openDesk) Deliver(tuiopen.Place, string, time.Time) (string, string, string) {
	return d.state, d.why, d.refusal
}
func (openDesk) Info() (bool, string, time.Time) { return false, "", time.Time{} }
func (openDesk) Where() []string                 { return nil }
func (openDesk) Activity() string                { return tuiopen.ActivityWriting }
func (openDesk) Quit(time.Time) (bool, string)   { return false, tuiopen.ActivityWriting }
func (openDesk) Remade(string)                   {}
func (openDesk) GaveUp(string)                   {}

// tuiOpenEnv is the test's environment, its state folder short (a socket's path).
func tuiOpenEnv(t *testing.T) env.Env {
	t.Helper()
	vars := testenv.Vars(t)
	st, err := os.MkdirTemp("/tmp", "yto")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(st) })
	vars["XDG_STATE_HOME"] = st
	return env.Map(vars)
}

// runningTUI serves a TUI named name ("" none) answering d in e.
func runningTUI(t *testing.T, e env.Env, name string, d tuiopen.Desk) {
	t.Helper()
	self := tuiopen.Self{PID: os.Getpid(), PPID: os.Getppid(), Lane: name, Accepts: true, Home: localsock.HomeMark(e),
		Folder: "/tmp", Started: time.Now()}
	srv, err := tuiopen.Serve(context.Background(), tuiopen.Dir(xdg.StateDir(e)), self, d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
}

func runTUIOpen(t *testing.T, e env.Env, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	// Through the root: --lane is the root's (#221).
	var out, errOut bytes.Buffer
	cmd := newRootEnv(&out, &errOut, e)
	cmd.SetArgs(append([]string{"tui", "open"}, args...))
	err := cmd.ExecuteContext(context.Background())
	return out.String(), errOut.String(), cli.ExitCode(err)
}

func TestTUIOpenCodes(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	// None runs: 3.
	if _, errOut, code := runTUIOpen(t, e, "acme/api#1"); code != 3 || !strings.Contains(errOut, "動いている yugao tui がありません") {
		t.Errorf("none: %d %q", code, errOut)
	}
	out, _, code := runTUIOpen(t, e, "--json", "--lane", "prj", "acme/api#1")
	var got readmodel.TUIOpened
	if code != 3 || json.Unmarshal([]byte(out), &got) != nil || got.Delivered || got.Reason != "not_running" || got.Lane != "prj" {
		t.Errorf("none named: %d %s", code, out)
	}
	// Wrong forms: 2, nothing sent.
	for _, args := range [][]string{
		{"add-limiter"}, {"acme/api:" + strings.Repeat("x", 300)}, {"--lane", "a", "--to", "1", "acme/api#1"},
		{"--lane", "a b", "acme/api#1"}, {}, {"--list", "acme/api#1"}, {"--to", "-1", "acme/api#1"},
	} {
		if out, _, code := runTUIOpen(t, e, args...); code != 2 || out != "" {
			t.Errorf("%v: %d %q", args, code, out)
		}
	}
	runningTUI(t, e, "", openDesk{state: tuiopen.StateOpened})
	out, errOut, code := runTUIOpen(t, e, "--json", "acme/api#1")
	got = readmodel.TUIOpened{}
	if code != 0 || json.Unmarshal([]byte(out), &got) != nil || !got.Delivered || got.State != "opened" || got.ChosenBy != "only" ||
		got.PID != os.Getpid() || got.TUI == nil || got.Scope == nil || errOut != "" {
		t.Errorf("opened: %d %s %q", code, out, errOut)
	}
	if _, errOut, code := runTUIOpen(t, e, "acme/api#1"); code != 0 || !strings.Contains(errOut, "に開きました") {
		t.Errorf("opened: %d %q", code, errOut)
	}
}

func TestTUIOpenHeldAndRefused(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	runningTUI(t, e, "held", openDesk{state: tuiopen.StateHeld})
	runningTUI(t, e, "no", openDesk{refusal: tuiopen.RefNotRegistered})
	if _, errOut, code := runTUIOpen(t, e, "--lane", "held", "acme/api#1"); code != 0 || !strings.Contains(errOut, "届けました") {
		t.Errorf("held: %d %q", code, errOut)
	}
	out, _, code := runTUIOpen(t, e, "--json", "--lane", "no", "acme/api#1")
	var got readmodel.TUIOpened
	if code != 2 || json.Unmarshal([]byte(out), &got) != nil || got.Delivered || got.Reason != "refused" || got.Detail != "not_registered" {
		t.Errorf("refused: %d %s", code, out)
	}
	if _, errOut, code := runTUIOpen(t, e, "--lane", "no", "acme/api#1"); code != 2 || !strings.Contains(errOut, "が断りました: not registered") {
		t.Errorf("refused: %d %q", code, errOut)
	}
	// Named TUIs are not chosen with no name.
	if _, _, code := runTUIOpen(t, e, "acme/api#1"); code != 3 {
		t.Errorf("no name: %d", code)
	}
	out, _, code = runTUIOpen(t, e, "--list", "--json")
	var list readmodel.TUIList
	if code != 0 || json.Unmarshal([]byte(out), &list) != nil || list.V != 1 || len(list.TUIs) != 2 {
		t.Errorf("--list: %d %s", code, out)
	}
}

// heldDesk answers once free is closed.
type heldDesk struct {
	openDesk
	free chan struct{}
}

func (d heldDesk) Deliver(tuiopen.Place, string, time.Time) (string, string, string) {
	<-d.free
	return tuiopen.StateOpened, "", ""
}

// --json says why the TUI only kept the place (held_reason, after state; exit code 0), and
// has no key when the TUI does not say or opened it (open-approval-move design.md 4.1).
func TestTUIOpenHeldReason(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	runningTUI(t, e, "why", openDesk{state: tuiopen.StateHeld, why: tuiopen.WhyApproval})
	runningTUI(t, e, "silent", openDesk{state: tuiopen.StateHeld})
	runningTUI(t, e, "odd", openDesk{state: tuiopen.StateHeld, why: "confirm of acme/api"})
	runningTUI(t, e, "opened", openDesk{state: tuiopen.StateOpened, why: tuiopen.WhyApproval})
	out, _, code := runTUIOpen(t, e, "--json", "--lane", "why", "--approval", "acme/api#1")
	if code != 0 || !strings.HasPrefix(out, `{"v":1,"delivered":true,"state":"held","held_reason":"approval","pid":`) {
		t.Errorf("held: %d %s", code, out)
	}
	for _, lane := range []string{"silent", "odd", "opened"} {
		if out, _, code := runTUIOpen(t, e, "--json", "--lane", lane, "acme/api#1"); code != 0 || strings.Contains(out, "held_reason") ||
			!strings.Contains(out, `"delivered":true`) {
			t.Errorf("%s: %d %s", lane, code, out)
		}
	}
}

// An answer not of the form, and no answer in 5 seconds: 1.
func TestTUIOpenCodeOne(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	runningTUI(t, e, "odd", openDesk{state: "moved"})
	if _, errOut, code := runTUIOpen(t, e, "--lane", "odd", "acme/api#1"); code != 1 || errOut == "" {
		t.Errorf("odd answer: %d %q", code, errOut)
	}
	self := tuiopen.Self{PID: os.Getpid(), PPID: os.Getppid(), Lane: "slow", Accepts: true, Home: localsock.HomeMark(e),
		Folder: "/tmp", Started: time.Now()}
	free := make(chan struct{})
	srv, err := tuiopen.Serve(context.Background(), tuiopen.Dir(xdg.StateDir(e)), self, heldDesk{free: free})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { close(free); srv.Close() })
	start := time.Now()
	if out, _, code := runTUIOpen(t, e, "--json", "--lane", "slow", "acme/api#1"); code != 1 || out != "" {
		t.Errorf("slow: %d %q", code, out)
	}
	if d := time.Since(start); d < 5*time.Second || d >= 10*time.Second {
		t.Errorf("waited %v, want 5s", d)
	}
}

func TestTUIOpenListEmpty(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	if out, _, code := runTUIOpen(t, e, "--list", "--json"); code != 0 || strings.TrimSpace(out) != `{"v":1,"tuis":[]}` {
		t.Errorf("--list: %d %s", code, out)
	}
	// Through the root: `yugao tui open` is the command, not a change named open.
	var out, errOut bytes.Buffer
	root := newRootEnv(&out, &errOut, e)
	root.SetArgs([]string{"tui", "open", "--list", "--json"})
	if err := root.Execute(); err != nil || strings.TrimSpace(out.String()) != `{"v":1,"tuis":[]}` {
		t.Errorf("root: %v %q %q", err, out.String(), errOut.String())
	}
}

// --lane of a wrong form (yugao tui, yugao alone, yugao tui open) is refused with 2 before
// the terminal is asked for; --name is gone (cobra's unknown flag, 1; approval-lane
// design-rename.md).
func TestTUILaneForm(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	for _, args := range [][]string{
		{"tui", "--lane", "a/b"}, {"tui", "--lane=.x"}, {"tui", "--lane=-x"}, {"tui", "--lane=_x"},
		{"--lane", "a b"}, {"tui", "--lane", strings.Repeat("l", 65)},
		{"tui", "open", "--lane", "a\x1b[31m", "acme/api#1"}, {"tui", "open", "--lane=.x", "--approvals"},
	} {
		var out, errOut bytes.Buffer
		root := newRootEnv(&out, &errOut, e)
		root.SetArgs(args)
		if code := cli.ExitCode(root.Execute()); code != 2 || errOut.Len() == 0 || strings.Contains(errOut.String(), "\x1b") {
			t.Errorf("%q: code %d %q", args, code, errOut.String())
		}
	}
	for _, args := range [][]string{{"tui", "--name", "prj"}, {"tui", "open", "--name", "prj", "acme/api#1"}} {
		var out, errOut bytes.Buffer
		root := newRootEnv(&out, &errOut, e)
		root.SetArgs(args)
		if code := cli.ExitCode(root.Execute()); code != 1 || !strings.Contains(errOut.String(), "unknown flag: --name") {
			t.Errorf("%q: code %d %q", args, code, errOut.String())
		}
	}
}
