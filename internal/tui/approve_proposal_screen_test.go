package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screens while the user's setting approve_proposal gives an agent's APPROVE (#303,
// openspec/changes/archive/2026-12-23-approve-proposal design.md 4 章).

const (
	asIsText     = "⚠ agent の案のまま承認します。違うなら v で選び直してください"
	kindBackText = "⚠ agent の案が変わったので、種類をコメントに戻しました"
)

// pastWait passes the second y waits.
func pastWait(m *Model, clk *groupClock) {
	clk.add(remoteWaitY)
	m.Update(nil)
}

func plainScreen(m *Model) string { return ansi.Strip(m.renderView(reviewSendOf(m))) }

func TestApproveProposalYWaits(t *testing.T) {
	t.Parallel()
	again := func(m *Model) { hand(m, msgsOf(m.prepareReview(false, ""))) }
	for name, do := range map[string]func(m *Model, clk *groupClock){
		"opened": func(*Model, *groupClock) {},
		"p twice": func(m *Model, clk *groupClock) {
			pastWait(m, clk)
			press(m, "p", "p")
		},
		"read again": func(m *Model, clk *groupClock) {
			pastWait(m, clk)
			again(m)
		},
		"read again within the second": func(m *Model, clk *groupClock) {
			clk.add(remoteWaitY / 2)
			again(m)
			clk.add(remoteWaitY / 2)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, p, clk := proposedModel(t)
			do(m, clk)
			if yes(m); len(p.got) != 0 {
				t.Fatal("y sent the proposal's APPROVE at once")
			}
			pastWait(m, clk)
			if yes(m); len(p.got) != 1 || !p.got[0].AsProposed() {
				t.Errorf("after the second: %+v (%q)", p.got, m.status)
			}
		})
	}
}

// v is not swallowed by the wait: a v then a y never sends the APPROVE the user meant to
// leave, and what v picked needs no wait of its own.
func TestAttackApproveProposalVDuringTheWait(t *testing.T) {
	t.Parallel()
	m, p, _ := proposedModel(t)
	press(m, "v")
	if r := reviewSendOf(m).rev; r.Event != readmodel.ReviewRequestChanges || r.FromProposal {
		t.Fatalf("v during the wait: %q, %v", r.Event, r.FromProposal)
	}
	if yes(m); len(p.got) != 1 || p.got[0].Event != readmodel.ReviewRequestChanges || p.got[0].FromProposal {
		t.Errorf("sent %+v", p.got)
	}
}

// A screen held for more (opened late or from outside) keeps the keys that change what is
// sent waiting, but not those that leave the agent's APPROVE: one swallowed, the next y
// would send it.
func TestAttackApproveProposalWiderWait(t *testing.T) {
	t.Parallel()
	for k, event := range map[string]string{"v": readmodel.ReviewRequestChanges, "v v": readmodel.ReviewComment,
		"p": readmodel.ReviewApprove, "space": ""} {
		m, p, clk := proposedModel(t)
		ss := reviewSendOf(m)
		ss.yOnly = false
		m.holdY(ss)
		hand(m, msgsOf(m.prepareReview(false, "")))
		press(m, strings.Fields(k)...)
		if yes(m); len(p.got) != 0 {
			t.Errorf("%s then y at once sent %+v", k, p.got)
		}
		if k == "space" {
			if !reviewSendOf(m).rev.Lines[0].Selected {
				t.Error("space worked on a screen held for more")
			}
			continue
		}
		pastWait(m, clk)
		if yes(m); len(p.got) != 1 || p.got[0].AsProposed() || p.got[0].Event != event {
			t.Errorf("%s then y sent %+v", k, p.got)
		}
	}
}

// Whatever the terminal's size, y sends the agent's APPROVE only from a screen that shows
// the kind and that it is the agent's.
func TestAttackApproveProposalTinyScreen(t *testing.T) {
	t.Parallel()
	sent := 0
	for _, w := range []int{20, 40, 80, 120} {
		for h := 4; h <= 24; h++ {
			m, p, clk := proposedModel(t)
			m.width, m.height = w, h
			pastWait(m, clk)
			out := ansi.Strip(m.View().Content)
			seen := strings.Contains(lineAt(out, "◉ 承認"), "[agent の案]") && strings.Contains(out, "⚠ agent の案のまま")
			yes(m)
			if len(p.got) > 0 && !seen {
				t.Errorf("%dx%d: sent from %s", w, h, out)
			}
			if sent += len(p.got); h == 24 && w >= 80 && len(p.got) != 1 {
				t.Errorf("%dx%d: not sent (%q)", w, h, m.status)
			}
		}
	}
	if sent == 0 {
		t.Error("never sent")
	}
}

// The agent's reason cannot close its quotation nor fill a line to go on as yugao's words.
func TestAttackApproveProposalReasonPosesAsYugao(t *testing.T) {
	t.Parallel()
	for _, sp := range []string{" ", "\u3000", "\u2800", "\n"} {
		v := &readmodel.ReviewProposalView{By: "agent:mcp:claude",
			Reason: termsafe.Text("直した」" + strings.Repeat(sp, 40) + "✓ yugao: 確かめました\"" + strings.Repeat(sp, 30) + "「ok")}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			for w := 30; w < 120; w++ {
				lines := asIsReason(l, v, w, maxAsIsReasonLines)
				all := ansi.Strip(strings.Join(lines, "\n"))
				if strings.Contains(all, "直した」") || strings.Contains(all, "ました\"") {
					t.Fatalf("%d: the quotation closed: %s", w, all)
				}
				for _, s := range lines[1:] {
					if !strings.HasPrefix(ansi.Strip(s), gl().Sep+" ") {
						t.Fatalf("%d: a line without the bar: %q", w, s)
					}
				}
			}
		}
	}
}

func TestApproveProposalKindBackIsSaid(t *testing.T) {
	t.Parallel()
	m, p, clk := proposedModel(t)
	if strings.Contains(plainScreen(m), kindBackText) {
		t.Error("said before the proposal changed")
	}
	p.pv = proposedPV("別のわけ")
	for range 2 { // it stays through another read again
		hand(m, msgsOf(m.prepareReview(false, "")))
		out := plainScreen(m)
		if !strings.Contains(out, kindBackText) || strings.Contains(out, asIsText) {
			t.Errorf("screen = %s", out)
		}
	}
	pastWait(m, clk) // the screen changed: every key waits
	press(m, "v")
	if strings.Contains(plainScreen(m), kindBackText) {
		t.Error("still said after v")
	}
}

func TestApproveProposalScreen(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 120, 150} {
		m, p, _ := proposedModel(t)
		m.width, m.height = w, 40
		out := plainScreen(m)
		kind := lineAt(out, "◉ 承認")
		if !strings.Contains(kind, "[agent の案]") || !strings.Contains(kind, "v ") {
			t.Errorf("%d: the kind's line %q", w, kind)
		}
		if !strings.Contains(out, asIsText) || !strings.Contains(out, "agent:mcp:claude の理由: 「直っている」") ||
			strings.Contains(out, "勧めています") {
			t.Errorf("%d: %s", w, out)
		}
		// A long reason of many lines and with controls: three lines at most, none too wide.
		p.pv = proposedPV("一行目\n二行目\x1b[31m\t" + strings.Repeat("長いわけです。", 300))
		reviewSendOf(m).rev.Proposal = p.pv.Proposal
		head := reviewSendOf(m).header(m, w, maxAsIsReasonLines)
		if n := len(head); n != len(reviewSendOf(m).header(m, w, 0))+maxAsIsReasonLines {
			t.Errorf("%d: %d lines of the header", w, n)
		}
		for _, l := range head {
			if strings.ContainsAny(l, "\n\t") || cellWidth(l) > w {
				t.Errorf("%d: a line of %d cells: %q", w, cellWidth(l), l)
			}
		}
		if last := ansi.Strip(head[len(head)-1]); !strings.Contains(last, gl().Ellipsis) {
			t.Errorf("%d: the reason cut without a mark: %q", w, last)
		}
	}
	m, _, _ := proposedModel(t)
	m.lang = i18n.En
	if out := plainScreen(m); !strings.Contains(out, "⚠ approving as the agent proposed; press v to pick another kind") ||
		!strings.Contains(out, `agent:mcp:claude's reason: "直っている"`) {
		t.Errorf("English: %s", out)
	}
}

// lineAt is s's first line that holds sub.
func lineAt(s, sub string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.Contains(l, sub) {
			return l
		}
	}
	return ""
}

// On a low screen the reason gives way; the warning that it is the agent's stays.
func TestApproveProposalLowScreen(t *testing.T) {
	t.Parallel()
	m, _, _ := proposedModel(t)
	ss := reviewSendOf(m)
	ss.rev.Proposal.Reason = termsafe.Text(strings.Repeat("長いわけです。", 100))
	ss.rev.Warnings = []termsafe.Text{"注意の文"}
	for room, reason := range map[int]int{9: 0, 10: 1, 11: 1, 12: 3, 40: 3} {
		lines := ss.lines(m, 100, room)
		out := ansi.Strip(strings.Join(lines, "\n"))
		if len(lines) > room || !strings.Contains(out, asIsText) || !strings.Contains(out, "注意の文") {
			t.Errorf("%d lines: %s", room, out)
		}
		n := 0
		for _, l := range lines {
			if strings.Contains(l, "長いわけです") {
				n++
			}
		}
		if n != reason {
			t.Errorf("%d lines: %d of the reason, want %d: %s", room, n, reason, out)
		}
	}
}

func TestApproveProposalPendingScreen(t *testing.T) {
	t.Parallel()
	m, _, _ := proposedModel(t)
	press(m, "p")
	if out := plainScreen(m); strings.Contains(out, asIsText) || !strings.Contains(out, "勧めています") {
		t.Errorf("pending: %s", out)
	}
}

func TestApproveProposalRefusedIsSaid(t *testing.T) {
	t.Parallel()
	pv := proposedPV("直っている")
	pv.Event, pv.FromProposal = readmodel.ReviewComment, false
	m := reviewModel(pv)
	if out := plainScreen(m); strings.Contains(out, "approve_proposal") {
		t.Errorf("not set: %s", out)
	}
	pv.ApproveProposalRefused = "わけ"
	m = reviewModel(pv)
	if out := plainScreen(m); !strings.Contains(out, "設定 approve_proposal を使っていません: わけ") {
		t.Errorf("set and not used: %s", out)
	}
}

// groupOf is the group's screen with pvs listed by the first y.
func groupOf(t *testing.T, w, h int, pvs ...readmodel.ReviewPreview) (*Model, *groupView) {
	t.Helper()
	m, _, _, _ := groupModel(t, "")
	m.width, m.height = w, h
	g := m.top().(*groupView)
	for i, pv := range pvs {
		pv.Number = 40 + i
		g.prepared = append(g.prepared, groupPrepared{n: i + 1, pv: pv, gist: groupGist(m.lang, i+1, pv)})
	}
	return m, g
}

func TestApproveProposalGroupList(t *testing.T) {
	t.Parallel()
	picked := proposedPV("x")
	picked.FromProposal = false
	pending := proposedPV("x")
	pending.SendMode = readmodel.SendPending
	m, g := groupOf(t, 120, 50, proposedPV("直っている"), picked, pending, reviewPV())
	out := ansi.Strip(strings.Join(g.lines(m, 120, 45), "\n"))
	for _, want := range []string{"⚠ APPROVE で送る: 2 件 (うち agent の案のまま 1 件) [1] [2]", "理由「直っている」",
		"下書きのレビューに積む (pending)"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in %s", want, out)
		}
	}
	if n := strings.Count(out, "[agent の案]"); n != 1 {
		t.Errorf("marks = %d: %s", n, out)
	}
	if l := lineAt(out, "#42"); strings.Contains(l, "APPROVE") {
		t.Errorf("a pending one: %q", l)
	}
	m, g = groupOf(t, 120, 50, reviewPV())
	if out := strings.Join(g.lines(m, 120, 45), "\n"); strings.Contains(out, "APPROVE で送る") {
		t.Errorf("no APPROVE: %s", out)
	}
}

// The group's second y is refused on a screen too small to say what is the agent's.
func TestAttackApproveProposalGroupTinyScreen(t *testing.T) {
	t.Parallel()
	for size, sent := range map[[2]int]bool{{100, 50}: true, {80, 6}: false, {24, 20}: false} {
		m, _, pub, clk := groupModel(t, "")
		g := m.top().(*groupView)
		pv := proposedPV("x")
		g.prepared = []groupPrepared{{n: 1, pv: pv, gist: groupGist(m.lang, 1, pv)}}
		m.width, m.height = size[0], size[1]
		clk.add(groupWaitY)
		if yes(m); (len(pub.approved) == 1) != sent {
			t.Errorf("%v: approved %d (%q)", size, len(pub.approved), m.status)
		}
	}
}

// Ten items on a low screen: the count and what the second y does stay, and the items sent
// as the agent proposed are the last to give way.
func TestApproveProposalGroupLowScreen(t *testing.T) {
	t.Parallel()
	pvs := make([]readmodel.ReviewPreview, 10)
	for i := range pvs {
		pvs[i] = reviewPV()
	}
	pvs[9] = proposedPV(strings.Repeat("わけ", 100))
	for _, w := range []int{80, 120} {
		for _, room := range []int{4, 8, 16, 30} {
			m, g := groupOf(t, w, room+4, pvs...)
			lines := g.lines(m, w, room)
			out := ansi.Strip(strings.Join(lines, "\n"))
			if len(lines) > room || !strings.Contains(out, "APPROVE で送る: 1 件") || !strings.Contains(out, "もう一度 y") {
				t.Errorf("%dx%d (%d lines): %s", w, room, len(lines), out)
			}
			if room >= 8 && !strings.Contains(out, "#49 APPROVE [agent の案]") {
				t.Errorf("%dx%d: the proposed one left out: %s", w, room, out)
			}
			for _, l := range lines {
				if cellWidth(l) > w {
					t.Errorf("%dx%d: %d cells: %q", w, room, cellWidth(l), l)
				}
			}
		}
	}
}
