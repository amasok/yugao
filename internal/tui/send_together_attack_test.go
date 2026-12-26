package tui

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// What was not read of the other pull request is not put in by +, and y does not send it.
func TestAttackTogetherPlusLeavesTheUnreadOfTheOtherPR(t *testing.T) {
	t.Parallel()
	m, f, _, clock := togetherFixture(t, 120, 40, i18n.Ja, "")
	delete(f.seen, "thread:th_xd-thread:th_x")
	delete(f.seen, "editd-edit")
	typ(m, "S")
	clock.add(2 * time.Second)
	typ(m, "+", "y")
	if len(f.approved) != 1 {
		t.Fatalf("approved %d (%q)", len(f.approved), m.status)
	}
	for _, s := range f.approved[0].Screens {
		if s.ScreenChange() == togetherOther {
			t.Errorf("sent of the unread one: %s", s.ScreenKind())
		}
	}
}

// y twice approves once; X and space while it is on its way do nothing.
func TestAttackTogetherKeysWhileApprovedOnce(t *testing.T) {
	t.Parallel()
	m, f, gs, _ := togetherOpened(t, 120, 40, i18n.Ja, "")
	_, cmd := m.Update(keyMsg("y"))
	for _, k := range []string{"y", "X", "space", "y"} { // (the approval has not come back)
		_, c := m.Update(keyMsg(k))
		mrun(m, c)
	}
	if m.confirm != nil {
		t.Errorf("X asked while approving")
	}
	mrun(m, cmd)
	if len(f.approved) != 1 || len(gs.calls) != 0 {
		t.Errorf("approved %d, %v", len(f.approved), gs.calls)
	}
}

// S from a filtered section of the dashboard: q goes back to the row, the filter kept.
func TestAttackDashSendBackKeepsTheFilter(t *testing.T) {
	t.Parallel()
	c, _ := moveModel(t)
	c.dashTo(readmodel.DashApprovals)
	rows := c.dashRows()
	i := slices.IndexFunc(rows, func(r readmodel.DashRow) bool { return r.ChangeID == readChange })
	if i < 0 {
		t.Fatalf("no row: %v", dashOrder(c))
	}
	pressCross(c, "/")
	for _, r := range oneLine(rows[i].Title) {
		pressCross(c, string(r))
		break
	}
	pressCross(c, "enter")
	before := c.dash.filters[readmodel.DashApprovals]
	if before.empty() {
		t.Fatal("no filter was set")
	}
	j := slices.IndexFunc(c.dashRows(), func(r readmodel.DashRow) bool { return r.ChangeID == readChange })
	if j < 0 {
		t.Fatalf("the filter left the row out: %v", dashOrder(c))
	}
	id := c.dashRows()[j].ID()
	c.dash.sel[readmodel.DashApprovals] = id
	pressCross(c, "S")
	if c.inner == nil || !onTop[*sendView](c.inner) {
		t.Fatalf("S opened nothing:\n%s", crossScreen(c))
	}
	pressCross(c, "q")
	if c.inner != nil || c.page != pageDash || dashCurID(c) != id || !reflect.DeepEqual(c.dash.filters[readmodel.DashApprovals], before) {
		t.Errorf("back: %q, filter %+v (was %+v)", dashCurID(c), c.dash.filters[readmodel.DashApprovals], before)
	}
}
