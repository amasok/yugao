//go:build linux || darwin

package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/localsock"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tuiopen"
	"github.com/amasok/yugao/internal/xdg"
)

// `yugao tui quit` (#308, openspec/changes/archive/2026-12-24-tui-quit design.md 1 章): its exit codes, its
// --json and its lines.

// quitDesk is a running TUI that stays for why.
type quitDesk struct {
	openDesk
	why string
}

func (d quitDesk) Quit(time.Time) (bool, string) { return false, d.why }

func runTUIQuit(t *testing.T, e env.Env, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := newRootEnv(&out, &errOut, e)
	cmd.SetArgs(append([]string{"tui", "quit"}, args...))
	err := cmd.ExecuteContext(context.Background())
	return out.String(), errOut.String(), cli.ExitCode(err)
}

// wantQuit runs it plain and with --json, and checks both, and the code of both.
func wantQuit(t *testing.T, name string, e env.Env, code int, json, line string, args ...string) {
	t.Helper()
	out, errOut, got := runTUIQuit(t, e, append(args, "--json")...)
	if out != json+"\n" || errOut != "" || got != code {
		t.Errorf("%s --json: %d %q %q, want %d %s", name, got, out, errOut, code, json)
	}
	out, errOut, got = runTUIQuit(t, e, args...)
	if out != "" || errOut != line+"\n" || got != code {
		t.Errorf("%s: %d %q %q, want %d %q", name, got, out, errOut, code, line)
	}
}

func TestTUIQuitNone(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	wantQuit(t, "none", e, 3, `{"v":1,"state":"not_running","lane":""}`, tOpenNone.In(i18n.Ja))
	wantQuit(t, "none of the lane", e, 3, `{"v":1,"state":"not_running","lane":"prj"}`, tOpenNoLane.F(i18n.Ja, "prj"), "--lane", "prj")
	wantQuit(t, "none of the pid", e, 3, `{"v":1,"state":"not_running","lane":""}`, tOpenNone.In(i18n.Ja), "--to", "1")
	for _, args := range [][]string{{"acme/api#1"}, {"--lane", "a", "--to", "1"}, {"--lane", "a b"}, {"--to", "0"}, {"--to", "-1"},
		{"--to", "x"}, {"--force"}} {
		for _, json := range []bool{false, true} {
			if json {
				args = append(args, "--json")
			}
			if out, errOut, code := runTUIQuit(t, e, args...); code != 2 || out != "" || errOut == "" {
				t.Errorf("%v: %d %q %q", args, code, out, errOut)
			}
		}
	}
}

func TestTUIQuitKept(t *testing.T) {
	t.Parallel()
	pid := strconv.Itoa(os.Getpid())
	for why, text := range map[string]i18n.Text{
		"writing": tuiopen.TextQuitWriting, "busy": tuiopen.TextQuitBusy, "recent_input": tuiopen.TextQuitRecentInput,
		"not_answering": tuiopen.TextQuitNotAnswering, "": tuiopen.TextQuitKept,
	} {
		e := tuiOpenEnv(t)
		runningTUI(t, e, "", quitDesk{why: why})
		reason := ""
		if why != "" {
			reason = `"reason":"` + why + `",`
		}
		json := `{"v":1,"state":"kept",` + reason + `"pid":` + pid + `,"lane":""}`
		wantQuit(t, why, e, 2, json, text.F(i18n.Ja, "pid "+pid+", /tmp"))
		wantQuit(t, why+" --to", e, 2, json, text.F(i18n.Ja, "pid "+pid+", /tmp"), "--to", pid)
	}
	// Of a lane; YUGAO_LANE is not read: the TUI with no lane is meant.
	vars := map[string]string{"YUGAO_LANE": "prj"}
	e := tuiOpenEnv(t)
	for _, kv := range e.Environ() {
		if k, v, _ := strings.Cut(kv, "="); k != "YUGAO_LANE" {
			vars[k] = v
		}
	}
	e = env.Map(vars)
	runningTUI(t, e, "prj", quitDesk{why: "busy"})
	out, _, code := runTUIQuit(t, e, "--lane", "prj", "--json")
	if code != 2 || out != `{"v":1,"state":"kept","reason":"busy","pid":`+pid+`,"lane":"prj"}`+"\n" {
		t.Errorf("the lane's: %d %s", code, out)
	}
	if out, _, code := runTUIQuit(t, e, "--json"); code != 3 {
		t.Errorf("YUGAO_LANE was read: %d %s", code, out)
	}
}

// says listens as this process's TUI in e: it answers info, and quit with answer.
func says(t *testing.T, e env.Env, answer string) {
	t.Helper()
	dir := tuiopen.Dir(xdg.StateDir(e))
	if err := tuiopen.EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Minute).Format(time.RFC3339)
	info := fmt.Sprintf(`{"info":{"pid":%d,"ppid":%d,"lane":"","accepts":true,"home":%q,"inside":false,"scope":"","started_at":%q,"folder":"/tmp","last_input_at":%q}}`+"\n",
		os.Getpid(), os.Getppid(), localsock.HomeMark(e), now, now)
	ln, err := net.Listen("unix", filepath.Join(dir, strconv.Itoa(os.Getpid())+".sock"))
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
				line, _ := bufio.NewReader(c).ReadString('\n')
				if strings.Contains(line, `"quit"`) {
					fmt.Fprint(c, answer)
					return
				}
				fmt.Fprint(c, info)
			}()
		}
	}()
}

func TestTUIQuitAnswers(t *testing.T) {
	t.Parallel()
	pid := strconv.Itoa(os.Getpid())
	name := "pid " + pid + ", /tmp"
	e := tuiOpenEnv(t)
	says(t, e, `{"state":"closing"}`+"\n")
	wantQuit(t, "closed", e, 0, `{"v":1,"state":"closed","pid":`+pid+`,"lane":""}`, tuiopen.TextQuitClosed.F(i18n.Ja, name))
	e = tuiOpenEnv(t)
	says(t, e, `{"error":"bad request"}`+"\n")
	wantQuit(t, "old", e, 2, `{"v":1,"state":"kept","reason":"old_tui","pid":`+pid+`,"lane":""}`, tuiopen.TextQuitOldTUI.F(i18n.Ja, name))
	e = tuiOpenEnv(t)
	says(t, e, `{"error":"off"}`+"\n")
	wantQuit(t, "off", e, 2, `{"v":1,"state":"kept","reason":"off","pid":`+pid+`,"lane":""}`, tuiopen.TextQuitOff.F(i18n.Ja, name))
	e = tuiOpenEnv(t)
	says(t, e, `{"error":"\u001b[31mx"}`+"\n")
	if out, errOut, code := runTUIQuit(t, e, "--json"); code != 1 || out != "" || errOut == "" || strings.Contains(errOut, "\x1b") {
		t.Errorf("a wrong form: %d %q %q", code, out, errOut)
	}
}

// Only one that takes nothing from outside: off, and no pid is told.
func TestTUIQuitOnlyOff(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	atServe(t, e, "", false, &atDesk{})
	wantQuit(t, "off", e, 2, `{"v":1,"state":"kept","reason":"off","lane":""}`, tOpenOff.In(i18n.Ja))
}

// Every line in both languages, its command names the same.
func TestTUIQuitLines(t *testing.T) {
	t.Parallel()
	r := tuiopen.Running{Info: tuiopen.Info{PID: 7, Folder: "/tmp"}}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		cmd := &cobra.Command{}
		cli.SetLang(cmd, l)
		o := tuiOpen{e: env.Map(nil), cmd: cmd}
		if o.lang() != l {
			t.Fatalf("lang %v", o.lang())
		}
		for _, c := range []struct {
			out   readmodel.TUIQuit
			asked bool
			want  string
		}{
			{readmodel.TUIQuit{State: "closing", PID: 7}, true, tuiopen.TextQuitClosing.F(l, "pid 7, /tmp")},
			{readmodel.TUIQuit{State: "kept", Reason: "ambiguous", Candidates: 3}, false, tuiopen.TextQuitAmbiguous.F(o.lang(), 3)},
			{readmodel.TUIQuit{State: "kept", Reason: "not_answering", PID: 9}, false, tuiopen.TextQuitNotAnswering.F(o.lang(), "pid 9")},
			{readmodel.TUIQuit{State: "kept", Reason: "not_answering", Lane: "prj"}, false, tOpenNotAnswering.F(o.lang(), "prj")},
			{readmodel.TUIQuit{State: "not_running", Reason: "other_home", Lane: "prj"}, false, tOpenNoLane.F(o.lang(), "prj")},
		} {
			if got := o.quitLine(c.out, r, c.asked); got != c.want || strings.Contains(got, "%!") {
				t.Errorf("%+v: %q, want %q", c.out, got, c.want)
			}
		}
	}
	for state, code := range map[string]int{"closed": 0, "kept": 2, "not_running": 3, "closing": 1, "x": 1} {
		if got := tuiopen.QuitCode(state); got != code {
			t.Errorf("%s: %d", state, got)
		}
	}
}
