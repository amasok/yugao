package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// A place given with tab agent (agent-watch design-status.md 12 章): opened on the agent
// tab, kept with "(agent)" in its mark, ctrl+o going to the agent tab; another tab, or a
// tab with approval or approvals, refused.

// giveTab gives the view target with tab, as the socket does, and returns its answer and
// the command the view returned (not run: going in fails in these tests, which drops the
// tab asked for).
func giveTab(c *CrossModel, target, tab, from string) (remoteReply, tea.Cmd) {
	reply := make(chan remoteReply, 1)
	_, cmd := c.Update(remoteMsg{target: target, tab: tab, from: from, at: c.opt.Now(), reply: reply})
	select {
	case r := <-reply:
		return r, cmd
	default:
		return remoteReply{state: "(none)"}, cmd
	}
}

func TestRemoteTabOpens(t *testing.T) {
	t.Parallel()
	c, _, _ := remoteModel(t, nil)
	got, cmd := giveTab(c, remoteChange, "agent", "cli")
	if got.state != remoteOpened || cmd == nil {
		t.Fatalf("answer %+v", got)
	}
	if c.want.tab != tabAgent {
		t.Errorf("the tab asked for = %v, want the agent tab", c.want.tab)
	}

	// Without a tab: its overview, as before.
	c, _, _ = remoteModel(t, nil)
	giveTab(c, remoteChange, "", "cli")
	if c.want.tab == tabAgent {
		t.Errorf("no tab opened the agent tab")
	}
}

func TestRemoteTabHeldAndCtrlO(t *testing.T) {
	t.Parallel()
	c, log, k := remoteModel(t, nil)
	if got, _ := giveTab(c, remoteChange, "agent", "mcp:claude"); got.state != remoteHeld {
		t.Fatalf("%+v", got)
	}
	if c.given.kept == nil || !c.given.kept.at.agentTab {
		t.Fatalf("kept %+v", c.given.kept)
	}
	if l := bottomLine(c); !strings.HasSuffix(strings.TrimRight(l, " "), "↪ 開く先が届きました (agent) (ctrl+o)") {
		t.Errorf("the mark: %q", l)
	}
	k.add(3 * time.Second)
	_, cmd := c.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("ctrl+o: no command")
	}
	if c.want.tab != tabAgent {
		t.Errorf("ctrl+o's tab = %v, want the agent tab", c.want.tab)
	}
	runAll(c, cmd)
	if got := log.got(); len(got) != 1 || got[0] != "api" {
		t.Errorf("ctrl+o went into %v", got)
	}

	// A place without a tab: the mark has no (agent).
	c, _, _ = remoteModel(t, nil)
	giveTab(c, remoteChange, "", "mcp:claude")
	if l := bottomLine(c); strings.Contains(l, "(agent)") {
		t.Errorf("the mark: %q", l)
	}
}

func TestRemoteTabRefused(t *testing.T) {
	t.Parallel()
	c, log, _ := remoteModel(t, nil)
	before := crossScreen(c)
	for _, tc := range []struct {
		msg  remoteMsg
		want string
	}{
		{remoteMsg{target: remoteChange, tab: "spec"}, remoteBadTab},
		{remoteMsg{target: remoteChange, tab: "Agent"}, remoteBadTab},
		// (the socket's server's word for them: tuiopen.RefBadRequest)
		{remoteMsg{target: remoteChange, tab: "agent", approval: true}, "bad request"},
		{remoteMsg{approvals: true, tab: "agent"}, "bad request"},
	} {
		reply := make(chan remoteReply, 1)
		m := tc.msg
		m.from, m.at, m.reply = "cli", c.opt.Now(), reply
		_, cmd := c.Update(m)
		runAll(c, cmd)
		if got := <-reply; got.refusal != tc.want || got.state != "" {
			t.Errorf("%+v = %+v, want %s", tc.msg, got, tc.want)
		}
	}
	if len(log.got()) != 0 || crossScreen(c) != before || c.given.kept != nil {
		t.Errorf("a refused tab changed the view")
	}
}

// Remote.Deliver hands the tab to the view.
func TestRemoteDeliverTab(t *testing.T) {
	t.Parallel()
	r := NewRemote()
	r.wait = 50 * time.Millisecond
	go r.Deliver(RemotePlace{Target: remoteChange, Tab: "agent"}, "cli", time.Now())
	m := (<-r.ch)
	if m.tab != "agent" || m.target != remoteChange {
		t.Errorf("handed %+v", m)
	}
}
