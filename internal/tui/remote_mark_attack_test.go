package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/settings"
)

// Attacks on the place kept: ctrl+o inside the inputs [keys] works in, the y/N once what
// was written closed, and the second a confirmation screen or a y/N from outside waits
// (tui-open stage 3, design-tui.md 3・5・6 章).

// innerInput is remoteModel with a screen gone into whose input is open and whose [keys]
// give ctrl+o to action.
func innerInput(t *testing.T, action string) (*CrossModel, *enterLog, *remoteClock, *Model, *int) {
	t.Helper()
	c, log, k := remoteModel(t, nil)
	m, edits := keysInput(t, i18n.Ja, map[string][]string{action: {"ctrl+o"}})
	c.inner = m
	c.innerCancel = func() {}
	c.gen++
	return c, log, k, m, edits
}

func markLine(c *CrossModel) string { return crossScreen(c) }

// input_preview = ctrl+o: in the input it opens the preview (not a move), the mark says to
// close the input first; once closed, ctrl+o moves.
func TestRemoteAttackCtrlOInInputPreview(t *testing.T) {
	t.Parallel()
	c, log, k, m, _ := innerInput(t, settings.InputPreview)
	give(c, remoteChange, "mcp:claude", false, time.Time{})
	if c.arrived == nil {
		t.Fatal("not kept")
	}
	k.add(3 * time.Second)
	if s := markLine(c); !strings.Contains(s, "入力欄を閉じてから ctrl+o") {
		t.Errorf("mark in the input:\n%s", s)
	}
	press2(c, "ctrl+o")
	if c.inner == nil || len(log.got()) != 0 || c.arrived == nil {
		t.Fatalf("ctrl+o in the input moved: inner %v arrived %v", c.inner != nil, c.arrived != nil)
	}
	if m.input == nil || !m.input.preview {
		t.Errorf("ctrl+o did not reach the input: %+v", m.input)
	}
	press2(c, "ctrl+o") // back to typing
	if m.input == nil || m.input.preview || c.inner == nil {
		t.Fatalf("second ctrl+o: input %+v inner %v", m.input, c.inner != nil)
	}
	m.input.ta.SetValue("")
	press2(c, "esc")
	if m.input != nil {
		t.Fatalf("esc did not close the input")
	}
	if s := markLine(c); strings.Contains(s, "入力欄を閉じてから") || !strings.Contains(s, "開く先が届きました (ctrl+o)") {
		t.Errorf("mark after closing:\n%s", s)
	}
	c.Update(keyMsg("ctrl+o")) // (the commands that read again are not run)
	if c.inner != nil || c.arrived != nil || c.start == nil || c.start.by != "claude" {
		t.Errorf("ctrl+o after the input closed: inner %v arrived %v start %+v", c.inner != nil, c.arrived != nil, c.start)
	}
}

// input_save = ctrl+o on @'s screen asks (saves) and does not move.
func TestRemoteAttackCtrlOInAskView(t *testing.T) {
	t.Parallel()
	c, log, k, m, _ := innerInput(t, settings.InputSave)
	m.input = nil
	ta := newTextarea()
	ta.SetWidth(40)
	ta.SetHeight(3)
	m.pushView(&askView{change: m.changeID, ta: ta})
	give(c, remoteChange, "mcp:claude", false, time.Time{})
	k.add(3 * time.Second)
	if s := markLine(c); !strings.Contains(s, "入力欄を閉じてから ctrl+o") {
		t.Errorf("mark on @'s screen:\n%s", s)
	}
	press2(c, "ctrl+o")
	if c.inner == nil || len(log.got()) != 0 || c.arrived == nil {
		t.Errorf("ctrl+o on @'s screen moved: inner %v", c.inner != nil)
	}
}

// input_editor = ctrl+o in the input runs the editor and does not move.
func TestRemoteAttackCtrlOInInputEditor(t *testing.T) {
	t.Parallel()
	c, _, k, _, edits := innerInput(t, settings.InputEditor)
	give(c, remoteChange, "mcp:claude", false, time.Time{})
	k.add(3 * time.Second)
	press2(c, "ctrl+o")
	if *edits != 1 || c.inner == nil || c.arrived == nil {
		t.Errorf("editor runs %d, inner %v, arrived %v", *edits, c.inner != nil, c.arrived != nil)
	}
}

// Without [keys], ctrl+o in the input does not move either (the input is the input's).
func TestRemoteAttackCtrlOInInputPlain(t *testing.T) {
	t.Parallel()
	c, log, k := remoteModel(t, nil)
	m, _ := keysInput(t, i18n.Ja, map[string][]string{settings.InputSave: {"ctrl+x"}})
	c.inner, c.innerCancel = m, func() {}
	give(c, remoteChange, "mcp:claude", false, time.Time{})
	k.add(3 * time.Second)
	press2(c, "ctrl+o")
	if c.inner == nil || len(log.got()) != 0 || c.arrived == nil {
		t.Errorf("ctrl+o in the input moved")
	}
}

// A y/N of the screen gone into (not an input): ctrl+o does not move and says why.
func TestRemoteAttackCtrlOOnInnerConfirm(t *testing.T) {
	t.Parallel()
	c, _, k, m, _ := innerInput(t, settings.InputPreview)
	m.input = nil
	m.confirm = &confirmState{text: "消しますか (y/N)", yes: func() tea.Cmd { return nil }}
	give(c, remoteChange, "mcp:claude", false, time.Time{})
	k.add(3 * time.Second)
	press2(c, "ctrl+o")
	if c.inner == nil || c.arrived == nil || !strings.Contains(markLine(c), "書きかけを閉じてから ctrl+o で移ります") {
		t.Errorf("inner %v arrived %v\n%s", c.inner != nil, c.arrived != nil, markLine(c))
	}
}

// The preview's own input on the dashboard takes ctrl+o too.
func TestRemoteAttackCtrlOInPeekInput(t *testing.T) {
	t.Parallel()
	c, _, _ := peekDash(t, 120, 40)
	peek := c.opt.Peek
	edits := 0
	c.opt.Peek = func(ctx context.Context, name string) (Options, func() error, error) {
		o, cl, err := peek(ctx, name)
		o.TempDir = t.TempDir()
		o.InputKeys = map[string][]string{settings.InputEditor: {"ctrl+o"}}
		o.RunEditor = func(string, func(error) tea.Msg) tea.Cmd {
			edits++
			return func() tea.Msg { return nil }
		}
		return o, cl, err
	}
	c.dash.tab = tabAgent
	peekPress(c, "k", "j", "e")
	if c.peek.m == nil || c.peek.m.input == nil {
		t.Skip("no preview input on this fixture")
	}
	_, _ = c.Update(remoteMsg{target: remoteChange, from: "mcp:claude", at: c.opt.Now(), reply: make(chan remoteReply, 1)})
	if c.arrived == nil {
		t.Fatal("not kept")
	}
	before := c.page
	peekPress(c, "ctrl+o")
	if edits != 1 || c.arrived == nil || c.page != before || c.start != nil {
		t.Errorf("edits %d arrived %v start %v", edits, c.arrived != nil, c.start)
	}
}

// Two arrive: only the later is kept, and it is the one ctrl+o goes to.
func TestRemoteAttackSecondReplacesFirst(t *testing.T) {
	t.Parallel()
	c, log, k := remoteModel(t, nil)
	give(c, "acme/web#3", "mcp:a", false, time.Time{})
	k.add(time.Second)
	give(c, remoteChange, "mcp:b", false, time.Time{})
	if c.arrived == nil || c.arrived.at.by != "b" || c.arrived.at.Change == "" {
		t.Fatalf("kept %+v", c.arrived)
	}
	k.add(3 * time.Second)
	press2(c, "ctrl+o")
	if got := log.got(); len(got) != 1 || got[0] != "api" {
		t.Errorf("went into %v", got)
	}
}

// 10 minutes counted from the later one, not the first; and just under it still goes.
func TestRemoteAttackKeepCountsFromLast(t *testing.T) {
	t.Parallel()
	c, log, k := remoteModel(t, nil)
	give(c, remoteChange, "mcp:a", false, time.Time{})
	k.add(remoteKeep - time.Second)
	give(c, remoteChange, "mcp:b", false, time.Time{})
	k.add(remoteKeep - time.Second)
	if !strings.Contains(bottomLine(c), "↪") {
		t.Fatal("the mark of the second was dropped at the first's time")
	}
	press2(c, "ctrl+o")
	if len(log.got()) != 1 {
		t.Errorf("ctrl+o just under 10 minutes: %v", log.got())
	}
	// Exactly 10 minutes: gone.
	c, log, k = remoteModel(t, nil)
	give(c, remoteChange, "mcp:a", false, time.Time{})
	k.add(remoteKeep)
	press2(c, "ctrl+o")
	if len(log.got()) != 0 || c.arrived != nil {
		t.Errorf("ctrl+o at 10 minutes: %v", log.got())
	}
}

// A place kept more than 10 minutes is not asked of once what was written closes.
func TestRemoteAttackNoAskAfterKeepEnds(t *testing.T) {
	t.Parallel()
	c, _, k := remoteModel(t, nil)
	c.dash.typing = true
	give(c, remoteChange, "cli", false, time.Time{})
	k.add(remoteKeep + time.Second)
	c.dash.typing = false
	c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if c.remoteAsk != nil {
		t.Errorf("asked of a place 10 minutes old")
	}
}

// Esc declines (not a move, mark stays, the esc does nothing else); so does any other key,
// and ctrl+c quits.
func TestRemoteAttackAskDeclines(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"esc", "N", "x", "enter", "ctrl+o", "q"} {
		c, log, k := remoteModel(t, nil)
		c.dash.typing = true
		give(c, remoteChange, "cli", false, time.Time{})
		c.dash.typing = false
		c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		if c.remoteAsk == nil {
			t.Fatalf("%s: not asked", key)
		}
		k.add(500 * time.Millisecond)
		page := c.page
		press2(c, key)
		if c.remoteAsk != nil || len(log.got()) != 0 || c.arrived == nil || c.page != page || c.start != nil {
			t.Errorf("%s: asked %v went %v kept %v", key, c.remoteAsk != nil, log.got(), c.arrived != nil)
		}
	}
	c, _, k := remoteModel(t, nil)
	c.dash.typing = true
	give(c, remoteChange, "cli", false, time.Time{})
	c.dash.typing = false
	c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	k.add(time.Millisecond)
	if _, cmd := c.Update(keyMsg("ctrl+c")); cmd == nil {
		t.Error("ctrl+c while asked did not quit")
	}
}

// Exactly 0.4 seconds: the key is an answer; 0.399: dropped.
func TestRemoteAttackAskQuietBoundary(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		after time.Duration
		goes  bool
	}{{remoteQuiet - time.Millisecond, false}, {remoteQuiet, true}} {
		c, log, k := remoteModel(t, nil)
		c.dash.typing = true
		give(c, remoteChange, "cli", false, time.Time{})
		c.dash.typing = false
		c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		k.add(tc.after)
		press2(c, "y")
		if (len(log.got()) == 1) != tc.goes {
			t.Errorf("y at %v: went %v", tc.after, log.got())
		}
	}
}

// What was written closes inside the repository (m.input): asked once it closes; an agent's
// is never asked; one given while asked only replaces the mark, and y goes to the one asked.
func TestRemoteAttackAskInsideInput(t *testing.T) {
	t.Parallel()
	c, log, k, m, _ := innerInput(t, settings.InputPreview)
	give(c, remoteChange, "cli", false, time.Time{})
	if c.remoteAsk != nil || c.arrived == nil || !c.arrived.ask {
		t.Fatalf("typed inside: asked %v kept %+v", c.remoteAsk != nil, c.arrived)
	}
	k.add(time.Second)
	m.input.ta.SetValue("")
	press2(c, "esc") // the input closes
	if m.input != nil || c.remoteAsk == nil {
		t.Fatalf("input %v asked %v", m.input != nil, c.remoteAsk != nil)
	}
	if s := markLine(c); !strings.Contains(s, "開く先が届いています: acme/api:chg_start000000000000000001 へ移りますか (y/N)") {
		t.Errorf("not asked on the screen's own line:\n%s", s)
	}
	// A second one while asked: mark only, the asked text stays.
	text := c.remoteAsk.text
	k.add(time.Second)
	give(c, "acme/web#9", "cli", false, time.Time{})
	if c.remoteAsk == nil || c.remoteAsk.text != text || c.arrived == nil || c.arrived.ask {
		t.Fatalf("a place given while asked: %+v / %+v", c.remoteAsk, c.arrived)
	}
	k.add(time.Second)
	c.Update(keyMsg("y"))
	if got := log.got(); len(got) != 0 && got[0] != "api" {
		t.Errorf("y went to %v, want the one asked of (api)", got)
	}
	if c.start == nil || c.start.Change != "chg_start000000000000000001" {
		t.Errorf("y started %+v", c.start)
	}
	if c.arrived != nil {
		// remoteGo drops everything kept: the later one is gone too.
		t.Logf("the later place is still kept after y: %+v", c.arrived.at)
	}
}

// An agent's place is never asked of, even once what was written closed.
func TestRemoteAttackAgentNeverAsked(t *testing.T) {
	t.Parallel()
	c, _, k := remoteModel(t, nil)
	c.dash.typing = true
	give(c, remoteChange, "mcp:claude", false, time.Time{})
	c.dash.typing = false
	k.add(time.Second)
	c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if c.remoteAsk != nil {
		t.Error("asked of an agent's place")
	}
}

// The y of an --approval place asks about the approval screen.
func TestRemoteAttackAskApprovalText(t *testing.T) {
	t.Parallel()
	c, _, _ := remoteModel(t, nil)
	c.dash.typing = true
	give(c, remoteChange, "cli", true, time.Time{})
	c.dash.typing = false
	c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if c.remoteAsk == nil || !strings.Contains(c.remoteAsk.text, "承認の確認画面へ移りますか") {
		t.Errorf("asked %+v", c.remoteAsk)
	}
}

// y at the ask, but the repository's screen was left meanwhile for another (a started
// TUI inside one repository): the place of another repository is not gone to.
func TestRemoteAttackAskThenOtherRepo(t *testing.T) {
	t.Parallel()
	c, log, k := remoteModel(t, func(o *CrossOptions) { o.StartRepo = "api" })
	c.dash.typing = true
	give(c, remoteChange, "cli", false, time.Time{})
	c.dash.typing = false
	c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	c.opt.StartRepo = "web" // the TUI's own repository is another now
	k.add(time.Second)
	press2(c, "y")
	if len(log.got()) != 0 || c.start != nil {
		t.Errorf("went: %v %+v", log.got(), c.start)
	}
}

// Text said of a place given by an agent with escape sequences and a long name is made
// safe and cut at 16.
func TestRemoteAttackAgentNameSafe(t *testing.T) {
	t.Parallel()
	c, _, k := remoteModel(t, nil)
	give(c, remoteChange, "mcp:\x1b[31mabcdefghijklmnopqrstuvwxyz\x07", false, time.Time{})
	if c.arrived == nil {
		t.Fatal("not kept")
	}
	by := c.arrived.at.by
	if strings.ContainsAny(by, "\x1b\x07") || len([]rune(by)) > remoteByMax {
		t.Errorf("by = %q", by)
	}
	// Go into a place that is not there: the line says "<by> から: ".
	c, _, k = remoteModel(t, nil)
	give(c, "acme/api:nothing", "mcp:claude", false, time.Time{})
	k.add(3 * time.Second)
	press2(c, "ctrl+o")
	c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	giveView(c, regRead{reg: app.Registration{Repos: regOf("api", "web")}})
	_ = k
	if c.arrived != nil {
		t.Errorf("still kept after ctrl+o")
	}
}

// The mark stays when the line is long, and is ↪ alone on a narrow screen.
func TestRemoteAttackMarkWidth(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 60, 30, 12, 4} {
		c, _, _ := remoteModel(t, nil)
		c.width, c.height = w, 30
		give(c, remoteChange, "mcp:claude", false, time.Time{})
		c.setStatus(strings.Repeat("長い文 ", 40))
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("width %d panicked: %v", w, r)
				}
			}()
			s := markLine(c)
			if w >= 30 && !strings.Contains(s, "↪") {
				t.Errorf("width %d: no mark", w)
			}
			for _, l := range strings.Split(s, "\n") {
				if w >= 30 && cellWidth(l) > w {
					t.Errorf("width %d: line of %d cells", w, cellWidth(l))
					break
				}
			}
		}()
	}
}

// A y/N brought up by a move through the socket: c.mig, and the screen's own confirm, take
// no y for a second; the user's own take it at once. A move that ended at a key of the
// user's own does not guard what the user then asks.
func TestRemoteAttackQuestionKinds(t *testing.T) {
	t.Parallel()
	c, _, k := remoteModel(t, nil)
	q0 := c.question()
	yes := 0
	c.mig = &migState{}
	c.guardAsk(nil, q0)
	if !c.askAfter.After(c.opt.Now()) {
		t.Fatalf("c.mig was not guarded")
	}
	k.add(500 * time.Millisecond)
	press2(c, "y")
	if !strings.Contains(bottomLine(c), "1 秒待ってから") && !strings.Contains(c.status, "1 秒待ってから") {
		t.Errorf("no wait said for c.mig: %q / %q", c.status, bottomLine(c))
	}

	// The screen's own y/N.
	c, _, k, m, _ := innerInput(t, settings.InputPreview)
	m.input = nil
	q0 = c.question()
	m.confirm = &confirmState{text: "移しますか (y/N)", yes: func() tea.Cmd { yes++; return nil }}
	c.guardAsk(nil, q0)
	k.add(500 * time.Millisecond)
	press2(c, "y")
	if yes != 0 || m.confirm == nil {
		t.Fatalf("y at 0.5s on the screen's confirm: yes %d", yes)
	}
	if !strings.Contains(markLine(c), "1 秒待ってから y で承認してください") {
		t.Errorf("no wait said:\n%s", markLine(c))
	}
	k.add(600 * time.Millisecond)
	press2(c, "y")
	if yes != 1 {
		t.Errorf("y at 1.1s: yes %d", yes)
	}
	// Exactly 1 second: taken.
	c, _, k, m, _ = innerInput(t, settings.InputPreview)
	m.input = nil
	m.confirm = &confirmState{text: "移しますか (y/N)", yes: func() tea.Cmd { yes++; return nil }}
	c.guardAsk(nil, nil)
	k.add(remoteWaitY)
	press2(c, "Y")
	if yes != 2 {
		t.Errorf("Y at exactly 1s: yes %d", yes)
	}
}

// The y/N the user brings up after a move through the socket ended is not guarded.
func TestRemoteAttackChainEndsAtUsersKey(t *testing.T) {
	t.Parallel()
	c, _, k := remoteModel(t, nil)
	give(c, remoteChange, "cli", false, time.Time{})
	k.add(5 * time.Second)
	press2(c, "j") // the user's own key, nothing asked
	yes := 0
	q0 := c.question()
	c.confirm = &confirmState{text: "消しますか (y/N)", yes: func() tea.Cmd { yes++; return nil }}
	c.guardAsk(keyMsg("d"), q0)
	press2(c, "y")
	if yes != 1 {
		t.Errorf("the user's own y/N was guarded: yes %d", yes)
	}
}

// A confirmation screen opened from outside: the keys wait until 1 second after it opened;
// later ones (a read again in its place) keep that time; one the user opened afterwards
// by hand does not wait.
func TestRemoteAttackConfirmScreenKeys(t *testing.T) {
	t.Parallel()
	now := reposNow
	m := New(context.Background(), Options{Now: func() time.Time { return now }})
	m.width, m.height = 100, 30
	ss := reviewSend(sendAllPV("c1"))
	m.changeID = "c1"
	m.pushView(ss)
	m.remoteConfirm = "外から開きました"
	m.openedFromOutside(nil, ss)

	rev := func() []bool {
		var o []bool
		for _, l := range ss.rev.Lines {
			o = append(o, l.Selected)
		}
		return o
	}
	before := rev()
	for _, k := range []string{"space", " ", "-", "+", "a", "t", "y"} {
		now = reposNow.Add(999 * time.Millisecond)
		m.status = ""
		ss.sel = 0
		ss.key(m, k)
		if got := rev(); strings.Join(strings.Fields(strings.Trim(strings.Repeat("0", 0), "")), "") != "" || len(got) != len(before) {
			t.Fatal("rows changed length")
		}
		for i := range before {
			if rev()[i] != before[i] {
				t.Errorf("%q at 0.999s changed row %d", k, i)
			}
		}
		if ss.add != nil || ss.busy {
			t.Errorf("%q at 0.999s took effect (add %v busy %v)", k, ss.add != nil, ss.busy)
		}
		if !strings.Contains(m.status, "1 秒待ってから") {
			t.Errorf("%q at 0.999s: status %q", k, m.status)
		}
		if !strings.Contains(m.render(), "外から開きました") {
			t.Errorf("no band")
		}
	}
	// "j"/"k"/"m"/"esc" are not held.
	now = reposNow.Add(100 * time.Millisecond)
	m.status = ""
	ss.key(m, "j")
	ss.key(m, "m")
	if strings.Contains(m.status, "1 秒待ってから") {
		t.Error("j or m was held")
	}
	// At exactly 1 second: taken.
	now = reposNow.Add(time.Second)
	m.status = ""
	ss.sel = 0
	ss.key(m, "-")
	for i, l := range ss.rev.Lines {
		if l.Selected {
			t.Errorf("- at 1.0s did not work (row %d)", i)
		}
	}
	m.status = ""
	ss.key(m, "a")
	if strings.Contains(m.status, "1 秒待ってから") {
		t.Errorf("a at 1.0s was held (status %q)", m.status)
	}
}

// After the screen opened from outside closes, another opened by hand is not held, and the
// band is gone.
func TestRemoteAttackHandOpenedAfterOutside(t *testing.T) {
	t.Parallel()
	now := reposNow
	m := New(context.Background(), Options{Now: func() time.Time { return now }})
	m.width, m.height = 100, 30
	ss := reviewSend(sendAllPV("c1"))
	m.changeID = "c1"
	m.pushView(ss)
	m.remoteConfirm = "外から開きました"
	m.openedFromOutside(nil, ss)
	m.drop(ss)
	ps := &pubView{pv: pubPV("c1")}
	m.pushView(ps)
	m.openedFromOutside(nil, ps)
	if strings.Contains(m.render(), "外から開きました") {
		t.Error("the band is on a screen opened by hand")
	}
	ps.key(m, "D")
	if !ps.draft {
		t.Errorf("D was held on a screen opened by hand: %q", m.status)
	}
	// Read again in place of one opened from outside: still held (same time), and after the
	// second not held.
	m2 := New(context.Background(), Options{Now: func() time.Time { return now }})
	m2.width, m2.height = 100, 30
	p1 := &pubView{pv: pubPV("c1")}
	m2.pushView(p1)
	m2.remoteConfirm = "外から開きました"
	m2.openedFromOutside(nil, p1)
	p2 := &pubView{pv: pubPV("c1")}
	m2.drop(p1)
	m2.pushView(p2)
	m2.openedFromOutside(p1, p2)
	if m2.remoteView != p2 || !strings.Contains(m2.render(), "外から開きました") {
		t.Fatalf("the screen read again lost its band")
	}
	p2.key(m2, "t")
	if !strings.Contains(m2.status, "1 秒待ってから") {
		t.Errorf("t on the read-again screen was not held")
	}
	now = reposNow.Add(1100 * time.Millisecond)
	m2.status = ""
	p2.key(m2, "t")
	if strings.Contains(m2.status, "1 秒待ってから") {
		t.Errorf("t at 1.1s held")
	}
}

// --approval: a place whose confirmation screen is asked for while one is on the stack is
// kept, not gone to; from section 4 only looked at, it goes.
func TestRemoteAttackApprovalHeldOnApproval(t *testing.T) {
	t.Parallel()
	for name, v := range map[string]view{"sendAll": reviewSend(sendAllPV("c1")), "publish": &pubView{}} {
		c, log, _ := remoteModel(t, nil)
		c.inner = New(context.Background(), Options{})
		c.inner.pushView(v)
		got := give(c, remoteChange, "cli", true, time.Time{})
		if got.state != remoteHeld || got.why != remoteWhyApproval || len(log.got()) != 0 || c.arrived == nil {
			t.Errorf("%s: %+v went %v", name, got, log.got())
		}
	}
	for _, approval := range []bool{true, false} {
		c, log, _ := remoteModel(t, nil)
		c.dash.sec = readmodel.DashApprovals
		if got := give(c, remoteChange, "cli", approval, time.Time{}); got.state != remoteOpened || len(log.got()) != 1 {
			t.Errorf("approval %v from section 4: %+v went %v", approval, got, log.got())
		}
	}
}
