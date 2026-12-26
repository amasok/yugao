package tui

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the lane of section 4 (#221, approval-lane design-ui.md 1・2.1, design.md 3.4).

// groupLaneModel is laneRepo with a group of lane glane holding laneB1 and laneB2
// (waiting), on section 4 of a TUI of lane own.
func groupLaneModel(t *testing.T, own, glane review.Lane, w int) *CrossModel {
	t.Helper()
	api := laneRepo()
	g := listedGroup(t, "組の理由", []string{laneB1, laneB2}, []review.GroupItemState{review.GroupWaiting, review.GroupWaiting})
	g.Lane = string(glane)
	api.Groups = []readmodel.ListedGroup{g}
	opt := reposOpts()
	opt.Lane = own
	c := startModel(t, opt, w, 40, regOf("api"), map[string]readmodel.CrossRepo{"api": api})
	rpress(c, "4")
	return c
}

// listedGroup is a group of the replies of ids, in states.
func listedGroup(t *testing.T, reason string, ids []string, states []review.GroupItemState) readmodel.ListedGroup {
	t.Helper()
	items := make([]readmodel.GroupItemIn, len(ids))
	for i, id := range ids {
		items[i] = readmodel.GroupItemIn{N: i + 1, ChangeID: id, Kind: readmodel.ScreenRespond, State: states[i]}
	}
	g, ok := readmodel.ListedGroupOf(readmodel.ApprovalGroupIn{ID: togetherID, CreatedBy: "agent:cli", CreatedAt: reposNow, Reason: reason, States: states}, items)
	if !ok {
		t.Fatal("not listed")
	}
	return g
}

// The tab counts the changes waiting, a pull request each, those asked for together (of the
// request's lane) among them; the rows of what was asked of an agent are not counted.
func TestAttackLaneCountsAskedTogether(t *testing.T) {
	t.Parallel()
	c := groupLaneModel(t, "prj-a", "prj-a", 160)
	hasLines(t, crossScreen(c), "4 承認待ち 4/5", "ほかに 1 件", "まとめて 2 つの PR")
	c = groupLaneModel(t, "prj-b", "prj-a", 160)
	hasLines(t, crossScreen(c), "4 承認待ち 0/5", "prj-b の承認待ちはありません ・ ほかに 5 件")
}

// lane: with another word narrows both; the hidden count is of those the other words pass.
func TestAttackLaneWithOtherWords(t *testing.T) {
	t.Parallel()
	c := laneModel(t, "", 160)
	slash(c, "lane:prj-a Lane")
	if got := approvalPRs(c); !samePRs(got, 1, 2) {
		t.Errorf("lane and a word = %v", got)
	}
	slash(c, "repo:api lane:prj-b")
	if got := approvalPRs(c); !samePRs(got, 3, 4) {
		t.Errorf("repo and lane = %v", got)
	}
	// A word that passes nobody: 0 of 0, and nothing hidden (the lane is not what hid them).
	slash(c, "lane:prj-b zzzzzz")
	if got := approvalPRs(c); len(got) != 0 {
		t.Errorf("= %v", got)
	}
	s := crossScreen(c)
	if strings.Contains(s, "ほかに") && strings.Contains(s, "ほかに 3 件") {
		t.Errorf("counted what the word hid as hidden by the lane:\n%s", s)
	}
}

// What the / words refuse leaves the filter as it was: a second lane: in one input, an
// empty one, a lane: with a bad word next to a good one.
func TestAttackLaneTypedRefused(t *testing.T) {
	t.Parallel()
	c := laneModel(t, "prj-a", 160)
	before := c.dash.filters[readmodel.DashApprovals]
	for _, in := range []string{"lane:", "lane:prj-a repo:", "lane: prj-a", "lane:a lane:", "lane:-x", "lane:a\x1b[2J", "lane:é"} {
		slash(c, in)
		if got := c.dash.filters[readmodel.DashApprovals]; !reflect.DeepEqual(got, before) {
			t.Errorf("%q changed the filter: %+v", in, got)
		}
		if !c.dash.typing {
			t.Errorf("%q: the input was closed", in)
		}
		rpress(c, "esc")
		if strings.Contains(crossScreen(c), "\x1b") {
			t.Errorf("%q: an escape on the screen", in)
		}
	}
	// The wrong lane: says its own text; in section 1 it says section 4 only.
	rpress(c, "/")
	c.dash.input = ""
	typeDash(c, "lane:.x")
	rpress(c, "enter")
	if !strings.Contains(c.status, "lane: は英数字で始まる") {
		t.Errorf("status %q", c.status)
	}
	rpress(c, "esc", "1")
	rpress(c, "/")
	c.dash.input = ""
	typeDash(c, "repo:api lane:prj-a")
	rpress(c, "enter")
	if !strings.Contains(c.status, "4 承認待ちだけ") {
		t.Errorf("status in section 1: %q", c.status)
	}
	if f := c.dash.filters[readmodel.DashReview]; !f.empty() {
		t.Errorf("section 1 took part of it: %+v", f)
	}
}

// Two lane: words are not one lane: the later one is not silently dropped to a half-state.
func TestAttackLaneTwiceInOne(t *testing.T) {
	t.Parallel()
	c := laneModel(t, "", 160)
	slash(c, "lane:prj-a lane:prj-b")
	f := c.dash.filters[readmodel.DashApprovals]
	got := approvalPRs(c)
	// One lane at a time (design-ui.md 1.1): either it is refused, or the last one wins;
	// never both lanes' approvals, nor a lane that matches neither's.
	if f.lane == "prj-a" && !samePRs(got, 1, 2) || f.lane == "prj-b" && !samePRs(got, 3, 4) {
		t.Errorf("lane %q shows %v", f.lane, got)
	}
}

// The lane column is off while narrowed to one lane, on while not (also for lane:-), and
// a long lane is cut: no line is wider than the screen at any width, 64-char lane included.
func TestAttackLaneLongNoOverflow(t *testing.T) {
	t.Parallel()
	long := review.Lane("L" + strings.Repeat("o", 62) + "g")
	for _, w := range []int{40, 60, 80, 100, 160} {
		for _, own := range []review.Lane{long, ""} {
			c := laneModel(t, own, w)
			if own == "" {
				// give it approvals of the long lane
				api := laneRepo()
				api.Rows[0].Lane = long
				givePeek(c, peekOf{name: "api", repo: api})
			}
			givePeek(c, peekOf{name: "api", repo: laneRepo()})
			rpress(c, "f")
			for _, view := range []string{crossScreen(c)} {
				for _, line := range strings.Split(view, "\n") {
					if ansi.StringWidth(line) > w {
						t.Errorf("w=%d own=%q: %q is %d wide", w, own, line, ansi.StringWidth(line))
					}
				}
			}
			rpress(c, "esc")
			for _, line := range strings.Split(crossScreen(c), "\n") {
				if ansi.StringWidth(line) > w {
					t.Errorf("w=%d own=%q: %q is %d wide", w, own, line, ansi.StringWidth(line))
				}
			}
		}
	}
}

// F in section 4 takes off the lane (also a TUI's own at the start) and leaves the other
// sections' filters; d (the dashboard) and a section change keep it.
func TestAttackLaneFilterPerSection(t *testing.T) {
	t.Parallel()
	c := laneModel(t, "prj-a", 160)
	rpress(c, "1", "4")
	if got := approvalPRs(c); !samePRs(got, 1, 2) {
		t.Errorf("after 1 4: %v", got)
	}
	for _, s := range []readmodel.DashSection{readmodel.DashReview, readmodel.DashMine, readmodel.DashLocal} {
		if f := c.dash.filters[s]; f.lane != "" {
			t.Errorf("section %d has lane %q", s, f.lane)
		}
	}
	slash(c, "lane:-")
	rpress(c, "F")
	if f := c.dash.filters[readmodel.DashApprovals]; !f.empty() {
		t.Errorf("after F: %+v", f)
	}
}

// A section of a pick (f): choosing the lane column and the no-lane option narrows to the
// rows with no lane; the same option again is not a second filter.
func TestAttackLanePickNoLane(t *testing.T) {
	t.Parallel()
	c := laneModel(t, "", 160)
	slash(c, "lane:-")
	if got := approvalPRs(c); !samePRs(got, 5) {
		t.Fatalf("lane:- = %v", got)
	}
	rpress(c, "f")
	if c.dash.pick == nil || c.dash.pick.f.lane != dashNoLane {
		t.Fatalf("the pick does not start from lane:-: %+v", c.dash.pick)
	}
	rpress(c, "esc")
	if f := c.dash.filters[readmodel.DashApprovals]; f.lane != dashNoLane {
		t.Errorf("esc changed the filter: %+v", f)
	}
}

// --- from the socket ---

// An approvals place of the socket never takes target or approval with it, whoever it is from.
func TestAttackRemoteApprovalsForms(t *testing.T) {
	t.Parallel()
	for _, from := range []string{"cli", "mcp:x"} {
		for _, m := range []remoteMsg{
			{approvals: true, approval: true},
			{approvals: true, target: remoteChange, approval: true},
			{approvals: true, target: "x"},
			{approvalsLane: "prj-a"},
			{approvalsLane: "prj-a", target: remoteChange},
			{approvals: true, approvalsLane: "\n"},
			{approvals: true, approvalsLane: " prj"},
			{approvals: true, approvalsLane: "prj "},
			{approvals: true, approvalsLane: "prj\x00"},
			{approvals: true, approvalsLane: "ｐrj"},
			{approvals: true, approvalsLane: "é"},
		} {
			c, _, _ := remoteModel(t, nil)
			sec, f := c.dash.sec, c.dash.filters[readmodel.DashApprovals]
			m.from, m.at, m.reply = from, c.opt.Now(), make(chan remoteReply, 1)
			_, cmd := c.Update(m)
			runAll(c, cmd)
			r := <-m.reply
			if r.refusal != remoteBadTarget || r.state != "" {
				t.Errorf("%s %+v: %+v", from, m, r)
			}
			if c.given.kept != nil || c.dash.sec != sec || !reflect.DeepEqual(c.dash.filters[readmodel.DashApprovals], f) {
				t.Errorf("%s %+v moved or kept something", from, m)
			}
		}
	}
}

// A lane of 64 characters is a lane; the filter takes it as it is, its case kept.
func TestAttackRemoteApprovalsLaneBoundary(t *testing.T) {
	t.Parallel()
	for _, lane := range []string{"a", "A", "0", strings.Repeat("l", 64), "Prj-A_b.c"} {
		c, _, _ := remoteModel(t, nil)
		if r := giveApprovals(c, lane, "cli"); r.state != remoteOpened {
			t.Fatalf("%q: %+v", lane, r)
		}
		if f := c.dash.filters[readmodel.DashApprovals]; f.lane != lane || len(f.repos) != 0 {
			t.Errorf("%q: %+v", lane, f)
		}
	}
}

// Section 4 names no repository: a TUI started inside another repository takes it, and a
// repository not registered is not asked about.
func TestAttackRemoteApprovalsAnyRepo(t *testing.T) {
	t.Parallel()
	c, _, _ := remoteModel(t, func(o *CrossOptions) { o.StartRepo = "web" })
	if r := giveApprovals(c, "prj-a", "cli"); r.state != remoteOpened {
		t.Errorf("started in web: %+v", r)
	}
	if r := give(c, "acme/api:chg_start000000000000000001", "cli", false, c.opt.Now()); r.refusal != remoteOtherRepo {
		t.Errorf("a place of api from web: %+v", r)
	}
}

// A user who is typing, or has the f screen open, is not moved by approvals: held, and the
// filter stays as it is; the later place replaces the earlier mark only.
func TestAttackRemoteApprovalsHeldWhileBusy(t *testing.T) {
	t.Parallel()
	c, _, _ := remoteModel(t, nil)
	rpress(c, "4")
	slash(c, "lane:-")
	rpress(c, "/")
	before := c.dash.filters[readmodel.DashApprovals]
	if r := giveApprovals(c, "prj-a", "cli"); r.state != remoteHeld {
		t.Fatalf("typing: %+v", r)
	}
	if !reflect.DeepEqual(c.dash.filters[readmodel.DashApprovals], before) {
		t.Errorf("filter moved while typing: %+v", c.dash.filters[readmodel.DashApprovals])
	}
	if r := giveApprovals(c, "prj-b", "cli"); r.state != remoteHeld {
		t.Fatalf("second: %+v", r)
	}
	if c.given.kept == nil || c.given.kept.at.ApprovalsLane != "prj-b" {
		t.Errorf("arrived %+v", c.given.kept)
	}
	rpress(c, "esc")

	c2, _, _ := remoteModel(t, nil)
	rpress(c2, "4", "f")
	if r := giveApprovals(c2, "prj-a", "cli"); r.state != remoteHeld {
		t.Errorf("f screen open: %+v", r)
	}
}

// An agent's approvals is never gone to, even an old busy-less screen, and the mark names
// the lane; ctrl+o gives the lane alone (other words off).
func TestAttackRemoteApprovalsAgentNeverMoves(t *testing.T) {
	t.Parallel()
	c, _, clock := remoteModel(t, nil)
	clock.add(10 * time.Second)
	for i := 0; i < 3; i++ {
		clock.add(10 * time.Second)
		if r := giveApprovals(c, "prj-a", "mcp:claude"); r.state != remoteHeld {
			t.Fatalf("agent: %+v", r)
		}
		if c.dash.sec == readmodel.DashApprovals {
			t.Fatal("moved")
		}
	}
	c.dash.filters[readmodel.DashApprovals] = dashFilter{words: []string{"x"}, repos: []string{"api"}}
	rpress(c, "ctrl+o")
	if f := c.dash.filters[readmodel.DashApprovals]; !reflect.DeepEqual(f, dashFilter{lane: "prj-a"}) {
		t.Errorf("ctrl+o: %+v", f)
	}
}
