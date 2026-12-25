package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screen to send (sendall.go, openspec/changes/archive/2026-12-17-tui-redesign design-send.md 2 章).

// sendAllPV is another person's pull request with the user's draft (in), an agent's
// proposal (out) and a memo left out before (not sent).
func sendAllPV(id string) readmodel.ReviewPreview {
	pv := reviewPV()
	pv.ChangeID = id
	pv.Lines = []readmodel.ReviewItem{
		{ThreadID: "t1", ReplyID: "r1", Label: "a.go:3 (RIGHT)", Path: "a.go", Line: 3, Body: "mine", CanSend: true, Selected: true},
		{ThreadID: "t2", ReplyID: "r2", Label: "a.go:4 (RIGHT)", Path: "a.go", Line: 4, Body: "agent's", AuthorKind: "agent",
			CanSend: true, Proposal: true},
		{ThreadID: "t3", ReplyID: "r3", Label: "a.go:5 (RIGHT)", Path: "a.go", Line: 5, Body: "kept", CanSend: true, Memo: true},
	}
	return pv
}

// The rows to begin with, + (the memo too, not the proposal) and - (all out), on the
// screen only: nothing is written (the Model has no Review to write with).
func TestSendAllPicks(t *testing.T) {
	t.Parallel()
	m := reviewModel(sendAllPV("c1"))
	ss := reviewSendOf(m)
	out := ansiStrip(strings.Join(ss.lines(m, 120, 40), "\n"))
	for _, want := range []string{"送るもの (1/2)", "[✓] 行のコメント  a.go:3 (RIGHT)", "[ ] 行のコメント  a.go:4 (RIGHT)", "◆ agent",
		"送らないもの", "ローカルのメモ 1 件", "[ ] 行のコメント  a.go:5 (RIGHT)"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	ss.key(m, "+")
	if l := ss.rev.Lines; !l[0].Selected || l[1].Selected || !l[2].Selected {
		t.Errorf("+: %v %v %v", l[0].Selected, l[1].Selected, l[2].Selected)
	}
	ss.key(m, "-")
	for i, l := range ss.rev.Lines {
		if l.Selected {
			t.Errorf("-: row %d still in", i)
		}
	}
	// space puts the proposal in, one at a time.
	ss.sel = 1
	ss.key(m, "space")
	if !ss.rev.Lines[1].Selected {
		t.Error("space did not put the proposal in")
	}
	// The memo is the list's last row; space puts it back.
	ss.sel = 2
	ss.key(m, "space")
	if !ss.rev.Lines[2].Selected {
		t.Error("space did not put the memo back")
	}
}

// The whole text is raw to begin with, a hidden part is marked on the row and above the
// text, and m draws it.
func TestSendAllRawFirstAndHidden(t *testing.T) {
	t.Parallel()
	pv := sendAllPV("c1")
	pv.Lines[0].Body = "見えます\n\n[//]: # (secret)"
	pv.Lines[0].Hidden = []termsafe.Text{"リンクの参照の定義 1"}
	m, _ := viewModel(t, nil) // with a Markdown renderer
	ss := reviewSend(pv)
	m.pushView(ss)
	out := ansiStrip(strings.Join(ss.lines(m, 140, 40), "\n"))
	for _, want := range []string{"原文 (m で整形)", "[//]: # (secret)", "⚠ GitHub では見えない部分・外の画像を含む", "⚠ あなた"} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	ss.key(m, "m")
	if out := ansiStrip(strings.Join(ss.lines(m, 140, 40), "\n")); !strings.Contains(out, "整形 (m で原文)") {
		t.Errorf("m: %s", out)
	}
}

// Under 100 cells the list and the whole text take turns (tab).
func TestSendAllNarrowTab(t *testing.T) {
	t.Parallel()
	m := reviewModel(sendAllPV("c1"))
	m.width, m.height = 80, 24
	ss := reviewSendOf(m)
	out := ansiStrip(strings.Join(ss.lines(m, 80, 20), "\n"))
	if !strings.Contains(out, "送るもの") || strings.Contains(out, "送る文 (全文)") {
		t.Fatalf("list: %s", out)
	}
	// tab is in ? (openspec key-hints design-screens.md 2.6), not on the line.
	if !helpHasKey(m, ss, "tab") {
		t.Errorf("no tab in the key list")
	}
	ss.key(m, "tab")
	out = ansiStrip(strings.Join(ss.lines(m, 80, 20), "\n"))
	if strings.Contains(out, "送るもの") || !strings.Contains(out, "送る文 (全文)") || !strings.Contains(out, "mine") {
		t.Fatalf("text: %s", out)
	}
}

// enter goes to the row's line on the diff, the screen to send is in the history, and H
// comes back to it with its choices and its row.
func TestSendAllEnterAndBack(t *testing.T) {
	t.Parallel()
	p := &fakeSender{}
	m, c := viewModel(t, func(o *Options) { o.Publish = p })
	m.update(reviewPrep(c.ov.ID, sendAllPV(c.ov.ID), nil))
	ss := reviewSendOf(m)
	if ss == nil {
		t.Fatal("not opened")
	}
	ss.key(m, "-") // a choice made on the screen, kept when it comes back
	typ(m, "enter")
	if !onTop[*diffView](m) || m.dview.fromSend == nil {
		t.Fatalf("enter: %T, from send %v", m.top(), m.dview.fromSend)
	}
	if out := m.render(); !strings.Contains(out, "← 送る前の確認 (1/3)") {
		t.Errorf("no way back shown:\n%s", out)
	}
	typ(m, "H")
	back := reviewSendOf(m)
	if back == nil || !onTop[*sendAllView](m) {
		t.Fatalf("H: %T", m.top())
	}
	if back.rev.Lines[0].Selected || back.sel != 0 {
		t.Errorf("came back changed: picked %v row %d", back.rev.Lines[0].Selected, back.sel)
	}
	if m.dview.fromSend != nil {
		t.Error("the diff kept the marks of the screen to send")
	}
}

// While the screen is read again, enter waits; a read that comes in while the screen is
// left for the diff stays left, with the choices made on it, and the diff stays on top.
func TestSendAllReadWhileOnTheDiff(t *testing.T) {
	t.Parallel()
	p := &fakeSender{}
	m, c := viewModel(t, func(o *Options) { o.Publish = p })
	m.update(reviewPrep(c.ov.ID, sendAllPV(c.ov.ID), nil))
	ss := reviewSendOf(m)
	ss.key(m, "-")
	ss.loading = true
	if cmd := ss.key(m, "enter"); cmd != nil || !onTop[*sendAllView](m) || !strings.Contains(m.status, "読み直しています") {
		t.Fatalf("enter while read again: %T status %q", m.top(), m.status)
	}
	ss.loading = false
	typ(m, "enter")
	if !onTop[*diffView](m) || m.sendKept != ss {
		t.Fatalf("enter: %T", m.top())
	}
	m.update(reviewPrep(c.ov.ID, sendAllPV(c.ov.ID), nil))
	if !onTop[*diffView](m) || viewOf[*sendAllView](m) != nil {
		t.Fatalf("the read opened the screen on the diff: %T", m.top())
	}
	if k := m.sendKept; k == nil || k == ss || k.rev.Lines[0].Selected {
		t.Fatalf("the screen kept: %+v", k)
	}
}
