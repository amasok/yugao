package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the question before an accepted plan is thrown away, and on the lines under it
// (openspec/changes/archive/2026-12-22-review-layout design-thread.md 4.3).

// The plan thrown away and put again, and accepted, while the question is up: y throws away
// the version the question was about, which the store refuses, never the new one.
func TestAttackPlanAskKeepsVersion(t *testing.T) {
	t.Parallel()
	m, w := planModel(t, planThread("th_plan0000001", planOf("accepted", 1, "読んだ案")))
	runCmd(m, keyCmd(m, "x"))
	if m.confirm == nil {
		t.Fatalf("not asked (%q)", m.status)
	}
	m.ov.Threads[0].Plan = planOf("accepted", 3, "別の案")
	m.ovGen++
	runCmd(m, keyCmd(m, "y"))
	if got := w.got(); got != "discard-accepted-plan user:tui th_plan0000001 v1" {
		t.Errorf("wrote %q", got)
	}
}

// x in the agent tab asks for an accepted plan too.
func TestAttackPlanAskAgentTab(t *testing.T) {
	t.Parallel()
	m, ch, w := agentThreadsModel(t)
	for i := range m.ov.Threads {
		if m.ov.Threads[i].ID == "th_loc" {
			m.ov.Threads[i].Plan = planOf("accepted", 2, "案")
		}
	}
	ch.drafts = append(ch.drafts, readmodel.DraftItem{Thread: "th_loc", Kind: "plan", Body: "案", WrittenBy: "agent:mcp:claude",
		AuthorKind: "agent", Proposal: "accepted", Version: 2})
	navPump(m, m.loadConv())
	tv, ok := m.top().(*tabsView)
	if !ok {
		t.Fatalf("top %T", m.top())
	}
	tv.agent.sel = "th_loc"
	runCmd(m, tv.agent.key(m, "x"))
	if got := w.got(); got != "" || m.confirm == nil {
		t.Fatalf("x wrote %q without asking (%+v, %q)", got, m.confirm, m.status)
	}
	runCmd(m, keyCmd(m, "y"))
	if got := w.got(); got != "discard-accepted-plan user:tui th_loc v2" {
		t.Errorf("x, y wrote %q (%q)", got, m.status)
	}
}

// x on a dashboard row read as waiting, whose plan the preview reads as accepted since,
// does nothing but say so.
func TestAttackPlanDashAccepted(t *testing.T) {
	t.Parallel()
	hv, wr := hereResults(t, 160, 44, "user", func(ch *fakeChange) {
		ch.ov.Threads[0].Plan = planOf("accepted", 2, "対応の文")
		ch.drafts = append(ch.drafts, readmodel.DraftItem{Thread: "th_a", Kind: "plan", Path: "a.go", Line: 42, Body: "対応の文",
			WrittenBy: "agent:mcp:claude", AuthorKind: "agent", Proposal: "accepted", Request: resReqA, Version: 2})
	})
	c := hv.c
	for range 12 {
		rows := c.dashRows()
		r := rows[c.dash.cursor(rows)]
		if r.Kind == readmodel.DashResult && r.Result.ID == "pth_a" {
			res := *r.Result
			res.State = "waiting" // (as the row was read, before the plan was accepted)
			r.Result = &res
			c.status = ""
			runCmd2 := c.dashResultKey(r, "x")
			if c.status != tConvAlready.In(c.lang) || runCmd2 != nil || wr.got() != "" {
				t.Errorf("status %q, cmd %v, wrote %q", c.status, runCmd2 != nil, wr.got())
			}
			return
		}
		press2(c, "j")
	}
	t.Fatal("no row of the plan")
}

// n, esc and enter leave the accepted plan.
func TestAttackPlanAskNo(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"n", "esc", "enter"} {
		m, w := planModel(t, planThread("th_plan0000001", planOf("accepted", 1, "案")))
		runCmd(m, keyCmd(m, "x"))
		runCmd(m, keyCmd(m, k))
		if got := w.got(); got != "" || m.confirm != nil {
			t.Errorf("%s: wrote %q (%+v)", k, got, m.confirm)
		}
	}
}

// The rows of the lines under a plan keep the cursor when the watchers are read, when an
// agent comes and goes: on a row below them, and on the plan's own thread.
func TestAttackPlanNotesKeepCursor(t *testing.T) {
	t.Parallel()
	th := planThread("th_plan0000001", planOf("accepted", 1, "直します"))
	m, _ := planModel(t, th)
	at := func() row {
		screenOf(m) // (the rows made again)
		return m.dview.rows[m.dview.cursor]
	}
	onRow(t, m, func(r row) bool { return r.kind == rowLine && r.line.New == 5 })
	before := at()
	watching := readmodel.ChangeWatchers{Watchers: []readmodel.Watcher{{Writer: "agent:cli", State: readmodel.WatchStateWatching}}}
	for i, w := range []readmodel.ChangeWatchers{{}, watching, {}} {
		watchAt(m, w)
		if r := at(); r.kind != rowLine || r.line.New != before.line.New {
			t.Errorf("%d: the cursor moved to %+v", i, r)
		}
	}
	onRow(t, m, func(r row) bool { return r.block == "plan-unwatched" })
	watchAt(m, watching)
	if r := at(); r.thread != th.ID {
		t.Errorf("the note gone, the cursor left the thread: %+v", r)
	}
}

// At a narrow width no line under a plan is wider than the screen.
func TestAttackPlanNotesNarrow(t *testing.T) {
	t.Parallel()
	fix := readmodel.FixCommit{OID: strings.Repeat("b", 40), Subject: "とても長い件名の修正コミット とても長い件名の修正コミット とても長い件名", Source: "trailer", Lost: true}
	th := planThread("th_plan0000001", planOf("accepted", 2, "直します"))
	th.FixCommits = []readmodel.FixCommit{fix}
	th.Plan.Fixes = []readmodel.FixCommit{fix}
	m, _ := planModel(t, th)
	watchAt(m, readmodel.ChangeWatchers{})
	for _, w := range []int{100, 60, 40, 24} {
		m.width = w
		for _, l := range strings.Split(screenOf(m), "\n") {
			if (strings.Contains(l, "この案の") || strings.Contains(l, "見張って")) && cellWidth(l) > w {
				t.Errorf("width %d: %d cells: %q", w, cellWidth(l), l)
			}
		}
	}
}

// F on the line of a fix under a plan shows the thread's fix commits' diff.
func TestAttackPlanNoteF(t *testing.T) {
	t.Parallel()
	fix := readmodel.FixCommit{OID: strings.Repeat("b", 40), Subject: "直し", Source: "trailer"}
	th := planThread("th_plan0000001", planOf("accepted", 2, "直します"))
	th.FixCommits = []readmodel.FixCommit{fix}
	th.Plan.Fixes = []readmodel.FixCommit{fix}
	m, _ := planModel(t, th)
	onRow(t, m, func(r row) bool { return r.block == "planfix:"+fix.OID })
	keyCmd(m, "F")
	if m.dview.rng.thread != th.ID {
		t.Errorf("F: range %+v (%q)", m.dview.rng, m.status)
	}
}
