package tui

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The lanes of section 4 (#221, approval-lane design-ui.md 1 章・2.1, 4 章 1〜6).

const (
	laneA1 = "chg_lanea0000000000000000001"
	laneA2 = "chg_lanea0000000000000000002"
	laneB1 = "chg_laneb0000000000000000003"
	laneB2 = "chg_laneb0000000000000000004"
	laneN1 = "chg_lanen0000000000000000005"
)

// laneRow is a published change of api waiting for your approval (#pr), of lane.
func laneRow(id string, pr int, lane review.Lane) readmodel.CrossRow {
	r := xrow("api", id, "user")
	r.State, r.PRNumber, r.Title, r.Mark, r.Lane = "published", pr, termsafe.TextOf("Lane "+string(rune('A'+pr%26))), readmodel.MarkUser, lane
	return r
}

// laneRepo is api with five approvals waiting: two of prj-a, two of prj-b, one of none,
// and a request on the first of prj-b (never narrowed by lane:).
func laneRepo() readmodel.CrossRepo {
	api := okRepo("api", laneRow(laneA1, 1, "prj-a"), laneRow(laneA2, 2, "prj-a"), laneRow(laneB1, 3, "prj-b"),
		laneRow(laneB2, 4, "prj-b"), laneRow(laneN1, 5, ""))
	api.Requests = []readmodel.CrossRequest{{ID: "req_01J0000000000000000000000L", ChangeID: laneB1, PR: 3, Title: "Lane D",
		Kind: "reply", State: "queued", CreatedAt: reposNow.Add(-time.Hour), UpdatedAt: reposNow.Add(-time.Hour)}}
	return api
}

// laneModel is the dashboard on laneRepo at w, of a TUI of lane ("" none), on section 4.
func laneModel(t *testing.T, lane review.Lane, w int) *CrossModel {
	t.Helper()
	opt := reposOpts()
	opt.Lane = lane
	c := startModel(t, opt, w, 40, regOf("api"), map[string]readmodel.CrossRepo{"api": laneRepo()})
	rpress(c, "4")
	return c
}

// approvalPRs are the PR numbers of section 4's approval rows, top to bottom.
func approvalPRs(c *CrossModel) []int {
	var out []int
	for _, r := range c.dashRows() {
		if r.Kind == readmodel.DashApproval {
			out = append(out, r.Number)
		}
	}
	return out
}

func samePRs(got []int, want ...int) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// 1: a TUI of prj-a starts with section 4 narrowed to it: 2 of 5, 3 more, the lane in the
// title; the request's row stays; F gives all 5 back.
func TestDashLaneStartsNarrowed(t *testing.T) {
	t.Parallel()
	c := laneModel(t, "prj-a", 160)
	if got := approvalPRs(c); !samePRs(got, 1, 2) {
		t.Fatalf("approvals = %v, want 1 2", got)
	}
	s := crossScreen(c)
	for _, want := range []string{"4 承認待ち 2/5", "lane:prj-a", "ほかに 3 件", "レーン prj-a", "── ◆ 返信案 api #3"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	rpress(c, "F")
	if got := approvalPRs(c); len(got) != 5 {
		t.Errorf("after F approvals = %v, want 5", got)
	}
	if s := crossScreen(c); strings.Contains(s, "ほかに 3 件") || !strings.Contains(s, "4 承認待ち 6") { // (the request's row counted, as before)
		t.Errorf("after F:\n%s", s)
	}
}

// A TUI with no lane is not narrowed, and its rows show their lanes (not narrowed to one).
func TestDashLaneNoLaneShowsColumn(t *testing.T) {
	t.Parallel()
	c := laneModel(t, "", 160)
	rpress(c, "p")
	if got := approvalPRs(c); len(got) != 5 {
		t.Fatalf("approvals = %v", got)
	}
	s := crossScreen(c)
	for _, want := range []string{"prj-a", "prj-b", "(レーンなし)"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
}

// 2: lane:- is the approvals with no lane; a lane of a wrong form, and lane: outside
// section 4, do not filter.
func TestDashLaneTypedWords(t *testing.T) {
	t.Parallel()
	c := laneModel(t, "", 160)
	slash(c, "lane:-")
	if got := approvalPRs(c); !samePRs(got, 5) {
		t.Errorf("lane:- = %v, want 5", got)
	}
	slash(c, "lane:prj-b")
	if got := approvalPRs(c); !samePRs(got, 3, 4) {
		t.Errorf("lane:prj-b = %v", got)
	}
	slash(c, "lane:PRJ-B")
	if got := approvalPRs(c); len(got) != 0 {
		t.Errorf("lane:PRJ-B (case counts) = %v", got)
	}
	if s := crossScreen(c); !strings.Contains(s, "PRJ-B の承認待ちはありません ・ ほかに 5 件") {
		t.Errorf("no empty text:\n%s", s)
	}
	for _, bad := range []string{"lane:.x", "lane:a/b", "lane:" + strings.Repeat("l", 65)} {
		rpress(c, "F")
		slash(c, bad)
		if got := approvalPRs(c); len(got) != 5 {
			t.Errorf("%s filtered: %v", bad, got)
		}
	}
	rpress(c, "F", "1")
	slash(c, "lane:x")
	if f := c.dash.filters[readmodel.DashReview]; f.lane != "" {
		t.Errorf("lane: took in section 1: %+v", f)
	}
}

// #224: a second lane: is underlined and told of, not taken over the first in silence.
func TestDashLaneTypedTwice(t *testing.T) {
	t.Parallel()
	c := laneModel(t, "", 160)
	rpress(c, "/")
	typeDash(c, "lane:prj-a lane:prj-b")
	rpress(c, "enter")
	if !c.dash.typing || !reflect.DeepEqual(c.dash.bad, []int{1}) {
		t.Fatalf("typing %v bad %v, want the second lane: underlined", c.dash.typing, c.dash.bad)
	}
	if want := tDashLaneTwice.In(c.lang); c.status != want || !c.isErr {
		t.Errorf("status %q (err %v), want %q", c.status, c.isErr, want)
	}
	if f := c.dash.filters[readmodel.DashApprovals]; f.lane != "" {
		t.Errorf("the filter took a lane: %+v", f)
	}
	// A wrong lane after a good one keeps lane:'s own text of the form.
	rpress(c, "esc", "/")
	typeDash(c, "lane:prj-a lane:.x")
	rpress(c, "enter")
	if want := tDashLaneBad.In(c.lang); c.status != want {
		t.Errorf("status %q, want %q", c.status, want)
	}
}

// 3: a group's items follow the group's lane, not their changes'.
func TestDashLaneGroupFollowsGroup(t *testing.T) {
	t.Parallel()
	api := laneRepo()
	g := listedGroup(t, "組の理由", []string{laneB1, laneB2}, []review.GroupItemState{review.GroupWaiting, review.GroupWaiting})
	g.Lane = "prj-a"
	api.Groups = []readmodel.ListedGroup{g}
	opt := reposOpts()
	c := startModel(t, opt, 160, 40, regOf("api"), map[string]readmodel.CrossRepo{"api": api})
	rpress(c, "4")
	slash(c, "lane:prj-a")
	if s := crossScreen(c); !strings.Contains(s, "◆ 組 grp_abcd") {
		t.Errorf("lane:prj-a has no group:\n%s", s)
	}
	slash(c, "lane:prj-b")
	if s := crossScreen(c); strings.Contains(s, "◆ 組 grp_abcd") {
		t.Errorf("lane:prj-b shows the group:\n%s", s)
	}
}

// 4: f's screen has a lane column in section 4, the TUI's own lane listed even at 0.
func TestDashLanePick(t *testing.T) {
	t.Parallel()
	c := laneModel(t, "prj-z", 160)
	rpress(c, "f")
	s := crossScreen(c)
	for _, want := range []string{"レーン (1 つ)", "prj-a", "prj-b", "prj-z (この TUI)", "(レーンなし)"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
}

// giveApprovals gives section 4 (narrowed to lane) as the socket does, from from.
func giveApprovals(c *CrossModel, lane, from string) remoteReply {
	reply := make(chan remoteReply, 1)
	_, cmd := c.Update(remoteMsg{approvals: true, approvalsLane: lane, from: from, at: c.opt.Now(), reply: reply})
	runAll(c, cmd)
	select {
	case r := <-reply:
		return r
	default:
		return remoteReply{state: "(none)"}
	}
}

// 5: --approvals-lane opens section 4 narrowed to the lane alone; an agent's is only kept,
// and ctrl+o opens it so.
func TestRemoteApprovalsLane(t *testing.T) {
	t.Parallel()
	c, _, _ := remoteModel(t, nil)
	c.dash.filters[readmodel.DashApprovals] = dashFilter{repos: []string{"api"}}
	if got := giveApprovals(c, "prj-a", "cli"); got.state != remoteOpened {
		t.Fatalf("answer %+v", got)
	}
	if c.dash.sec != readmodel.DashApprovals || !reflect.DeepEqual(c.dash.filters[readmodel.DashApprovals], dashFilter{lane: "prj-a"}) {
		t.Errorf("sec %d filter %+v", c.dash.sec, c.dash.filters[readmodel.DashApprovals])
	}

	c2, _, clock := remoteModel(t, nil)
	if got := giveApprovals(c2, "prj-b", "mcp:claude"); got.state != remoteHeld {
		t.Fatalf("agent's answer %+v", got)
	}
	if c2.dash.sec == readmodel.DashApprovals {
		t.Fatal("an agent's place moved the screen")
	}
	if s := crossScreen(c2); !strings.Contains(s, "↪ 承認待ち (prj-b)") {
		t.Errorf("no mark:\n%s", s)
	}
	clock.add(3 * time.Second)
	rpress(c2, "ctrl+o")
	if c2.dash.sec != readmodel.DashApprovals || c2.dash.filters[readmodel.DashApprovals].lane != "prj-b" {
		t.Errorf("ctrl+o: sec %d filter %+v", c2.dash.sec, c2.dash.filters[readmodel.DashApprovals])
	}

	// No lane: section 4 with its filter as it was.
	c3, _, _ := remoteModel(t, nil)
	c3.dash.filters[readmodel.DashApprovals] = dashFilter{repos: []string{"api"}}
	if got := giveApprovals(c3, "", "cli"); got.state != remoteOpened ||
		!reflect.DeepEqual(c3.dash.filters[readmodel.DashApprovals], dashFilter{repos: []string{"api"}}) {
		t.Errorf("no lane: %+v %+v", got, c3.dash.filters[readmodel.DashApprovals])
	}
}

// laneTheirs is a TheirsSyncer that records the lane StartTheirsOf was given.
type laneTheirs struct {
	noAutoLink
	lanes []review.Lane
}

func (l *laneTheirs) TheirsSettings(context.Context) ([]string, []outbox.PushRun, error) {
	return nil, nil, nil
}

func (l *laneTheirs) StartTheirsOf(_ context.Context, _ actor.Actor, lane review.Lane, _ int, _ string, _ *app.TheirsConfirm) (review.Change, readmodel.SyncResult, error) {
	l.lanes = append(l.lanes, lane)
	return review.Change{}, readmodel.SyncResult{}, nil
}

// design.md 9 章 9: the cross view's lane reaches the screens it opens (watchEditor), and
// starting the review of another person's PR there hands it to StartTheirsOf.
func TestTheirsGetsTheCrossLane(t *testing.T) {
	t.Parallel()
	c, _, _ := remoteModel(t, func(o *CrossOptions) { o.Lane = "prj-a" })
	opt := c.watchEditor(Options{})
	if opt.Lane != "prj-a" {
		t.Fatalf("the inner screen's lane = %q", opt.Lane)
	}
	if kept := c.watchEditor(Options{Lane: "own"}); kept.Lane != "own" {
		t.Errorf("a lane given was replaced: %q", kept.Lane)
	}
	sy := &laneTheirs{}
	opt.Sync = sy
	m := &Model{ctx: context.Background(), opt: opt, stack: []view{&listView{}}}
	cmd := m.startTheirs(5, "PR #5", "")
	if cmd == nil {
		t.Fatalf("no command: %q", m.status)
	}
	cmd()
	if len(sy.lanes) != 1 || sy.lanes[0] != "prj-a" {
		t.Errorf("StartTheirsOf lanes = %v", sy.lanes)
	}
}

// design.md 9 章 9 (3.4): a TUI of a lane hands it to what makes a change wait for approval
// (E's rewrite here); the confirmation screen's heading shows the change's lane.
func TestEditGivesTheTUILane(t *testing.T) {
	t.Parallel()
	rv := &fakeProposals{}
	moved := &app.EditBlockedError{Reasons: []string{"案を作った後に GitHub で変わりました"}, Moved: true}
	m := editModel(&fakeRewriter{err: moved}, rv)
	m.opt.Lane = "prj-a"
	m.ov.Lane = "prj-b"
	m.ov.PR = &readmodel.PRState{External: true, Title: "T", Body: "GH body"}
	m.ov.PREdit = &readmodel.PREditState{SetTitle: true, SetBody: true, Title: "agent T", Body: "agent body",
		Author: "agent:cli", AuthorKind: "agent", UpdatedAt: editAt}
	openEdit(t, m)
	if s := ansi.Strip(m.laneTitle(editOf(m), editOf(m).title(m))); !strings.Contains(s, "レーン prj-b") {
		t.Errorf("no lane in the heading: %q", s)
	}
	if s := m.laneTitle(m.oview, "x"); s != "x" {
		t.Errorf("the overview's heading has the lane: %q", s)
	}
	editOf(m).key(m, "e")
	if m.input == nil {
		t.Fatal("no input")
	}
	m.input.setText("T2\n\nnew")
	cmd := m.save()
	if cmd == nil {
		t.Fatalf("no write: %q", m.status)
	}
	cmd()
	if len(rv.lanes) != 1 || rv.lanes[0] != "prj-a" {
		t.Errorf("lanes = %v, want the TUI's prj-a", rv.lanes)
	}
}

// 6: a lane of a wrong form from the socket is a bad target, and the screen stays.
func TestRemoteApprovalsBadLane(t *testing.T) {
	t.Parallel()
	for _, lane := range []string{"../x", "-x", ".x", "a b", "a\x1b[31m", strings.Repeat("l", 65)} {
		c, _, _ := remoteModel(t, nil)
		sec := c.dash.sec
		if got := giveApprovals(c, lane, "cli"); got.state != "" || got.refusal != remoteBadTarget {
			t.Errorf("%q: %+v", lane, got)
		}
		if c.dash.sec != sec || !c.dash.filters[readmodel.DashApprovals].empty() {
			t.Errorf("%q moved: sec %d", lane, c.dash.sec)
		}
	}
	// approvals with a target, or a lane without approvals: bad target.
	c, _, _ := remoteModel(t, nil)
	reply := make(chan remoteReply, 1)
	c.Update(remoteMsg{approvals: true, target: remoteChange, from: "cli", at: c.opt.Now(), reply: reply})
	if r := <-reply; r.refusal != remoteBadTarget {
		t.Errorf("both: %+v", r)
	}
	c.Update(remoteMsg{approvalsLane: "prj-a", from: "cli", at: c.opt.Now(), reply: reply})
	if r := <-reply; r.refusal != remoteBadTarget {
		t.Errorf("lane alone: %+v", r)
	}
}
