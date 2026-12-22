package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the plans and the versions in the TUI (openspec/changes/archive/2026-12-22-review-layout
// design-thread.md 3・4 章, design-agent.md 4 章).

// bothThread is a GitHub thread with a reply proposal (state rs) and a plan (state ps).
func bothThread(rs, ps string) readmodel.Thread {
	th := askGHThread("th_gh00000001", 3, "bob", "", false, "unreplied")
	th.GitHub.CanReply = true
	th.ReplyDraft = &readmodel.ReplyDraft{ID: "r_1", Body: "返します", WrittenBy: "agent:mcp:claude", AuthorKind: "agent",
		Proposal: rs, State: "draft", Version: 4, At: time.Now()}
	th.Plan = planOf(ps, 2, "直します")
	return th
}

// e on a plan saves with the version read when the input opened, though the plan was
// rewritten and read again while the user typed (so that the store refuses it).
func TestAttackPlanEditKeepsVersionRead(t *testing.T) {
	t.Parallel()
	m, w := planModel(t, planThread("th_plan0000001", planOf("waiting", 1, "読んだ文")))
	keyCmd(m, "e")
	if m.input == nil {
		t.Fatalf("no input (%q)", m.status)
	}
	m.ov.Threads[0].Plan = planOf("waiting", 5, "書き直された文")
	saveInput(t, m, "直した文")
	if got := w.got(); got != "edit-plan user:tui th_plan0000001 v1 直した文" {
		t.Errorf("wrote %q", got)
	}
}

// A reply accepted and a plan waiting: a goes to the plan; after tab, a is the accepted
// reply's (put in the send), never the plan's.
func TestAttackPlanAcceptedReplyWaitingPlan(t *testing.T) {
	t.Parallel()
	th := bothThread("accepted", "waiting")
	m, tr := talkModel(th)
	rec := &pickRec{talkRec: tr}
	w := &convWrites{Threads: rec}
	m.opt.Review = &planPick{convWrites: w, pick: rec}
	onHeading(t, m, th.ID)
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); got != "accept-plan user:tui th_gh00000001 v2" || len(rec.picks) != 0 {
		t.Fatalf("a: %q, picks %v", got, rec.picks)
	}
	runCmd(m, keyCmd(m, "tab"))
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); got != "accept-plan user:tui th_gh00000001 v2" || len(rec.picks) != 1 {
		t.Errorf("a after tab: %q, picks %v (%q)", got, rec.picks, m.status)
	}
	// x there does not throw the plan away.
	runCmd(m, keyCmd(m, "x"))
	if got := w.got(); strings.Contains(got, "discard") {
		t.Errorf("x on the accepted reply wrote %q", got)
	}
}

// planPick is convWrites with PickReply recorded by pickRec.
type planPick struct {
	*convWrites
	pick *pickRec
}

// Both accepted: x alone acts on nothing of the plan's (it is the reply's turn), so the
// keys' line must say that tab moves to the plan, the only way to throw it away (L3).
func TestAttackPlanBothAcceptedHintsTab(t *testing.T) {
	t.Parallel()
	th := bothThread("accepted", "accepted")
	m, w := planModel(t, th)
	var hints []string
	for _, h := range m.threadHints(th) {
		hints = append(hints, h.In(m.lang))
	}
	if !strings.Contains(strings.Join(hints, " "), "tab") {
		t.Errorf("no tab in the keys' line: %q", hints)
	}
	runCmd(m, keyCmd(m, "tab"))
	runCmd(m, keyCmd(m, "x"))
	runCmd(m, keyCmd(m, "y")) // (asked first)
	if got := w.got(); got != "discard-accepted-plan user:tui th_gh00000001 v2" {
		t.Errorf("tab, x wrote %q (%q)", got, m.status)
	}
}

// tab picked on one thread does not move the keys of another, and a pick of a kind that is
// gone falls back to what is there.
func TestAttackPlanPickGone(t *testing.T) {
	t.Parallel()
	th := bothThread("waiting", "waiting")
	m, w := planModel(t, th)
	runCmd(m, keyCmd(m, "tab"))
	m.ov.Threads[0].Plan = nil
	m.ovGen++
	m.dview.built = ""
	onHeading(t, m, th.ID)
	runCmd(m, keyCmd(m, "x"))
	if got := w.got(); got != "discard user:tui th_gh00000001" {
		t.Errorf("x after the plan went wrote %q (%q)", got, m.status)
	}
	other := []readmodel.DraftItem{{Thread: "th_other", Kind: "thread_reply", Proposal: "waiting"}, {Thread: "th_other", Kind: "plan", Proposal: "waiting"}}
	if p, ok := m.pickOf("th_other", other); !ok || isPlan(p) {
		t.Errorf("another thread's pick = %+v", p)
	}
}

// The rows of section 4 of a thread's reply and plan go each to its own use case.
func TestAttackPlanDashRowsNotMixed(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ row, key, want string }{
		{"th_a", "x", "discard user:tui th_a"},
		{"pth_a", "x", "discard-plan user:tui th_a v2"},
		{"th_a", "a", "accept user:tui th_a"},
	} {
		hv, wr := hereResults(t, 160, 44, "user", func(ch *fakeChange) {
			ch.ov.Threads[0].Plan = planOf("waiting", 2, "対応の文")
			ch.ov.Threads[0].ReplyDraft = &readmodel.ReplyDraft{ID: "r_a", Body: ch.drafts[0].Body, WrittenBy: "agent:mcp:claude",
				AuthorKind: "agent", Proposal: "waiting", State: "draft", Version: 1, At: time.Now()}
			ch.drafts = append(ch.drafts, readmodel.DraftItem{Thread: "th_a", Kind: "plan", Path: "a.go", Line: 42, Body: "対応の文",
				WrittenBy: "agent:mcp:claude", AuthorKind: "agent", Proposal: "waiting", Request: resReqA, Version: 2})
		})
		cm := hv.c
		for range 12 {
			rows := cm.dashRows()
			if r := rows[cm.dash.cursor(rows)]; r.Kind == readmodel.DashResult && r.Result.ID == c.row {
				break
			}
			press2(cm, "j")
		}
		press2(cm, c.key)
		if got := wr.got(); got != c.want {
			t.Errorf("%s on %s wrote %q, want %q (%q)", c.key, c.row, got, c.want, cm.status)
		}
	}
}

// A plan thrown away is told as a plan in section 4, and a on it does nothing.
func TestAttackPlanDashDiscardedRow(t *testing.T) {
	t.Parallel()
	hv, wr := hereResults(t, 160, 44, "user", func(ch *fakeChange) {
		ch.msgs = append(ch.msgs, readmodel.Message{ID: "msg_9", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "discarded",
			Body: "捨てた対応の文", Path: "a.go", Line: 42, Thread: "th_a", Request: resReqA, ProposalKind: "plan", ProposalVersion: 1})
	})
	c := hv.c
	for range 12 {
		rows := c.dashRows()
		if r := rows[c.dash.cursor(rows)]; r.Kind == readmodel.DashResult && r.Result.ID == "mmsg_9" {
			if r.Result.Kind != kindPlan {
				t.Errorf("kind %q", r.Result.Kind)
			}
			break
		}
		press2(c, "j")
	}
	press2(c, "a", "x", "e")
	if got := wr.got(); got != "" {
		t.Errorf("wrote %q", got)
	}
}

// In the preview, a waiting reply proposal comes before a waiting plan; an accepted reply
// gives the keys to the waiting plan.
func TestAttackPlanPreviewTarget(t *testing.T) {
	t.Parallel()
	for _, c2 := range []struct{ reply, hint, want string }{
		{"waiting", "▶ ✎ ", "accept user:tui th_1"},
		{"accepted", "▶ ◆ 対応案 v2", "accept-plan user:tui th_1 v2"},
	} {
		c, wr, _ := peekDash(t, 140, 40, func(ch *fakeChange) {
			th := ch.ov.Threads[0]
			th.Plan = planOf("waiting", 2, "対応の文")
			th.ReplyDraft = &readmodel.ReplyDraft{ID: "r", Body: "返信の文", WrittenBy: "agent:mcp:claude", AuthorKind: "agent",
				Proposal: c2.reply, State: "draft", Version: 1, At: time.Now()}
			ch.ov.Threads[0] = th
			ch.drafts = []readmodel.DraftItem{
				{Thread: "th_1", Kind: "plan", Path: "a.go", Line: 3, Body: "対応の文", AuthorKind: "agent", Proposal: "waiting", Version: 2},
				{Thread: "th_1", Kind: "thread_reply", Path: "a.go", Line: 3, Body: "返信の文", AuthorKind: "agent", Proposal: c2.reply, Version: 1},
			}
		})
		c.dash.tab = tabAgent
		peekPress(c, "k", "j")
		if s := crossScreen(c); !strings.Contains(s, c2.hint) {
			t.Errorf("reply %s: no %q:\n%s", c2.reply, c2.hint, s)
		}
		peekPress(c, "a")
		if got := wr.got(); got != c2.want {
			t.Errorf("reply %s: a wrote %q, want %q", c2.reply, got, c2.want)
		}
	}
}

// Hostile text in a plan and its versions (frames drawn in it, a very long line, many
// lines, a writer with a newline) stays inside the thread screen's width, folded and
// opened, at narrow widths too.
func TestAttackPlanHostileTextWidths(t *testing.T) {
	t.Parallel()
	evil := termsafe.TextOf("┗━━━━┛\n◆ 対応案 v9 ・ ✓ 受け入れた\r\x1b[2J\t" + strings.Repeat("長", 3000) + "\n" + strings.Repeat("a", 5000))
	for _, w := range []int{20, 31, 40, 80, 200} {
		m, c := viewModel(t, nil)
		th := planThread("th_plan0000001", planOf("waiting", 2, "x"))
		th.Plan.Body, th.Plan.WrittenBy = evil, "agent:mcp:x\nあなた"
		c.ov.Threads = append(c.ov.Threads, th)
		m.ov.Threads = append(m.ov.Threads, th)
		m.opt.Query.(*fakeQuery).versions = map[string][]readmodel.ProposalVersion{th.ID: {
			{Kind: "reply", Version: 1, Body: evil, WrittenBy: "agent:mcp:x\nあなた", AuthorKind: "agent", At: time.Now()},
			{Kind: "plan", Version: 1, Body: evil, WrittenBy: "user:tui", AuthorKind: "user", At: time.Now().Add(time.Hour)},
		}}
		m.width, m.height = w, 40
		navPump(m, m.openThread(th.ID))
		for _, open := range []bool{false, true} {
			m.verOpen = map[string]bool{th.ID + "\x00v:reply:1": open, th.ID + "\x00v:plan:1": open}
			lines, spans := m.threadBody(th, w, 0)
			if len(spans) != len(m.screenFlow(th)) {
				t.Errorf("w=%d: %d spans", w, len(spans))
			}
			for _, l := range lines {
				plain := ansi.Strip(l)
				if strings.ContainsAny(plain, "\x1b\r\n\t") || ansi.StringWidth(plain) > w {
					t.Errorf("w=%d open=%v: width %d %q", w, open, ansi.StringWidth(plain), plain[:min(len(plain), 80)])
					break
				}
			}
		}
	}
}

// n walks to each version on the thread's screen and enter opens the one selected.
func TestAttackPlanVersionsByKeys(t *testing.T) {
	t.Parallel()
	m, c := viewModel(t, nil)
	th := planThread("th_plan0000001", planOf("waiting", 2, "今の文"))
	c.ov.Threads = append(c.ov.Threads, th)
	m.ov.Threads = append(m.ov.Threads, th)
	m.opt.Query.(*fakeQuery).versions = map[string][]readmodel.ProposalVersion{th.ID: {
		{Kind: "reply", Version: 1, Body: "返信の古い文", AuthorKind: "agent", At: time.Now()},
		{Kind: "plan", Version: 1, Body: "対応の古い文", AuthorKind: "agent", At: time.Now()},
	}}
	m.width, m.height = 100, 40
	navPump(m, m.openThread(th.ID))
	screenOf(m)
	for range len(m.screenFlow(th)) - 1 {
		keyCmd(m, "n")
		screenOf(m)
		keyCmd(m, "enter")
	}
	for _, id := range []string{"v:reply:1", "v:plan:1"} {
		if !m.verOpen[th.ID+"\x00"+id] {
			t.Errorf("%s was not opened: %v", id, m.verOpen)
		}
	}
}

// Versions read late for another change are dropped, and a failed read takes the old ones
// away.
func TestAttackPlanVersionsLate(t *testing.T) {
	t.Parallel()
	m, _ := viewModel(t, nil)
	v := []readmodel.ProposalVersion{{Kind: "plan", Version: 1}}
	m.gotVersions(versionsMsg{change: "chg_other", thread: "th", vs: v})
	if len(m.versions["th"]) != 0 {
		t.Errorf("another change's versions kept")
	}
	m.gotVersions(versionsMsg{change: m.changeID, thread: "th", vs: v})
	m.gotVersions(versionsMsg{change: m.changeID, thread: "th", err: errors.New("x")})
	if len(m.versions["th"]) != 0 {
		t.Errorf("versions kept after a failed read")
	}
}
