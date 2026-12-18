package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

const (
	dashGroupID = "grp_abcdefghijklmnopqrst"
	dashGrpA    = "chg_grpa00000000000000000001"
	dashGrpB    = "chg_grpb00000000000000000002"
	dashGrpC    = "chg_grpc00000000000000000003"
	dashGrpD    = "chg_grpd00000000000000000004"
)

// listedGroup is a group of the dashboard: its items of changes ids in states, of kind
// respond_pr, the first two of label req-7.
func listedGroup(t *testing.T, reason string, ids []string, states []review.GroupItemState) readmodel.ListedGroup {
	t.Helper()
	var items []readmodel.GroupItemIn
	for i, id := range ids {
		it := readmodel.GroupItemIn{N: i + 1, ChangeID: id, Kind: readmodel.ScreenRespond, State: states[i]}
		if i < 2 {
			it.Label = "req-7"
		}
		items = append(items, it)
	}
	g, ok := readmodel.ListedGroupOf(readmodel.ApprovalGroupIn{ID: dashGroupID, CreatedBy: "agent:mcp:claude",
		CreatedAt: reposNow.Add(-10 * time.Minute), Reason: reason, States: states}, items)
	if !ok {
		t.Fatal("the group is not listed")
	}
	return g
}

// groupDashModel is section 4 with a group of four items: sent, failed, waiting (on a
// published change that needs you) and excluded.
func groupDashModel(t *testing.T, w int, reason string) *CrossModel {
	t.Helper()
	a := xrow("api", dashGrpA, "user")
	a.State, a.PRNumber, a.Title = "published", 41, "Mine 41"
	c := xrow("api", dashGrpC, "user")
	c.State, c.PRNumber, c.Title, c.Mark = "published", 43, "Mine 43", readmodel.MarkUser
	api := okRepo("api", a, c)
	api.Groups = []readmodel.ListedGroup{listedGroup(t, reason, []string{dashGrpA, dashGrpB, dashGrpC, dashGrpD},
		[]review.GroupItemState{review.GroupSent, review.GroupFailed, review.GroupWaiting, review.GroupExcluded})}
	m := reposModel(t, reposOpts(), w, 30, regOf("api"), map[string]readmodel.CrossRepo{"api": api})
	rpress(m, "d", "4", "p")
	return m
}

// The group's band counts its items (sent of approved, failed), the reason's first line
// is under it, its items follow, and the change waiting in it is not among the approvals
// below again.
func TestDashGroupBandAndItems(t *testing.T) {
	t.Parallel()
	c := groupDashModel(t, 160, "依頼 #7 の 2 つの返事です\n二行目は出さない")
	s := crossScreen(c)
	for _, want := range []string{"◆ 組 grp_abcd ・ agent:mcp:claude ・ 10 分前 ・ 4 件 ・ 承認待ち 1 ・ 外した 1 ・ 送った 1/2 ・ 失敗 1",
		"   依頼 #7 の 2 つの返事です", "api #41   返事を送る (respond_pr)   req-7", "送った", "失敗 (S で承認し直す)",
		"api #43   返事を送る (respond_pr)", "外した", "enter 組を開く"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "二行目") {
		t.Errorf("the reason's second line is shown:\n%s", s)
	}
	if strings.Contains(s, "送り出し api #43") {
		t.Errorf("the change waiting in the group is listed again below:\n%s", s)
	}
	if got := strings.Join(dashOrder(c), ","); got != "group:0:依頼 #7 の 2 つの返事です,group_item:41:Mine 41,group_item:0:,group_item:43:Mine 43,group_item:0:" {
		t.Errorf("order = %s", got)
	}
}

// A change whose screen waits in a group but has another approval held or failed keeps
// its row among the approvals: the row is the change's, not the screen's.
func TestDashGroupKeepsFailedRow(t *testing.T) {
	t.Parallel()
	c := xrow("api", dashGrpC, "user")
	c.State, c.PRNumber, c.Title, c.Mark = "published", 43, "Mine 43", readmodel.MarkFailed
	api := okRepo("api", c)
	api.Groups = []readmodel.ListedGroup{listedGroup(t, "", []string{dashGrpC}, []review.GroupItemState{review.GroupWaiting})}
	m := reposModel(t, reposOpts(), 160, 30, regOf("api"), map[string]readmodel.CrossRepo{"api": api})
	rpress(m, "d", "4", "p")
	var kinds []string
	for _, r := range m.dashRows() {
		kinds = append(kinds, string(r.Kind))
	}
	if got := strings.Join(kinds, ","); got != "group,group_item,approval" {
		t.Errorf("rows = %s", got)
	}
}

// The reason's first line is 120 characters at most, cut to the width, and not there
// when the group has no reason.
func TestDashGroupReasonLine(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("あ", 119) + "いう" + strings.Repeat("え", 50)
	wide := groupDashModel(t, 400, long)
	lines := wide.dashGroupLines(wide.dashRows()[0], 400, reposNow)
	if len(lines) != 2 || !strings.Contains(lines[1], strings.Repeat("あ", 119)) || strings.Contains(lines[1], "い") {
		t.Errorf("not cut at 120 characters: %q", lines)
	}
	s := crossScreen(groupDashModel(t, 60, long))
	for _, line := range strings.Split(s, "\n") {
		if cellWidth(line) > 60 {
			t.Errorf("a line wider than 60: %q", line)
		}
	}
	c := groupDashModel(t, 160, "")
	rows := c.dashRows()
	lines = c.dashGroupLines(rows[0], 160, reposNow)
	if len(lines) != 1 {
		t.Errorf("no reason, lines = %q", lines)
	}
}

// a, e and x do nothing on a group's band and items (not the preview's agent tab).
func TestDashGroupRowsTakeNoAEX(t *testing.T) {
	t.Parallel()
	c := groupDashModel(t, 160, "r")
	for _, row := range []int{0, 3} {
		c.dash.sel[c.dash.sec] = c.dashRows()[row].ID()
		for _, k := range []string{"a", "e", "x"} {
			c.status = ""
			if cmd := c.dashKey(k); cmd != nil {
				t.Errorf("row %d: %s gave a command", row, k)
			}
			if c.status != "" {
				t.Errorf("row %d: %s said %q", row, k, c.status)
			}
		}
	}
}
