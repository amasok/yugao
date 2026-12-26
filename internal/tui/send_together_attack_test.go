package tui

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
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

// A link asked for as one with the replies of another pull request is looked at before it
// goes, and no record is kept of that: space on the replies does not put it in, and why is
// said. Looked at, either's space puts in both.
func TestAttackTogetherLinkIsLookedAtFirst(t *testing.T) {
	t.Parallel()
	m, f, _, clock := togetherFixture(t, 120, 40, i18n.Ja, "")
	f.group = togetherGroup(m.changeID, "a", "", readmodel.ScreenRespond, readmodel.ScreenLink)
	f.others[0].Link = &readmodel.LinkPreview{ChangeID: togetherOther, Number: 45, Title: "待つ時間"}
	f.others[0].Rows = append([]readmodel.SendRow{{Kind: readmodel.SendRowLink, Key: "link", At: -1, Name: "待つ時間", By: "agent:cli", Agent: true}}, f.others[0].Rows...)
	typ(m, "S")
	v := sendTop(t, m)
	clock.add(2 * time.Second)
	onPartRow(t, m, m.changeID, "thread:th_a")
	typ(m, "space") // (the cursor was never on the link's row)
	if got := partPicks(v); strings.Contains(got, "link") || strings.Contains(got, "th_a") {
		t.Errorf("in, the link never looked at: %q", got)
	}
	hasAllOf(t, m.status, "#45 のつなぐをまだ見ていません")
	onPartRow(t, m, togetherOther, "link")
	screenOf(m) // (its end is on show, on the right)
	clock.add(2 * time.Second)
	onPartRow(t, m, m.changeID, "thread:th_a")
	screenOf(m)
	typ(m, "space")
	if got := partPicks(v); !strings.Contains(got, "link") || !strings.Contains(got, "th_a") {
		t.Errorf("looked at, not both in: %q (%q)", got, m.status)
	}
}

// One that goes with what has a warning is not put in by space on the other, and the reason
// said is the warning's row, where space puts in both.
func TestAttackTogetherMateWithAWarning(t *testing.T) {
	t.Parallel()
	m, f, _, clock := togetherFixture(t, 120, 40, i18n.Ja, "a")
	f.others[0].Rows[1].Threads = 1
	typ(m, "S")
	v := sendTop(t, m)
	clock.add(2 * time.Second)
	typ(m, "-")
	onPartRow(t, m, m.changeID, "thread:th_a")
	typ(m, "space")
	if got := partPicks(v); strings.Contains(got, "th_") {
		t.Errorf("in: %q", got)
	}
	hasAllOf(t, m.status, "#45 の返信は、注意があるか")
	onPartRow(t, m, togetherOther, "thread:th_x")
	typ(m, "space")
	if got := partPicks(v); !strings.Contains(got, "th_x") || !strings.Contains(got, "th_a") {
		t.Errorf("not both in: %q (%q)", got, m.status)
	}
}

type noOverview struct {
	Reads
	of string
}

func (q noOverview) Overview(ctx context.Context, by actor.Actor, id string) (readmodel.Overview, error) {
	if id == q.of {
		return readmodel.Overview{}, errors.New("unreadable")
	}
	return q.Reads.Overview(ctx, by, id)
}

// A key on the row of a pull request whose change was not read works on no other: it says so.
func TestAttackTogetherKeysNeverOfAnotherPR(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"M", "c", "e"} {
		m, f, _, _ := togetherFixture(t, 120, 40, i18n.Ja, "")
		m.opt.Query = noOverview{m.opt.Query, togetherOther}
		typ(m, "S")
		pr := &mergeAsked{fakeSend: f}
		m.opt.Publish = pr
		onPartRow(t, m, togetherOther, "edit")
		typ(m, k)
		if len(pr.of) != 0 || !onTop[*sendView](m) || m.input != nil {
			t.Errorf("%s on #45's row: merge %v, top %T, input %v", k, pr.of, m.top(), m.input)
		}
		hasAllOf(t, m.status, "#45 の変更を読めませんでした")
	}
}

// S on a change whose link was asked for together opens the same list as the other's row.
func TestAttackTogetherOpensFromTheLinkToo(t *testing.T) {
	t.Parallel()
	m, f, _, _ := togetherFixture(t, 120, 40, i18n.Ja, "")
	q := m.opt.Query.(*fakeQuery)
	q.write(togetherOther, func(c *fakeChange) {
		c.ov.State, c.ov.PRNumber, c.ov.PR = "open", 0, nil
		c.ov.LinkProposal = &readmodel.LinkProposalView{}
	})
	f.group = togetherGroup(togetherOther, "", "", readmodel.ScreenLink)
	f.others[0].Rows = []readmodel.SendRow{{Kind: readmodel.SendRowLink, Key: "link", At: -1, Name: "待つ時間", By: "agent:cli", Agent: true}}
	f.others[0].Link = &readmodel.LinkPreview{ChangeID: togetherOther, Number: 45, Title: "待つ時間"}
	navPump(m, m.enter(togetherOther))
	typ(m, "S")
	if v := sendTop(t, m); v.group == nil || len(v.list.Rows) != 1 || v.list.Rows[0].Kind != readmodel.SendRowLink {
		t.Errorf("the list: %+v (%q)", v.list, m.status)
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
