package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/settings"
)

// Reproductions of faults found in tui-open stage 3 (these fail on c02b5d9).

// design-tui.md 6 章: while the preview's input is open, the mark says "close the input,
// then ctrl+o". On the dashboard with the preview's input open no mark is drawn at all.
func TestRemoteBugPeekInputMark(t *testing.T) {
	t.Parallel()
	c, _, _ := peekDash(t, 120, 40)
	peek := c.opt.Peek
	c.opt.Peek = func(ctx context.Context, name string) (Options, func() error, error) {
		o, cl, err := peek(ctx, name)
		o.TempDir = t.TempDir()
		o.InputKeys = map[string][]string{settings.InputEditor: {"ctrl+o"}}
		return o, cl, err
	}
	c.dash.tab = tabAgent
	peekPress(c, "k", "j", "e")
	if c.peek.m == nil || c.peek.m.input == nil {
		t.Skip("no preview input on this fixture")
	}
	c.Update(remoteMsg{target: remoteChange, from: "mcp:claude", at: c.opt.Now(), reply: make(chan remoteReply, 1)})
	if c.arrived == nil {
		t.Fatal("not kept")
	}
	if !strings.Contains(crossScreen(c), "入力欄を閉じてから ctrl+o") {
		t.Errorf("no mark with the preview's input open:\n%s", crossScreen(c))
	}
}

// design-tui.md 5 章の 7 guards a y/N "brought up by the move through the socket". The
// user's own key right after a move (chain not yet ended by a key) that brings up a y/N
// has its y refused for a second.
func TestRemoteBugFirstKeyAfterMoveOpensQuestion(t *testing.T) {
	t.Parallel()
	c, _, k := remoteModel(t, nil)
	give(c, remoteChange, "cli", false, time.Time{})
	k.add(5 * time.Second)
	yes := 0
	q0 := c.question()
	c.confirm = &confirmState{text: "消しますか (y/N)", yes: func() tea.Cmd { yes++; return nil }}
	c.guardAsk(keyMsg("d"), q0) // the very key that asked
	press2(c, "y")
	if yes != 1 {
		t.Errorf("y on a y/N the user's own key brought up was refused: yes %d", yes)
	}
}

// remoteConfirm is left set when the read for S comes back for another change (gotConfirmRead and
// gotReviewPrep return on id mismatch), so a screen the user opens by hand later is taken as
// opened from outside (band and 1-second wait).
func TestRemoteBugStaleConfirmBand(t *testing.T) {
	t.Parallel()
	now := reposNow
	m := New(context.Background(), Options{Now: func() time.Time { return now }})
	m.changeID = "chg_here"
	m.remoteConfirm = "外から開きました"
	m.gotConfirmRead(pubPrep("chg_other", readmodel.PublishPreview{ChangeID: "chg_other"}, nil))
	m.gotReviewPrep(reviewPrep("chg_other", sendAllPV("chg_other"), nil))
	m.gotConfirmRead(pubPrep("chg_here", pubPV("chg_here"), nil))
	if viewOf[*pubView](m) == nil {
		t.Fatal("no screen")
	}
	if m.remoteView != nil {
		t.Errorf("a screen opened by hand is taken as opened from outside (band %q)", m.remoteBand)
	}
}
