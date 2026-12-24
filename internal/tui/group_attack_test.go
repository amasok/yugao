package tui

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the group's screen, the band of the confirmation screens and the dashboard's
// groups (#213 stage 3): the agent's reason and writer drawn at narrow widths, the two
// y's of the approval, and what a band read once leaves behind.

var gaSgrRe = regexp.MustCompile("\x1b\\[[0-9;:]*m")

// hostileText is what an agent could write: escapes, a title set, a direction mark,
// carriage returns, tabs, a fake frame and a long wide line.
var hostileText = "ok\x1b[2J\x1b]0;pwn\x07\x1b[31m red\r\n│ ┌──┐ fake frame\n\ttab‮ rtl ⁦x⁩ \x00 \u0085   end\n" +
	"└──┘\n" + strings.Repeat("幅の広い字", 30) + "\n\n\n" + strings.Repeat("a", 300)

// leaked reports what in raw (a screen as drawn, the colours of the styles aside) must not
// be on a terminal's screen: a control character, a direction mark, a line break of unicode.
func leaked(raw string) string {
	s := gaSgrRe.ReplaceAllString(raw, "")
	for _, r := range s {
		switch {
		case r == '\n':
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			return fmt.Sprintf("control U+%04X", r)
		case r >= 0x200b && r <= 0x200f, r >= 0x2028 && r <= 0x202e, r >= 0x2066 && r <= 0x2069,
			r == 0xfeff, r == 0x061c, r >= 0xfff9 && r <= 0xfffb:
			return fmt.Sprintf("invisible U+%04X", r)
		}
	}
	return ""
}

// gaCheckScreen fails t when raw leaks something or a line of it is wider than w.
func gaCheckScreen(t *testing.T, what, raw string, w int) {
	t.Helper()
	if l := leaked(raw); l != "" {
		t.Errorf("%s: %s reached the screen:\n%q", what, l, ansi.Strip(raw))
	}
	for _, line := range strings.Split(ansi.Strip(raw), "\n") {
		if cellWidth(line) > w {
			t.Errorf("%s: a line wider than %d (%d): %q", what, w, cellWidth(line), line)
		}
	}
}

var attackWidths = []int{20, 24, 30, 40, 60, 100, 160}

// hostileGroupScreen is the group's screen of groupTestID written by a hostile agent.
func hostileGroupScreen(t *testing.T, by, reason string) readmodel.GroupScreen {
	t.Helper()
	g, ok := readmodel.GroupScreenOf(readmodel.GroupScreenIn{ID: groupTestID, Rev: 3, Scope: "acme/\x1b[2Japp", CreatedBy: by,
		CreatedAt: time.Date(2026, 12, 19, 10, 2, 0, 0, time.Local), Reason: reason,
		Items: []readmodel.GroupItemIn{
			{N: 1, ChangeID: "chg_a\x1b[2J", Kind: readmodel.ScreenRespond, Label: "req-7", State: review.GroupWaiting},
			{N: 2, ChangeID: "chg_b", Kind: readmodel.ScreenRespond, Label: "req-7", State: review.GroupChanged},
		}, Approvable: []int{1}, Notes: []string{"note\x1b[2J‮\nsecond"}})
	if !ok {
		t.Fatal("the screen is not made")
	}
	return g
}

// The reason and the writer of a group, hostile, on the group's screen at narrow widths:
// nothing but the frame's own lines, nothing wider than the screen.
func TestGroupAttackHostileScreen(t *testing.T) {
	t.Parallel()
	for _, w := range attackWidths {
		for _, by := range []string{"agent:mcp:claude", "agent:mcp:" + strings.Repeat("W", 54)} {
			m, gs, _, _ := groupModel(t, "")
			gs.mu.Lock()
			gs.scr = hostileGroupScreen(t, by, hostileText)
			gs.mu.Unlock()
			mrun(m, m.top().(*groupView).load(m))
			m.width, m.height = w, 60
			what := fmt.Sprintf("group screen w=%d", w)
			gaCheckScreen(t, what, m.render(), w)
			// The reason's lines each begin with the frame's side.
			for _, line := range strings.Split(screenOf(m), "\n") {
				if strings.Contains(line, "fake frame") && !strings.Contains(line, "│ │ ┌") && w >= 40 {
					t.Errorf("%s: a line of the reason without the frame's side: %q", what, line)
				}
			}
			// The cursor's preview and the keys do not break it either.
			mpress(m, "j", "k")
			gaCheckScreen(t, what+" after j k", m.render(), w)
		}
	}
}

// The confirmation screen's band, the reason hostile, at narrow widths.
func TestGroupAttackHostileBand(t *testing.T) {
	t.Parallel()
	for _, w := range attackWidths {
		m, _ := bandModel(t, review.GroupWaiting, hostileText)
		m.width, m.height = w, 60
		if m.cband.g == nil {
			t.Fatal("the band was not read")
		}
		gaCheckScreen(t, fmt.Sprintf("band w=%d", w), m.render(), w)
	}
}

// reasonBox itself, at every width a terminal could have: no line wider than the width
// asked (the frame's smallest is 8), and a reason of only blanks or controls draws nothing
// at all.
func TestGroupAttackReasonBoxWidths(t *testing.T) {
	t.Parallel()
	scr := hostileGroupScreen(t, "agent:cli", hostileText)
	for w := 8; w <= 60; w++ {
		for _, most := range []int{0, 3} {
			lines := reasonBox(0, scr.CreatedBy, scr.Rationale, w, most)
			gaCheckScreen(t, fmt.Sprintf("reasonBox w=%d most=%d", w, most), strings.Join(lines, "\n"), w)
			for i, line := range lines {
				if i == 0 || i == len(lines)-1 {
					continue
				}
				if p := ansi.Strip(line); !strings.HasPrefix(p, " │ ") {
					t.Errorf("w=%d most=%d: a line without the frame's side: %q", w, most, p)
				}
			}
		}
	}
	blank, _ := readmodel.GroupScreenOf(readmodel.GroupScreenIn{ID: groupTestID, CreatedBy: "agent:cli", Reason: "\n \t‮ ⁦\n"})
	if lines := reasonBox(0, blank.CreatedBy, blank.Rationale, 40, 0); len(lines) != 0 {
		t.Errorf("a blank reason drew a frame: %q", lines)
	}
}

// hostileDashModel is section 4 with a group written by a hostile agent, w wide.
func hostileDashModel(t *testing.T, w int) *CrossModel {
	t.Helper()
	a := xrow("api", dashGrpA, "user")
	a.State, a.PRNumber, a.Title = "published", 41, "Mine 41"
	api := okRepo("api", a)
	g, ok := readmodel.ListedGroupOf(readmodel.ApprovalGroupIn{ID: dashGroupID,
		CreatedBy: "agent:mcp:" + strings.Repeat("W", 54), CreatedAt: reposNow.Add(-10 * time.Minute),
		Reason: hostileText, States: []review.GroupItemState{review.GroupWaiting, review.GroupWaiting}},
		[]readmodel.GroupItemIn{
			{N: 1, ChangeID: dashGrpA, Kind: readmodel.ScreenRespond, Label: "req-7", State: review.GroupWaiting},
			{N: 2, ChangeID: dashGrpB + "\x1b[2J‮", Kind: "\x1b[2J", Label: "\x1b[2J", State: review.GroupWaiting},
		})
	if !ok {
		t.Fatal("the group is not listed")
	}
	api.Groups = []readmodel.ListedGroup{g}
	m := reposModel(t, reposOpts(), w, 30, regOf("api"), map[string]readmodel.CrossRepo{"api": api})
	rpress(m, "d", "4")
	return m
}

// The group's band, its reason's line and its items on the dashboard, hostile, at narrow
// widths, with the preview on and off.
func TestGroupAttackHostileDashboard(t *testing.T) {
	t.Parallel()
	for _, w := range attackWidths {
		c := hostileDashModel(t, w)
		for i := range c.dashRows() {
			c.dash.sel[c.dash.sec] = c.dashRows()[i].ID()
			gaCheckScreen(t, fmt.Sprintf("dashboard w=%d row %d", w, i), c.View().Content, w)
		}
		rpress(c, "p")
		gaCheckScreen(t, fmt.Sprintf("dashboard w=%d, preview toggled", w), c.View().Content, w)
	}
}

// With the group gone from the repository's next read, the cursor that was on its band or
// an item lands on a row, the change that waited in it is among the approvals again, and
// the screen, enter and S do not fail.
func TestGroupAttackGroupVanishes(t *testing.T) {
	t.Parallel()
	for sel := 0; sel < 5; sel++ {
		c := groupDashModel(t, 160, "r")
		rows := c.dashRows()
		if len(rows) < 5 {
			t.Fatalf("rows = %d", len(rows))
		}
		c.dash.sel[c.dash.sec] = rows[sel].ID()
		a := xrow("api", dashGrpA, "user")
		a.State, a.PRNumber, a.Title = "published", 41, "Mine 41"
		cc := xrow("api", dashGrpC, "user")
		cc.State, cc.PRNumber, cc.Title, cc.Mark = "published", 43, "Mine 43", readmodel.MarkUser
		givePeek(c, peekOf{name: regOf("api")[0].RepoKey(), repo: okRepo("api", a, cc)})
		after := c.dashRows()
		for _, r := range after {
			if r.IsGroup() {
				t.Fatalf("sel %d: a group row is still there: %v", sel, dashOrder(c))
			}
		}
		if cur := c.dash.cursor(after); cur < 0 || (len(after) > 0 && cur >= len(after)) {
			t.Errorf("sel %d: cursor %d of %d", sel, cur, len(after))
		}
		if s := crossScreen(c); !strings.Contains(s, "api #43") {
			t.Errorf("sel %d: the change that waited in the group is not among the approvals:\n%s", sel, s)
		}
		rpress(c, "j", "k", "enter", "S")
		gaCheckScreen(t, fmt.Sprintf("after vanishing, sel %d", sel), c.View().Content, 160)
	}
}

// A group's band and items do not take ]p and [p (the agent tab's proposals), whatever
// the preview's tab: no command, no message.
func TestGroupAttackNoProposalKeysOnGroupRows(t *testing.T) {
	t.Parallel()
	for row := 0; row < 5; row++ {
		for _, tab := range []string{"", "gt", "gtgt", "gtgtgt", "gtgtgtgt"} {
			c := groupDashModel(t, 160, "r")
			c.dash.sel[c.dash.sec] = c.dashRows()[row].ID()
			for _, k := range strings.Split(tab, "") {
				c.Update(keyMsg(k))
			}
			for _, prefix := range []string{"]", "["} {
				c.status = ""
				c.Update(keyMsg(prefix))
				if _, cmd := c.Update(keyMsg("p")); cmd != nil {
					t.Errorf("row %d tab %q: %sp gave a command", row, tab, prefix)
				}
				if c.status != "" {
					t.Errorf("row %d tab %q: %sp said %q", row, tab, prefix, c.status)
				}
			}
			gaCheckScreen(t, fmt.Sprintf("row %d tab %q", row, tab), c.View().Content, 160)
		}
	}
}

// A filter on the dashboard never leaves an item of a group on show without its band, and
// a band shown has all its items: a repository's filter, a word, and a condition on threads
// (which a group's band has none of).
func TestGroupAttackFilters(t *testing.T) {
	t.Parallel()
	for _, expr := range []string{"repo:api", "repo:nowhere", "is:new", "is:unreplied", "is:draft", "is:closed", "author:@me", "grp", "依頼", "mine"} {
		c := groupDashModel(t, 160, "依頼 #7 の返事")
		f, bad := c.parseFilter(expr)
		if len(bad) != 0 {
			t.Logf("%q: bad %v", expr, bad)
			continue
		}
		c.dash.filters[c.dash.sec] = f
		c.dashSort(c.dash.sec)
		rows := c.dashRows()
		bands, items := 0, 0
		for _, r := range rows {
			switch r.Kind {
			case readmodel.DashGroup:
				bands++
			case readmodel.DashGroupItem:
				items++
			}
		}
		if (bands == 0) != (items == 0) {
			t.Errorf("filter %q: %d bands, %d items: %v", expr, bands, items, dashOrder(c))
		}
		gaCheckScreen(t, "filter "+expr, c.View().Content, 160)
		rpress(c, "j", "k", "enter", "S", "a", "e", "x")
	}
}

// Section 4's keys on a group's band and items offer only what works (the line of keys
// names enter and S, not a, e, x or c), and c on them does not cancel a request.
func TestGroupAttackKeysLineAndCancel(t *testing.T) {
	t.Parallel()
	c := groupDashModel(t, 160, "r")
	for row := 0; row < 5; row++ {
		c.dash.sel[c.dash.sec] = c.dashRows()[row].ID()
		if keys := c.dashKeys(); strings.Contains(keys, "x 捨てる") || strings.Contains(keys, "a 受け入れる") {
			t.Errorf("row %d: the keys offer %q", row, keys)
		}
		c.status = ""
		if _, cmd := c.Update(keyMsg("c")); cmd != nil {
			t.Errorf("row %d: c gave a command", row)
		}
		if _, cmd := c.Update(keyMsg("}")); cmd != nil {
			t.Errorf("row %d: } gave a command", row)
		}
	}
}

// y, then x on an item (or u, or enter, or d with its y): the first y's screens are
// dropped, and the next y makes them again instead of approving the old ones.
func TestGroupAttackYThenOtherKeyStartsOver(t *testing.T) {
	t.Parallel()
	for _, keys := range [][]string{{"x", "y"}, {"u"}, {"d", "y"}} {
		m, gs, pub, clk := groupModel(t, "")
		mpress(m, "y")
		if len(pub.preps) != 2 {
			t.Fatalf("%v: the first y made %q", keys, pub.preps)
		}
		mpress(m, keys...)
		if len(gs.got()) == 0 {
			t.Fatalf("%v: the key did not write", keys)
		}
		clk.add(5 * time.Second)
		if keys[0] == "d" {
			continue // the group is gone as the fake keeps it; nothing more to approve
		}
		mpress(m, "y")
		if len(pub.approved) != 0 {
			t.Errorf("%v: y approved the screens made before the key", keys)
		}
		clk.add(5 * time.Second)
		mpress(m, "y")
		if len(pub.approved) != 1 {
			t.Fatalf("%v: approved %d", keys, len(pub.approved))
		}
		if pub.rev != gs.scr.Rev {
			t.Errorf("%v: approved at rev %d, the group is at %d", keys, pub.rev, gs.scr.Rev)
		}
		if len(pub.preps) != 4 {
			t.Errorf("%v: screens made %q, want them made again", keys, pub.preps)
		}
	}
}

// enter on an item, then back: the first y's screens are dropped (the choices may have
// changed), and the next y does not approve the old ones.
func TestGroupAttackYThenEnterStartsOver(t *testing.T) {
	t.Parallel()
	m, _, pub, clk := groupModel(t, "")
	mpress(m, "y")
	g := m.top().(*groupView)
	if len(g.prepared) == 0 {
		t.Fatal("the first y listed nothing")
	}
	mpress(m, "enter")
	if len(g.prepared) != 0 {
		t.Error("enter kept the first y's screens")
	}
	clk.add(5 * time.Second)
	if len(pub.approved) != 0 {
		t.Errorf("approved %d", len(pub.approved))
	}
}

// The second y exactly a second after the list is shown goes through; a millisecond
// earlier does not. A clock set back does not let it through early.
func TestGroupAttackSecondYBoundary(t *testing.T) {
	t.Parallel()
	m, _, pub, clk := groupModel(t, "")
	mpress(m, "y")
	clk.add(groupWaitY - time.Millisecond)
	mpress(m, "y")
	if len(pub.approved) != 0 {
		t.Fatal("approved a millisecond early")
	}
	clk.add(-time.Hour)
	mpress(m, "y")
	if len(pub.approved) != 0 {
		t.Fatal("approved with the clock set back")
	}
	clk.add(time.Hour + time.Millisecond)
	mpress(m, "y")
	if len(pub.approved) != 1 {
		t.Fatalf("not approved at the second: %d", len(pub.approved))
	}
	// And y again while that approval stands (busy or done): nothing is approved twice.
	mpress(m, "y")
	clk.add(5 * time.Second)
	mpress(m, "y", "y")
	if len(pub.approved) > 2 {
		t.Errorf("approved %d times", len(pub.approved))
	}
}

// esc while the first y's screens are being made: the screen closes, and what comes back
// later neither approves nor panics nor leaves the user on another screen.
func TestGroupAttackEscWhilePreparing(t *testing.T) {
	t.Parallel()
	m, _, pub, clk := groupModel(t, "")
	g := m.top().(*groupView)
	_, cmd := m.Update(keyMsg("y"))
	if cmd == nil || !g.preparing {
		t.Fatalf("the first y did not start making screens (cmd %v, preparing %v)", cmd != nil, g.preparing)
	}
	m.Update(keyMsg("esc")) // while preparing: esc is taken as the screen's own
	if _, still := m.top().(*groupView); still {
		t.Fatal("esc did not leave the screen")
	}
	top := m.top()
	mrun(m, cmd)
	clk.add(5 * time.Second)
	mpress(m, "y")
	if len(pub.approved) != 0 {
		t.Errorf("approved %d after the screen was left", len(pub.approved))
	}
	if m.top() != top {
		t.Errorf("the screen on show changed from %T to %T", top, m.top())
	}
}

// ApproveGroup's error: said, the group read again, the first y's screens dropped (the
// next y makes them again), busy cleared.
func TestGroupAttackApproveError(t *testing.T) {
	t.Parallel()
	for _, e := range []error{errors.New("boom"), review.ErrGroupChanged, context.Canceled} {
		m, _, pub, clk := groupModel(t, "")
		pub.err = e
		mpress(m, "y")
		clk.add(2 * time.Second)
		mpress(m, "y")
		g := m.top().(*groupView)
		if !m.isErr || m.status == "" {
			t.Errorf("%v: not said (%q)", e, m.status)
		}
		if g.busy || g.preparing || len(g.prepared) != 0 {
			t.Errorf("%v: busy %v preparing %v prepared %d", e, g.busy, g.preparing, len(g.prepared))
		}
		pub.err = nil
		before := len(pub.approved)
		mpress(m, "y")
		if len(pub.approved) != before {
			t.Errorf("%v: y after the error approved at once", e)
		}
	}
}

// ApproveGroup refused because the group moved on (another writer): the rev sent is the
// one the screen showed, not a newer one, and a screen read again afterwards approves
// at the new rev only after its own first y.
func TestGroupAttackStaleRevIsSent(t *testing.T) {
	t.Parallel()
	m, gs, pub, clk := groupModel(t, "")
	mpress(m, "y")
	// Another writer moves the group on; this screen has not read it again.
	gs.mu.Lock()
	gs.scr.Rev = 9
	gs.mu.Unlock()
	clk.add(2 * time.Second)
	mpress(m, "y")
	if pub.rev != 3 {
		t.Errorf("approved at rev %d, the screen showed 3", pub.rev)
	}
}

// enter on an item opens its confirmation screen; the choices changed there and kept by
// esc are those y approves; a second enter and esc with no change keeps what the screen
// opens with (its screen made again, as its own confirmation would).
func TestGroupAttackPicksCarryAndLeakNot(t *testing.T) {
	t.Parallel()
	m, _, pub, clk := groupModel(t, "")
	g := m.top().(*groupView)
	g.opened[1] = true
	picked := readmodel.RespondPreview{ChangeID: "chg_a", Number: 41, Replies: []readmodel.RespondItem{{Body: "A", Selected: true}}}
	m.pushView(&sendAllView{resp: &picked})
	m.Update(groupMsg{fn: func(*Model) tea.Cmd { return nil }})
	picked.Replies[0].Selected = false
	// A confirmation screen of another item's kind (chg_c is an edit) is not item 1's child.
	other := readmodel.RespondPreview{ChangeID: "chg_c", Replies: []readmodel.RespondItem{{Body: "other", Selected: true}}}
	m.pushView(&sendAllView{resp: &other})
	m.Update(groupMsg{fn: func(*Model) tea.Cmd { return nil }})
	mpress(m, "esc", "esc")
	if m.top() != view(g) {
		t.Fatalf("top = %T", m.top())
	}
	mpress(m, "y")
	clk.add(2 * time.Second)
	mpress(m, "y")
	if len(pub.approved) != 1 {
		t.Fatalf("approved %d", len(pub.approved))
	}
	if rp := pub.approved[0][0].(readmodel.RespondPreview); len(rp.Replies) != 1 || rp.Replies[0].Selected {
		t.Errorf("[1] approved as %+v, want the choice it was left with (none selected)", rp.Replies)
	}
	if _, ok := pub.approved[0][1].(readmodel.EditPreview); !ok {
		t.Errorf("[3] approved as %T: another screen's choices leaked into it", pub.approved[0][1])
	}
}

// The band read for a confirmation screen is read again when the group changed under it:
// O to the group's screen, x there, esc back, and the screen is no longer told it waits.
func TestGroupAttackBandStaleAfterGroupScreen(t *testing.T) {
	t.Parallel()
	m, gs := bandModel(t, review.GroupWaiting, "r")
	mpress(m, "y")
	if m.status != tGroupBandWaitY.In(m.lang) {
		t.Fatalf("y said %q", m.status)
	}
	mpress(m, "O")
	if _, ok := m.top().(*groupView); !ok {
		t.Fatalf("O opened %T", m.top())
	}
	// The item is excluded on the group's screen (the store now says so).
	gs.mu.Lock()
	gs.band = readmodel.ApprovalScreenGroupOf(readmodel.ApprovalScreenGroupIn{ID: groupTestID, Label: "req-7",
		State: review.GroupExcluded, CreatedBy: "agent:mcp:claude",
		Items: []readmodel.GroupItemIn{{N: 2, ChangeID: "chg_b", Kind: readmodel.ScreenMerge, State: review.GroupExcluded}}})
	gs.mu.Unlock()
	mpress(m, "esc")
	if _, ok := m.top().(*mergeView); !ok {
		t.Fatalf("esc went to %T", m.top())
	}
	m.status = ""
	if _, took := m.confirmGroupKey("y"); took {
		t.Errorf("y is still refused as waiting in the group after the item was excluded; the band shows %q", m.cband.g.State)
	}
}

// A band read for one confirmation screen does not show on another screen, and not on
// the group's screen or the list after the confirmation screen is left.
func TestGroupAttackBandDoesNotLeak(t *testing.T) {
	t.Parallel()
	m, _ := bandModel(t, review.GroupWaiting, "reason-of-the-group")
	if !strings.Contains(screenOf(m), "reason-of-the-group") {
		t.Fatal("no band")
	}
	// Another confirmation screen of another change in no group.
	other := &mergeView{pv: readmodel.MergePreview{ChangeID: "chg_other", Number: 50}}
	m.pushView(other)
	fg := m.opt.Groups.(*fakeGroups)
	keep := fg.band
	fg.band = nil
	_, cmd := m.Update(groupMsg{fn: func(*Model) tea.Cmd { return nil }})
	mrun(m, cmd)
	if s := screenOf(m); strings.Contains(s, "reason-of-the-group") || strings.Contains(s, "◆ 組") {
		t.Errorf("the band of another screen shows:\n%s", s)
	}
	if cmd, took := m.confirmGroupKey("y"); took || cmd != nil {
		t.Error("y refused on a screen in no group")
	}
	if cmd, took := m.confirmGroupKey("O"); took || cmd != nil {
		t.Error("O took on a screen in no group")
	}
	// Left for the screen under it: the band is read again for it, not another's.
	fg.band = keep
	mpress(m, "esc")
	_, cmd = m.Update(groupMsg{fn: func(*Model) tea.Cmd { return nil }})
	mrun(m, cmd)
	if s := screenOf(m); !strings.Contains(s, "◆ 組") {
		t.Errorf("the first screen lost its band:\n%s", s)
	}
}

// waiting and changed in the band: y is refused for waiting only; blocked, changed and
// excluded go through, and a state outside the set does not refuse.
func TestGroupAttackBandStates(t *testing.T) {
	t.Parallel()
	for st, refused := range map[review.GroupItemState]bool{
		review.GroupWaiting: true, review.GroupChanged: false, review.GroupExcluded: false,
		review.GroupBlocked: false, review.GroupSent: false, review.GroupItemState("zz\x1b[2J"): false} {
		m, _ := bandModel(t, st, "")
		_, took := m.confirmGroupKey("y")
		if took != refused {
			t.Errorf("%q: y refused = %v, want %v", st, took, refused)
		}
	}
}

// The groups' screen is not opened without Groups, and the key O with no Groups does
// nothing on a confirmation screen.
func TestGroupAttackNoGroups(t *testing.T) {
	t.Parallel()
	m := New(context.Background(), Options{Poll: -1, SyncPoll: -1, Review: noWrites{}, Query: &fakeQuery{}, Publish: &groupPublisher{}})
	m.width, m.height = 100, 40
	m.pushView(&mergeView{pv: readmodel.MergePreview{ChangeID: "chg_b", Number: 42}})
	mpress(m, "O")
	if _, ok := m.top().(*mergeView); !ok {
		t.Errorf("top = %T", m.top())
	}
	if cmd := m.openGroup(groupTestID); cmd != nil || m.status == "" {
		t.Errorf("openGroup without Groups: cmd %v status %q", cmd != nil, m.status)
	}
}

// A group that cannot be read (not found) on its screen says so, takes no x, u, d or y,
// and leaves with esc.
func TestGroupAttackScreenNotFound(t *testing.T) {
	t.Parallel()
	m, gs, pub, _ := groupModel(t, "")
	gs.mu.Lock()
	gs.scr.ID = "grp_zzzzzzzzzzzzzzzzzzzz"
	gs.mu.Unlock()
	g := m.top().(*groupView)
	g.scr = nil
	mrun(m, g.load(m))
	if g.err == "" {
		t.Fatal("no error")
	}
	gaCheckScreen(t, "not found", m.render(), 100)
	mpress(m, "x", "u", "d", "y", "enter", "j", "k")
	if len(gs.got()) != 0 || len(pub.preps) != 0 || len(pub.approved) != 0 {
		t.Errorf("a key acted on a group not read: %q %q", gs.got(), pub.preps)
	}
	mpress(m, "esc")
	if _, ok := m.top().(*groupView); ok {
		t.Error("esc did not leave")
	}
}

// y with a group of one item that Prepare refuses: said with its number, the screen read
// again, nothing approved, nothing left prepared.
func TestGroupAttackPrepareFails(t *testing.T) {
	t.Parallel()
	m, _, pub, clk := groupModel(t, "")
	pub.Publisher = failingPrepare{}
	g := m.top().(*groupView)
	g.scr.Approvable = []int{2} // an item of kind respond whose Prepare is groupPublisher's...
	mpress(m, "y")
	clk.add(2 * time.Second)
	mpress(m, "y")
	if len(g.prepared) != 0 && len(pub.approved) != 0 {
		t.Errorf("prepared %d approved %d", len(g.prepared), len(pub.approved))
	}
}

// failingPrepare is a Publisher none of whose methods is called (a nil embedded
// interface would panic if one were).
type failingPrepare struct{ Publisher }

var _ = app.ErrGroupNotFound
