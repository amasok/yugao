package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// A proposal not shown whole is not accepted by the first a, which only opens it (#273).

// longText is a proposal of n lines, each a paragraph of its own when drawn as Markdown.
func longText(n int) string {
	ls := make([]string, n)
	for i := range ls {
		ls[i] = fmt.Sprintf("- 直す所%02d", i+1)
	}
	return strings.Join(ls, "\n")
}

func TestReadFirstInTheDiff(t *testing.T) {
	t.Parallel()
	const id = "th_plan0000001"
	m, w := planModel(t, planThread(id, planOf("waiting", 2, longText(40))))
	m.height = 90
	if s := screenOf(m); strings.Contains(s, "直す所40") {
		t.Fatalf("the plan is not cut:\n%s", s)
	}
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); got != "" || m.status != tPropOpened.In(m.lang) {
		t.Fatalf("a on a plan cut wrote %q (%q)", got, m.status)
	}
	if s := screenOf(m); !strings.Contains(s, "直す所01") || !strings.Contains(s, "直す所40") {
		t.Fatalf("a did not open it:\n%s", s)
	}
	if r := m.dview.rows[m.dview.cursor]; r.block != "plan" || r.nth != 0 {
		t.Errorf("cursor on %+v", r)
	}

	// Rewritten since: it is to be read again.
	m.ov.Threads[0].Plan = planOf("waiting", 3, longText(41))
	m.ovGen++
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); got != "" {
		t.Fatalf("a on the plan rewritten wrote %q", got)
	}
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); got != "accept-plan user:tui "+id+" v3" {
		t.Errorf("a again wrote %q (%q)", got, m.status)
	}
}

// A plan not cut, but not all on the screen, is brought there first.
func TestReadFirstBelowTheScreen(t *testing.T) {
	t.Parallel()
	const id = "th_plan0000001"
	m, w := planModel(t, planThread(id, planOf("waiting", 2, longText(8))))
	m.height = 20
	if s := screenOf(m); strings.Contains(s, "直す所08") {
		t.Fatalf("the plan is all on the screen:\n%s", s)
	}
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); got != "" || m.status != tPropOpened.In(m.lang) {
		t.Fatalf("a wrote %q (%q)", got, m.status)
	}
	if s := screenOf(m); !strings.Contains(s, "直す所01") || !strings.Contains(s, "直す所08") {
		t.Errorf("not brought to the screen:\n%s", s)
	}
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); got != "accept-plan user:tui "+id+" v2" {
		t.Errorf("a again wrote %q (%q)", got, m.status)
	}
}

// What the drawing of a plan leaves out is told on its frame, also after a comment of the
// same text was drawn.
func TestPlanHiddenPartsTold(t *testing.T) {
	t.Parallel()
	body := "上限を足す\n\n[//]: # (鍵も消す)"
	th := planThread("th_plan0000001", planOf("waiting", 1, body))
	th.Comments = append(th.Comments, fakeComment("c_same", "agent:mcp:claude", body))
	m, _ := planModel(t, th)
	m.height = 60
	for range 2 {
		s := screenOf(m)
		if i := strings.Index(s, "対応案 v1"); i < 0 || !strings.Contains(s[i:], "見えない部分") {
			t.Fatalf("the plan does not tell its hidden part:\n%s", s)
		}
		m.ovGen++
	}
}

// e and x are as before; a thread folded is opened with its proposal whole, so that the
// second press acts.
func TestReadFirstOtherKeys(t *testing.T) {
	t.Parallel()
	const id = "th_plan0000001"
	m, w := planModel(t, planThread(id, planOf("waiting", 2, longText(40))))
	runCmd(m, keyCmd(m, "x"))
	if got := w.got(); got != "discard-plan user:tui "+id+" v2" {
		t.Errorf("x wrote %q", got)
	}
	m, _ = planModel(t, planThread(id, planOf("waiting", 2, longText(40))))
	keyCmd(m, "e")
	if m.input == nil {
		t.Errorf("e opened no input (%q)", m.status)
	}
	m, w = planModel(t, planThread(id, planOf("waiting", 2, longText(40))))
	m.dview.setOpen(m, id, false)
	m.dview.build(m)
	onHeading(t, m, id)
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); got != "" {
		t.Fatalf("a on a folded thread wrote %q", got)
	}
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); got != "accept-plan user:tui "+id+" v2" {
		t.Errorf("a again wrote %q (%q)", got, m.status)
	}
}

func TestReadFirstInThePane(t *testing.T) {
	t.Parallel()
	const id = "th_plan0000001"
	th := planThread(id, planOf("waiting", 2, longText(40)))
	th.Stage = "plan_waiting"
	m, w := planModel(t, th)
	m.convPane = true
	m.conv = convState{key: "k", change: m.changeID, drafts: []readmodel.DraftItem{{Thread: id, Kind: "plan", Path: "a.go", Line: 3,
		Body: termsafe.TextOf(longText(40)), AuthorKind: "agent", Proposal: "waiting", Version: 2}}}
	m.dview.build(m)
	onLine(t, m, "three")
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); got != "" || m.status != tPropOpened.In(m.lang) {
		t.Fatalf("a wrote %q (%q)", got, m.status)
	}
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); got != "accept-plan user:tui "+id+" v2" {
		t.Errorf("a again wrote %q (%q)", got, m.status)
	}
}

// With the plan picked and accepted, a does not put the reply proposal waiting in the send
// (which would accept it, not read): it says to pick it (#260).
func TestReadFirstReplyBesideAcceptedPlan(t *testing.T) {
	t.Parallel()
	check := func(where string, m *Model, press func(string)) {
		t.Helper()
		w := &convWrites{}
		rec := &pickRec{}
		m.opt.Review = &planPick{convWrites: w, pick: rec}
		w.Threads = rec
		press("tab")
		press("a")
		if w.got() != "" || len(rec.picks) != 0 || m.status != tPickWaiting.In(m.lang) {
			t.Errorf("%s: a wrote %q, picks %v (%q)", where, w.got(), rec.picks, m.status)
		}
		press("tab")
		press("a")
		if w.got() != "" || m.status != tPropOpened.In(m.lang) {
			t.Errorf("%s: a on the reply proposal cut wrote %q (%q)", where, w.got(), m.status)
		}
	}
	th := bothThread("waiting", "accepted")
	th.ReplyDraft.Body = termsafe.TextOf(longText(40))
	m, _ := planModel(t, th)
	m.height, m.propPick = 60, map[string]string{th.ID: "reply"}
	check("diff", m, func(s string) { runCmd(m, keyCmd(m, s)) })

	am, _, _ := agentThreadsModel(t)
	for i := range am.ov.Threads {
		if x := &am.ov.Threads[i]; x.ID == "th_plan" {
			x.ReplyDraft.Body, x.Plan = termsafe.TextOf(longText(40)), planOf("accepted", 2, "直します")
		}
	}
	am.width, am.height, am.propPick = 140, 60, map[string]string{"th_plan": "reply"}
	am.top().(*tabsView).agent.sel = "th_plan"
	screenOf(am)
	check("agent tab", am, func(s string) { typ(am, s) })
}

// The agent tab: a proposal cut, and one that is not but whose first lines are above the
// screen, are opened from their first line.
func TestReadFirstOnTheAgentTab(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ w, h, lines int }{{140, 60, 40}, {80, 60, 40}, {140, 20, 18}, {80, 24, 18}} {
		m, _, w := agentThreadsModel(t)
		for i := range m.ov.Threads {
			if m.ov.Threads[i].ID == "th_plan" {
				m.ov.Threads[i].ReplyDraft.Body = termsafe.TextOf(longText(tc.lines))
			}
		}
		m.width, m.height = tc.w, tc.h
		m.top().(*tabsView).agent.sel = "th_plan"
		screenOf(m)
		typ(m, "a")
		if got := w.got(); got != "" || m.status != tPropOpened.In(m.lang) {
			t.Fatalf("%+v: a wrote %q (%q)", tc, got, m.status)
		}
		if s := screenOf(m); !strings.Contains(s, "返信の下書き (未送信)") || !strings.Contains(s, "直す所01") {
			t.Errorf("%+v: not shown from its first line:\n%s", tc, s)
		}
		typ(m, "G")
		if s := screenOf(m); !strings.Contains(s, fmt.Sprintf("直す所%02d", tc.lines)) {
			t.Errorf("%+v: its end is not shown:\n%s", tc, s)
		}
		typ(m, "a")
		if got := w.got(); got != "accept user:tui th_plan" {
			t.Errorf("%+v: a again wrote %q (%q)", tc, got, m.status)
		}
	}
}

// On the dashboard, a on a result or on the preview's proposal not shown whole opens the
// change on the agent tab with it; a there accepts it.
func TestReadFirstOnTheDashboard(t *testing.T) {
	t.Parallel()
	enter := func(t *testing.T, c *CrossModel, first, last string) {
		t.Helper()
		if c.inner == nil {
			t.Fatalf("a did not open the change (%q):\n%s", c.status, crossScreen(c))
		}
		if s := crossScreen(c); !strings.Contains(s, first) || !strings.Contains(s, "もう一度 a を押すと受け入れます") {
			t.Errorf("not opened with the proposal:\n%s", s)
		}
		press2(c, "G")
		if s := crossScreen(c); !strings.Contains(s, last) {
			t.Errorf("its end is not shown:\n%s", s)
		}
	}
	for _, tc := range []struct {
		w, h  int
		lines int
	}{{80, 40, 2}, {160, 44, 60}} {
		hv, wr := hereResults(t, tc.w, tc.h, "user", func(ch *fakeChange) { ch.drafts[0].Body = termsafe.TextOf(longText(tc.lines)) })
		c := hv.c
		press2(c, "j", "j", "j")
		crossScreen(c)
		press2(c, "a")
		if got := wr.got(); got != "" {
			t.Fatalf("%+v: a wrote %q", tc, got)
		}
		enter(t, c, "直す所01", fmt.Sprintf("直す所%02d", tc.lines))
		c.inner.opt.Review = wr
		press2(c, "a")
		if got := wr.got(); got != "accept user:tui th_a" {
			t.Errorf("%+v: a again wrote %q", tc, got)
		}
	}
	// A text of 2 lines shown whole in the preview is accepted at once.
	hv, wr := hereResults(t, 160, 44, "user", func(ch *fakeChange) { ch.drafts[0].Body = termsafe.TextOf(longText(2)) })
	press2(hv.c, "j", "j", "j")
	crossScreen(hv.c)
	press2(hv.c, "a")
	if got := wr.got(); got != "accept user:tui th_a" {
		t.Errorf("a on one shown whole wrote %q (%q)", got, hv.c.status)
	}
	// The preview of a change's row.
	c, w, _ := peekDash(t, 120, 40, func(ch *fakeChange) { ch.drafts[0].Body = termsafe.TextOf(longText(60)) })
	c.dash.tab = tabAgent
	peekPress(c, "k", "j")
	crossScreen(c)
	peekPress(c, "a")
	if got := w.got(); got != "" {
		t.Errorf("a on the preview wrote %q", got)
	}
}
