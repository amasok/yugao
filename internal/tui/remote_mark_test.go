package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The place kept: the mark, ctrl+o, the y/N once what was written closed, and the second
// a y/N or a confirmation screen brought up from outside waits (tui-open design-tui.md
// 3・5・6 章).

// bottomLine is the view's line below (the one above the keys).
func bottomLine(c *CrossModel) string {
	lines := strings.Split(crossScreen(c), "\n")
	for i := len(lines) - 1; i > 0; i-- {
		if strings.HasPrefix(lines[i], strings.Repeat(gl().Rule, 3)) {
			return lines[i+1]
		}
	}
	return ""
}

// An agent's place is kept with its mark on the right; a second replaces it; ctrl+o goes
// there and the mark goes; after 10 minutes it is dropped.
func TestRemoteMarkAndCtrlO(t *testing.T) {
	t.Parallel()
	c, log, k := remoteModel(t, nil)
	if got := give(c, "acme/api#7", "mcp:claude", false, time.Time{}); got.state != remoteHeld {
		t.Fatalf("%+v", got)
	}
	give(c, remoteChange, "mcp:claude", false, time.Time{})
	if c.arrived == nil || c.arrived.at.Change != "chg_start000000000000000001" || c.arrived.at.by != "claude" {
		t.Fatalf("kept %+v", c.arrived)
	}
	if l := bottomLine(c); !strings.HasSuffix(strings.TrimRight(l, " "), "↪ 開く先が届きました (ctrl+o)") {
		t.Errorf("the mark: %q", l)
	}
	if c.remoteAsk != nil {
		t.Error("an agent's place was asked of")
	}
	k.add(3 * time.Second)
	press2(c, "ctrl+o")
	if got := log.got(); len(got) != 1 || got[0] != "api" {
		t.Errorf("ctrl+o went into %v", got)
	}
	if c.arrived != nil || strings.Contains(bottomLine(c), "↪") {
		t.Errorf("the mark stayed: %q", bottomLine(c))
	}

	c, log, k = remoteModel(t, nil)
	give(c, remoteChange, "mcp:claude", false, time.Time{})
	k.add(remoteKeep)
	if strings.Contains(bottomLine(c), "↪") {
		t.Error("the mark after 10 minutes")
	}
	press2(c, "ctrl+o")
	if len(log.got()) != 0 {
		t.Errorf("ctrl+o after 10 minutes went into %v", log.got())
	}
}

// ctrl+o while a filter is typed (outside an input): not gone, why said; nothing kept:
// nothing.
func TestRemoteCtrlOCloseFirst(t *testing.T) {
	t.Parallel()
	c, log, k := remoteModel(t, nil)
	press2(c, "ctrl+o")
	if len(log.got()) != 0 || c.status != "" {
		t.Errorf("ctrl+o with nothing kept: %v %q", log.got(), c.status)
	}
	give(c, remoteChange, "mcp:claude", false, time.Time{})
	k.add(3 * time.Second)
	c.confirm = &confirmState{text: "消しますか (y/N)", yes: func() tea.Cmd { return nil }}
	press2(c, "ctrl+o")
	if len(log.got()) != 0 || c.confirm == nil || !strings.Contains(bottomLine(c), "書きかけを閉じてから ctrl+o で移ります") {
		t.Errorf("ctrl+o on a y/N: went %v, confirm %v, line %q", log.got(), c.confirm != nil, bottomLine(c))
	}
}

// Kept while typing: once it closes, asked; the keys of the first 0.4 seconds are
// dropped; n keeps the mark; y goes.
func TestRemoteAskOnceClosed(t *testing.T) {
	t.Parallel()
	c, log, k := remoteModel(t, nil)
	c.dash.typing = true
	if got := give(c, remoteChange, "cli", false, time.Time{}); got.state != remoteHeld || c.remoteAsk != nil {
		t.Fatalf("%+v asked %v", got, c.remoteAsk != nil)
	}
	c.dash.typing = false
	c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if c.remoteAsk == nil || !strings.Contains(bottomLine(c), "開く先が届いています: acme/api:chg_start000000000000000001 へ移りますか (y/N)") {
		t.Fatalf("not asked: %q", bottomLine(c))
	}
	k.add(300 * time.Millisecond)
	press2(c, "y")
	if c.remoteAsk == nil || len(log.got()) != 0 {
		t.Fatalf("a y 0.3s after asking answered: %v", log.got())
	}
	k.add(200 * time.Millisecond)
	press2(c, "n")
	if c.remoteAsk != nil || len(log.got()) != 0 || c.arrived == nil {
		t.Fatalf("n: asked %v went %v kept %v", c.remoteAsk != nil, log.got(), c.arrived != nil)
	}
	k.add(3 * time.Second)
	press2(c, "ctrl+o")
	if len(log.got()) != 1 {
		t.Errorf("ctrl+o after n: %v", log.got())
	}

	// y goes; removed from the registration meanwhile: not gone, why said.
	c, log, k = remoteModel(t, nil)
	c.dash.typing = true
	give(c, remoteChange, "cli", false, time.Time{})
	c.dash.typing = false
	c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	k.add(500 * time.Millisecond)
	press2(c, "y")
	if len(log.got()) != 1 {
		t.Errorf("y: %v", log.got())
	}
	c, log, k = remoteModel(t, nil)
	c.dash.typing = true
	give(c, remoteChange, "cli", false, time.Time{})
	c.dash.typing = false
	c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	c.reg.Repos = regOf("web")
	k.add(500 * time.Millisecond)
	press2(c, "y")
	if len(log.got()) != 0 || !c.isErr || !strings.Contains(c.status, "登録していません") {
		t.Errorf("y after the registration changed: %v %q", log.got(), c.status)
	}
}

// --approval: the change's confirmation is asked for once its overview is read.
func TestRemoteApprovalSends(t *testing.T) {
	t.Parallel()
	c, _, _ := remoteModel(t, nil)
	reply := make(chan remoteReply, 1)
	c.Update(remoteMsg{target: remoteChange, approval: true, from: "cli", at: c.opt.Now(), reply: reply})
	if got := <-reply; got.state != remoteOpened {
		t.Fatalf("%+v", got)
	}
	if c.enterThen == nil {
		t.Fatal("no confirmation is asked for")
	}
	m := New(context.Background(), Options{Now: c.opt.Now})
	c.enterThen(m)
	if m.remoteConfirm != "" {
		// (no overview here: S opens nothing, and nothing is left waiting)
		t.Errorf("left waiting: %q", m.remoteConfirm)
	}

	// Without --approval, it is only gone into.
	c, _, _ = remoteModel(t, nil)
	c.Update(remoteMsg{target: remoteChange, from: "cli", at: c.opt.Now(), reply: make(chan remoteReply, 1)})
	if c.enterThen != nil {
		t.Error("a confirmation asked for without --approval")
	}
}

// A y/N brought up by a move through the socket takes no y for a second.
func TestRemoteQuestionWaits(t *testing.T) {
	t.Parallel()
	c, _, k := remoteModel(t, nil)
	c.remoteChain = true
	yes := 0
	q0 := c.question()
	c.confirm = &confirmState{text: "始めますか (y/N)", yes: func() tea.Cmd { yes++; return nil }}
	c.remoteAfter(nil, q0)
	k.add(500 * time.Millisecond)
	press2(c, "y")
	if yes != 0 || c.confirm == nil || !strings.Contains(bottomLine(c), "1 秒待ってから y で承認してください") {
		t.Fatalf("y at 0.5s: yes %d, line %q", yes, bottomLine(c))
	}
	k.add(600 * time.Millisecond)
	press2(c, "y")
	if yes != 1 {
		t.Errorf("y at 1.1s: yes %d", yes)
	}

	// Brought up by the user's own: y at once.
	c, _, _ = remoteModel(t, nil)
	c.confirm = &confirmState{text: "始めますか (y/N)", yes: func() tea.Cmd { yes++; return nil }}
	press2(c, "y")
	if yes != 2 {
		t.Errorf("a y/N of the user's own: yes %d", yes)
	}
}

// The confirmation screen opened from outside: y, D and t wait a second; one opened by
// hand does not.
func TestRemoteConfirmScreenWaits(t *testing.T) {
	t.Parallel()
	now := reposNow
	m := New(context.Background(), Options{Now: func() time.Time { return now }})
	m.width, m.height = 100, 30
	ps := &pubView{}
	m.pushView(ps)
	m.remoteConfirm = "外から開きました"
	m.openedFromOutside(nil, ps)
	now = now.Add(500 * time.Millisecond)
	ps.key(m, "D")
	if ps.draft || !strings.Contains(m.status, "1 秒待ってから") {
		t.Fatalf("D at 0.5s: draft %v status %q", ps.draft, m.status)
	}
	if !strings.Contains(m.render(), "外から開きました") {
		t.Error("no band")
	}
	now = now.Add(600 * time.Millisecond)
	ps.key(m, "D")
	if !ps.draft {
		t.Error("D at 1.1s did nothing")
	}

	m2 := New(context.Background(), Options{Now: func() time.Time { return now }})
	ps2 := &pubView{}
	m2.pushView(ps2)
	m2.openedFromOutside(nil, ps2)
	ps2.key(m2, "D")
	if !ps2.draft {
		t.Error("D on a screen opened by hand waited")
	}
}
