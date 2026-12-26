//go:build unix

package wire

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/fakeherdr"
)

// The same as agent_notify_test.go in rex (openspec/changes/archive/2026-12-26-agent-nudge design-rex.md).

const (
	rexSocket   = "/run/a b/rex.sock"
	rexAddress  = "unix:///run/a%20b/rex.sock"
	rexInstance = "68eabefd-f99f-490e-a8da-c99aae115bdf"
	rexHost     = "8d700009-c65b-44ca-a99e-5ed7d1807aca"
)

// rexID is the n-th id of a kind ("session", "window", "block").
func rexID(kind string, n int) string {
	return fmt.Sprintf("%s:01a2af7a-0000-7000-8000-%012d", kind, n)
}

func rexWhoami(instance string) fakeherdr.Answer {
	return fakeherdr.Answer{Out: fmt.Sprintf(`{"endpoint":%q,"instance_id":%q,"host_id":%q}`, rexAddress, instance, rexHost)}
}

// rexSession is session n; windows are the blocks of each, numbered from n*10.
func rexSession(n int, windows ...[]int) fakeherdr.Answer {
	var ws []string
	for i, blocks := range windows {
		var bs []string
		for _, b := range blocks {
			bs = append(bs, fmt.Sprintf(`{"block_id":%q,"label":"shell","creator_name":"com.superlogical.terminal","flavor":"com.superlogical.terminal.shell","host_id":%q}`,
				rexID("block", b), rexHost))
		}
		ws = append(ws, fmt.Sprintf(`{"window_id":%q,"label":"tab %d","focused_block_id":%q,"layers":[{"blocks":[%s]}]}`,
			rexID("window", n*10+i), n*10+i, rexID("block", blocks[0]), strings.Join(bs, ",")))
	}
	return fakeherdr.Answer{Out: fmt.Sprintf(`{"session_id":%q,"active_window_id":%q,"windows":[%s],"clients":[{"info":{"kind":"app"}},{"info":{"kind":"cli"}}]}`,
		rexID("session", n), rexID("window", n*10), strings.Join(ws, ","))}
}

func rexSessions(n int) fakeherdr.Answer {
	var out []string
	for i := range n {
		out = append(out, fmt.Sprintf(`{"session_id":%q}`, rexID("session", i+1)))
	}
	return fakeherdr.Answer{Out: `{"sessions":[` + strings.Join(out, ",") + `]}`}
}

// rexRuns puts the program name, of the process pid, in front of block b in dir, telling
// state ("": none).
func rexRuns(f *fakeherdr.Fake, b, pid int, name, dir, state string) {
	call := "block call -b " + rexID("block", b)
	f.Answer(call+" process", fakeherdr.Answer{Out: fmt.Sprintf(
		`{"child":{"pid":1,"name":"login"},"foreground":{"pid":%d,"name":%q,"argv0":%q,"cwd":%q},"ancestors":[{"pid":2,"name":"zsh"},{"pid":1,"name":"login"}]}`, pid, name, name, dir)})
	rec := ""
	if state != "" {
		rec = fmt.Sprintf(`{"state":%q,"owner":{"pid":%d,"name":%q}}`, state, pid, name)
	}
	f.Answer(call+" program_status", fakeherdr.Answer{Out: `{"records":[` + rec + `]}`})
	f.Answer(call+" title", fakeherdr.Answer{Out: fmt.Sprintf(`{"title":"title of %d"}`, b)})
}

// fakeRexIn is a rex yugao runs in, on block 1, with a claude on block 2 of the same tab in
// dir and one on block 3 of another; and the test's variables with it.
func fakeRexIn(t *testing.T, dir string) (*fakeherdr.Fake, env.Env) {
	t.Helper()
	f := fakeherdr.NewRex(t)
	vars := map[string]string{}
	for _, kv := range tenv(t).Environ() {
		k, v, _ := strings.Cut(kv, "=")
		vars[k] = v
	}
	f.Env(vars)
	vars["REX_BLOCK"], vars["REX_SERVER"] = rexID("block", 1), rexAddress
	f.Answer("whoami", rexWhoami(rexInstance))
	f.Answer("ls", rexSessions(1))
	f.Answer("session inspect", rexSession(1, []int{1, 2}, []int{3}))
	rexRuns(f, 1, ownGroup(), "yugao", dir, "")
	rexRuns(f, 2, 4242, "claude", dir, "idle")
	rexRuns(f, 3, 4343, "claude", dir, "idle")
	f.Answer("api call", fakeherdr.Answer{Out: "{}"})
	f.Answer("block call -b "+rexID("block", 2)+" input", fakeherdr.Answer{Out: "{}"})
	return f, env.Map(vars)
}

// rexPuts are the runs that put text, without the options before the command.
func rexPuts(f *fakeherdr.Fake) (out [][]string) {
	for _, call := range f.Calls() {
		if slices.Contains(call.Args, "block.event") || slices.Contains(call.Args, "input") {
			out = append(out, call.Args[2:])
		}
	}
	return out
}

func testRex(e env.Env) rexPanes { return rexPanesOf(e, env.Get(e, "HOME"), terminalOf(e, "rex")) }

// A change handed over reaches rex's arguments, from the real store and the real settings.
func TestNudgeReachesTheAgentInRex(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		mode, state string
		alone       bool
		put         []string
		why         app.NudgeWhy
	}{
		"paste":          {"paste", "idle", true, []string{"api", "call", "-s", rexID("block", 2), "block.event"}, app.NudgePasted},
		"submit":         {"submit", "done", true, []string{"block", "call", "-b", rexID("block", 2), "input"}, app.NudgeByHand},
		"by hand only":   {"paste", "idle", false, []string{"api", "call", "-s", rexID("block", 2), "block.event"}, app.NudgeByHand},
		"no state told":  {"paste", "", true, nil, app.NudgeUnknown},
		"it waits":       {"paste", "blocked", true, nil, app.NudgeBlocked},
		"it works":       {"paste", "working", true, nil, app.NudgeWorking},
		"as it is built": {"paste", "idle", app.NudgeAlone, []string{"api", "call", "-s", rexID("block", 2), "block.event"}, app.NudgePasted},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, s := setup(t)
			c := start(t, s)
			comment(t, s, user, c, "直してください")
			if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
				t.Fatal(err)
			}
			ask, err := s.Query.NudgeHandOff(ctx, string(c.ID))
			if err != nil {
				t.Fatal(err)
			}
			ask.Repo = s.NudgeRepo()
			writeConfig(t, "[agent]\nnotify = \""+tc.mode+"\"\n")
			cfg, _ := config.Load(tenv(t))
			f, e := fakeRexIn(t, r.Dir)
			rexRuns(f, 2, 4242, "claude", r.Dir, tc.state)
			desk, refused := NudgeDesk(ctx, r.Dir, cfg, WithEnv(e), withNudge(func(o *app.NudgeDeskOptions) { o.Alone = tc.alone }))
			if desk == nil || refused != "" {
				t.Fatalf("no desk: %q", refused)
			}
			desk.Start(ask, s.Query.NudgeLook)
			news := desk.Tick(ctx)
			if len(news) != 1 || news[0].Why != tc.why || news[0].Pane.ID.String() != rexID("block", 2) {
				t.Fatalf("news = %+v", news)
			}
			if tc.why == app.NudgeByHand {
				if puts := rexPuts(f); len(puts) != 0 {
					t.Fatalf("put with no y: %q", puts)
				}
				desk.Paste(ctx, desk.View(ctx, ask), s.Query.NudgeLook) // (gn, y)
			}
			for _, call := range f.Calls() {
				if call.Args[0] != "--autostart=false" || call.Args[1] != "--server="+rexAddress {
					t.Errorf("run without its server: %q", call.Args)
				}
			}
			puts := rexPuts(f)
			if tc.put == nil {
				if len(puts) != 0 {
					t.Errorf("put %q", puts)
				}
				return
			}
			line := "レビューの指摘を yugao の wait_for_review で受け取って対応して: 変更 " + string(c.ID)
			if tc.mode == "paste" {
				line += " "
			}
			text, _ := json.Marshal(line)
			if len(puts) != 1 || !slices.Equal(puts[0][:len(puts[0])-1], tc.put) || !strings.Contains(puts[0][len(puts[0])-1], string(text)) {
				t.Errorf("put %q, want %q in %q", puts, line, tc.put)
			}
		})
	}
}

// The user's choice is of one run of the server, and the mark of who took it before is found
// by what the agent's environment tells.
func TestNudgeChoiceInRex(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	c := start(t, s)
	writeConfig(t, "[agent]\nnotify = \"paste\"\n")
	cfg, _ := config.Load(tenv(t))
	f, e := fakeRexIn(t, r.Dir)
	ask := app.NudgeAsk{Kind: app.NudgeHandOff, Scope: "acme/api", Change: c.ID, Repo: s.NudgeRepo()}
	got := app.Watch{Scope: "acme/api", Change: c.ID, Pane: rexID("block", 3), Socket: rexSocket, Got: app.SystemClock{}.Now()}
	desk, _ := NudgeDesk(ctx, r.Dir, cfg, WithEnv(e), withNudge(func(o *app.NudgeDeskOptions) {
		o.Watches = func() []app.Watch { return []app.Watch{got} }
	}))
	ch := desk.Choices(ctx, ask, false)
	if len(ch.Panes) != 2 || !ch.Panes[0].Got || ch.Panes[0].Terminal != rexID("block", 3) || ch.Panes[0].Title.String() != "title of 3" ||
		ch.Panes[0].Name.String() != "tab 11" || ch.Panes[0].Near != app.NudgeSameWorkspace || ch.Panes[1].Near != app.NudgeSameTab {
		t.Fatalf("choices = %+v", ch)
	}
	if _, err := desk.ChoosePane(ctx, ask, ch.Panes[0]); err != nil {
		t.Fatal(err)
	}
	if v := desk.View(ctx, ask); v.Why != app.NudgeReady || v.Pane.ID.String() != rexID("block", 3) {
		t.Errorf("view = %+v", v)
	}
	f.Answer("whoami", rexWhoami(rexHost))
	if v := desk.View(ctx, ask); v.Why != app.NudgeGone {
		t.Errorf("on the server started again: %+v", v)
	}
}

func TestRexList(t *testing.T) {
	t.Parallel()
	list := func(t *testing.T, e env.Env) app.PaneList {
		t.Helper()
		l, err := testRex(e).List(ctx, false)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	t.Run("states", func(t *testing.T) {
		t.Parallel()
		f, e := fakeRexIn(t, "/src")
		rexRuns(f, 2, 4242, "gemini", "/src", "blocked")
		rexRuns(f, 3, 4343, "gemini", "/src", "idle")
		l := list(t, e)
		if !l.Whole || len(l.Panes) != 3 || l.Panes[1].Status != app.PaneBlocked || l.Panes[1].Agent != "" || l.Panes[2].Status != app.PaneUnknown {
			t.Errorf("%+v", l)
		}
	})
	t.Run("one cannot be read", func(t *testing.T) {
		t.Parallel()
		f, e := fakeRexIn(t, "/src")
		f.Answer("block call -b "+rexID("block", 3)+" process", fakeherdr.Answer{Out: "x"})
		if l := list(t, e); l.Whole || len(l.Panes) != 3 || l.Panes[2].Agent != "" {
			t.Errorf("%+v", l)
		}
	})
	t.Run("the person is on it", func(t *testing.T) {
		t.Parallel()
		_, e := fakeRexIn(t, "/src")
		if l := list(t, e); len(l.Panes) != 3 || !l.Panes[0].Focused || l.Panes[1].Focused || l.Panes[2].Focused {
			t.Errorf("%+v", l)
		}
	})
	t.Run("a session cannot be read", func(t *testing.T) {
		t.Parallel()
		f, e := fakeRexIn(t, "/src")
		f.Answer("ls", rexSessions(2))
		f.Answer("session inspect "+rexID("session", 2), fakeherdr.Answer{Out: "x"})
		if l := list(t, e); l.Whole || len(l.Panes) != 3 {
			t.Errorf("%+v", l)
		}
	})
	t.Run("one closed since", func(t *testing.T) {
		t.Parallel()
		f, e := fakeRexIn(t, "/src")
		f.Answer("block call -b "+rexID("block", 3)+" process", fakeherdr.Answer{Code: 3, Err: "Error: not found"})
		if l := list(t, e); !l.Whole || len(l.Panes) != 2 {
			t.Errorf("%+v", l)
		}
	})
	t.Run("another computer's", func(t *testing.T) {
		t.Parallel()
		f, e := fakeRexIn(t, "/src")
		a := rexSession(1, []int{1, 2}, []int{3})
		i := strings.LastIndex(a.Out, rexHost)
		a.Out = a.Out[:i] + rexInstance + a.Out[i+len(rexHost):]
		f.Answer("session inspect", a)
		if l := list(t, e); !l.Whole || len(l.Panes) != 2 {
			t.Errorf("%+v", l)
		}
	})
	t.Run("too many", func(t *testing.T) {
		t.Parallel()
		f, e := fakeRexIn(t, "/src")
		f.Answer("ls", rexSessions(2))
		f.Answer("session inspect "+rexID("session", 1), rexSession(1, []int{8, 9}))
		f.Answer("session inspect "+rexID("session", 2), rexSession(2, []int{3}, []int{2, 1}))
		r := testRex(e)
		if r.most != maxRexScreens {
			t.Errorf("at most %d", r.most)
		}
		r.most = 3
		l, err := r.List(ctx, false)
		if err != nil || l.Whole || len(l.Panes) != 3 || l.Panes[0].ID != rexID("block", 2) || l.Panes[1].ID != rexID("block", 1) || l.Panes[2].ID != rexID("block", 3) {
			t.Errorf("%+v, %v", l, err)
		}
	})
}

// A server on another computer is not talked to at all.
func TestAttackRexFarServer(t *testing.T) {
	t.Parallel()
	f, e := fakeRexIn(t, "/src")
	vars := map[string]string{}
	for _, kv := range e.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		vars[k] = v
	}
	vars["REX_SERVER"] = "ssh://devbox"
	r := testRex(env.Map(vars))
	server := rexSocket + "#" + rexInstance
	_, err := r.List(ctx, false)
	if err == nil || i18n.Message(i18n.En, err) != "the rex server is not on this computer (REX_SERVER)" {
		t.Errorf("List: %v", err)
	}
	if err := r.Paste(ctx, server, rexID("block", 2), "x"); err == nil {
		t.Error("pasted")
	}
	if _, err := r.Look(ctx, server, rexID("block", 2)); err == nil {
		t.Error("looked")
	}
	if n := len(f.Calls()); n != 0 {
		t.Errorf("rex was run %d times", n)
	}
}

// A wait in rex is recorded with its block and its server's socket; in both terminals, with
// herdr's.
func TestWatchTerminalOfRex(t *testing.T) {
	t.Parallel()
	block := rexID("block", 1)
	for name, tc := range map[string]struct {
		vars         map[string]string
		pane, socket string
	}{
		"rex":        {map[string]string{"REX_BLOCK": block, "REX_SERVER": rexAddress}, block, rexSocket},
		"far":        {map[string]string{"REX_BLOCK": block, "REX_SERVER": "ssh://devbox"}, "", ""},
		"no server":  {map[string]string{"REX_BLOCK": block}, "", ""},
		"odd":        {map[string]string{"REX_BLOCK": "-b x", "REX_SERVER": rexAddress}, "", ""},
		"both":       {map[string]string{"REX_BLOCK": block, "REX_SERVER": rexAddress, "HERDR_PANE_ID": "w1:p1", "HERDR_SOCKET_PATH": herdrSocket}, "w1:p1", herdrSocket},
		"no session": {nil, "", ""},
	} {
		vars := map[string]string{"HOME": "/home/x", "XDG_STATE_HOME": "/home/x/state"}
		for k, v := range tc.vars {
			vars[k] = v
		}
		l, ok := watchLogOf(newOptions([]Option{WithEnv(env.Map(vars))}), approvalkey.NoRepo()).(agentWatchLog)
		if !ok || l.pane != tc.pane || l.socket != tc.socket {
			t.Errorf("%s: %q, %q", name, l.pane, l.socket)
		}
	}
}
