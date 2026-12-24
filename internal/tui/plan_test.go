package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// A thread's plan in the TUI (openspec/changes/archive/2026-12-22-review-layout design-thread.md 3・4 章,
// design-agent.md 4 章, tasks.md 6.6).

// planOf is a plan of the agent's, in state st ("waiting" or "accepted"), at version v.
func planOf(st string, v int, body string) *readmodel.Plan {
	p := &readmodel.Plan{Body: termsafe.TextOf(body), WrittenBy: "agent:mcp:claude", AuthorKind: "agent", State: st, Version: v,
		At: time.Now().Add(-time.Minute)}
	if st == "accepted" {
		at := time.Now()
		p.AcceptedAt = &at
	}
	return p
}

// planThread is a local thread of one's own change on line 3 with plan p.
func planThread(id string, p *readmodel.Plan) readmodel.Thread {
	th := talkThread(id, "plan_waiting", fakeComment(id+"_c", me, "見て"))
	th.Comments[0].Draft, th.Comments[0].At = false, time.Now().Add(-time.Hour)
	th.Plan = p
	return th
}

// planModel is the diff with thread th, its writes recorded, the cursor on its heading.
func planModel(t *testing.T, th readmodel.Thread) (*Model, *convWrites) {
	t.Helper()
	m, _ := talkModel(th)
	w := &convWrites{}
	m.opt.Review = w
	onHeading(t, m, th.ID)
	return m, w
}

// The plan is drawn in its own frame at the thread's end, with its version and state.
func TestPlanFrameInTheFlow(t *testing.T) {
	t.Parallel()
	m, _ := planModel(t, planThread("th_plan0000001", planOf("waiting", 2, "上限を足して直します")))
	out := screenOf(m)
	for _, s := range []string{"◆ 対応案 v2", "受け入れ待ち", "上限を足して直します"} {
		if !strings.Contains(out, s) {
			t.Errorf("no %q:\n%s", s, out)
		}
	}
	m2, _ := planModel(t, planThread("th_plan0000002", planOf("accepted", 1, "受け入れた文")))
	if out := screenOf(m2); !strings.Contains(out, "◆ 対応案 v1") || !strings.Contains(out, "✓ 受け入れた") {
		t.Errorf("accepted plan:\n%s", out)
	}
}

// a, e and x on a thread whose only proposal is its plan act on the plan, with the version
// read; x throws an accepted plan away too (the leader's L3), a does not take it again.
func TestPlanKeys(t *testing.T) {
	t.Parallel()
	m, w := planModel(t, planThread("th_plan0000001", planOf("waiting", 2, "直します")))
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); got != "accept-plan user:tui th_plan0000001 v2" {
		t.Errorf("a wrote %q (status %q)", got, m.status)
	}
	m, w = planModel(t, planThread("th_plan0000001", planOf("waiting", 3, "直します")))
	runCmd(m, keyCmd(m, "x"))
	if got := w.got(); got != "discard-plan user:tui th_plan0000001 v3" {
		t.Errorf("x wrote %q", got)
	}
	m, _ = planModel(t, planThread("th_plan0000001", planOf("waiting", 1, "直します")))
	keyCmd(m, "e")
	if m.input == nil || m.input.kind != inAcceptEdit || !m.input.plan || m.input.version != 1 {
		t.Fatalf("e: input %+v", m.input)
	}
	m, w = planModel(t, planThread("th_plan0000001", planOf("accepted", 1, "直します")))
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); got != "" {
		t.Errorf("a on an accepted plan wrote %q", got)
	}
	// x on an accepted plan asks first: any key but y leaves it.
	runCmd(m, keyCmd(m, "x"))
	if got := w.got(); got != "" || m.confirm == nil || !strings.Contains(screenOf(m), "受け入れた対応案を捨てます") {
		t.Fatalf("x on an accepted plan wrote %q without asking (%+v)", got, m.confirm)
	}
	runCmd(m, keyCmd(m, "x"))
	if got := w.got(); got != "" || m.confirm != nil {
		t.Errorf("x, x wrote %q (%+v)", got, m.confirm)
	}
	runCmd(m, keyCmd(m, "x"))
	runCmd(m, keyCmd(m, "y"))
	if got := w.got(); got != "discard-accepted-plan user:tui th_plan0000001 v1" {
		t.Errorf("x, y on an accepted plan wrote %q (status %q)", got, m.status)
	}
}

// x on a reply proposal waiting throws it away at once; the next x, which now comes to the
// accepted plan, asks.
func TestPlanSecondXAsks(t *testing.T) {
	t.Parallel()
	m, w := planModel(t, bothThread("waiting", "accepted"))
	runCmd(m, keyCmd(m, "x"))
	if got := w.got(); got != "discard user:tui th_gh00000001" || m.confirm != nil {
		t.Fatalf("x on the reply proposal wrote %q (%+v)", got, m.confirm)
	}
	m.ov.Threads[0].ReplyDraft = nil // (the overview read again)
	m.ovGen++
	runCmd(m, keyCmd(m, "x"))
	if got := w.got(); got != "discard user:tui th_gh00000001" || m.confirm == nil {
		t.Errorf("the second x wrote %q (%+v)", got, m.confirm)
	}
}

// Under an accepted plan: the fixes linked after it, once each, those before it with the
// thread's as they were; and that no agent watches, once the watchers are read and none is.
func TestPlanNotes(t *testing.T) {
	t.Parallel()
	before := readmodel.FixCommit{OID: strings.Repeat("a", 40), Subject: "先の修正", Source: "trailer"}
	after := readmodel.FixCommit{OID: strings.Repeat("b", 40), Source: "trailer"}
	lost := readmodel.FixCommit{OID: strings.Repeat("c", 40), Subject: "消えた修正", Source: "explicit", Lost: true}
	th := planThread("th_plan0000001", planOf("accepted", 2, "直します"))
	th.FixCommits = []readmodel.FixCommit{before, after, lost}
	th.Plan.Fixes = []readmodel.FixCommit{after, lost}
	m, _ := planModel(t, th)
	m.commits = []readmodel.Commit{{OID: after.OID, Subject: "あとの修正"}}
	m.fillFixSubjects()
	m.ovGen++
	lines := func(s string) (n int, at int) {
		at = -1
		for i, l := range strings.Split(screenOf(m), "\n") {
			if strings.Contains(l, s) {
				n, at = n+1, i
			}
		}
		return n, at
	}
	check := func(where string) {
		t.Helper()
		_, plan := lines("◆ 対応案 v2")
		for _, s := range []string{"この案のあとの修正: bbbbbbb あとの修正", "この案のあとの修正: ccccccc 消えた修正 (見つからない)", "修正コミット: aaaaaaa 先の修正"} {
			if n, at := lines(s); n != 1 || at <= plan {
				t.Errorf("%s: %q on %d lines, at %d (the plan at %d):\n%s", where, s, n, at, plan, screenOf(m))
			}
		}
		for _, s := range []string{"bbbbbbb", "ccccccc"} {
			if n, _ := lines(s); n != 1 {
				t.Errorf("%s: %s on %d lines", where, s, n)
			}
		}
	}
	check("the diff")
	if n, _ := lines("agent は見張っていません"); n != 0 {
		t.Error("said unwatched before the watchers were read")
	}
	watchAt(m, readmodel.ChangeWatchers{})
	if n, _ := lines("agent は見張っていません"); n != 0 {
		t.Error("said unwatched with a fix linked after the plan")
	}
	plan := m.ov.Threads[0].Plan
	fixes := plan.Fixes
	plan.Fixes = nil
	m.ovGen++
	if n, _ := lines("agent は見張っていません"); n != 1 {
		t.Errorf("unwatched on %d lines:\n%s", n, screenOf(m))
	}
	m.ov.Threads[0].State, m.ov.Threads[0].Talk.State = "resolved", "resolved"
	m.dview.setOpen(m, th.ID, true)
	if n, _ := lines("agent は見張っていません"); n != 0 {
		t.Error("said unwatched on a resolved thread")
	}
	m.ov.Threads[0].State, m.ov.Threads[0].Talk.State = "open", "open"
	m.ovGen++
	watchAt(m, readmodel.ChangeWatchers{Watchers: []readmodel.Watcher{{Writer: "agent:cli", State: readmodel.WatchStateWatching, Since: time.Now()}}})
	if n, _ := lines("agent は見張っていません"); n != 0 {
		t.Error("said unwatched while an agent watches")
	}
	plan.Fixes = fixes
	m.ovGen++
	m.pushView(&threadView{thread: th.ID})
	m.height = 60
	check("the thread's screen")

	// A plan waiting has no notes.
	m2, _ := planModel(t, planThread("th_plan0000002", planOf("waiting", 1, "案")))
	watchAt(m2, readmodel.ChangeWatchers{})
	if out := screenOf(m2); strings.Contains(out, "見張っていません") {
		t.Errorf("a waiting plan says unwatched:\n%s", out)
	}
}

// With a reply proposal and a plan, a goes to the reply proposal waiting first; tab moves
// a, e and x to the plan and back.
func TestPlanTabSwitches(t *testing.T) {
	t.Parallel()
	th := askGHThread("th_gh00000001", 3, "bob", "", false, "unreplied")
	th.GitHub.CanReply = true
	th.ReplyDraft = &readmodel.ReplyDraft{ID: "r_1", Body: "返します", WrittenBy: "agent:mcp:claude", AuthorKind: "agent",
		Proposal: "waiting", State: "draft", Version: 1, At: time.Now()}
	th.Plan = planOf("waiting", 2, "直します")
	m, w := planModel(t, th)
	out := screenOf(m)
	if !strings.Contains(out, "◆ 対応案 v2") || !strings.Contains(out, "返します") {
		t.Fatalf("both proposals are not drawn:\n%s", out)
	}
	// The mark is on the one a, e and x act on, and tab moves it at once, the rows not made
	// again.
	marked := func(when, want string) {
		t.Helper()
		var got []string
		for _, l := range strings.Split(screenOf(m), "\n") {
			if strings.Contains(l, "(選んでいる)") {
				got = append(got, l)
			}
		}
		if len(got) != 1 || !strings.Contains(got[0], want) || !strings.Contains(got[0], gl().Here+" ") {
			t.Errorf("%s: marked %q, want one with %q", when, got, want)
		}
	}
	marked("at first", "✎")
	built := m.dview.built
	runCmd(m, keyCmd(m, "tab"))
	if !strings.Contains(m.status, "対応案") {
		t.Errorf("tab: status %q", m.status)
	}
	marked("after tab", "◆ 対応案 v2")
	if m.dview.built != built {
		t.Errorf("tab made the rows again")
	}
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); got != "accept-plan user:tui th_gh00000001 v2" {
		t.Errorf("a after tab wrote %q", got)
	}
	runCmd(m, keyCmd(m, "tab"))
	runCmd(m, keyCmd(m, "a"))
	if got := w.got(); !strings.HasSuffix(got, ";accept user:tui th_gh00000001") {
		t.Errorf("a after the second tab wrote %q", got)
	}
	// With one proposal, tab has nothing to switch to.
	m2, w2 := planModel(t, planThread("th_plan0000001", planOf("waiting", 1, "直します")))
	runCmd(m2, keyCmd(m2, "tab"))
	runCmd(m2, keyCmd(m2, "a"))
	if got := w2.got(); got != "accept-plan user:tui th_plan0000001 v1" {
		t.Errorf("one proposal, a after tab wrote %q", got)
	}
}

// The thread's screen shows the versions kept of its proposals folded to a line each,
// before the proposal of now; enter on one opens it and enter again folds it.
func TestPlanVersionsOnTheThreadScreen(t *testing.T) {
	t.Parallel()
	m, c := viewModel(t, nil)
	th := planThread("th_plan0000001", planOf("waiting", 2, "今の文"))
	c.ov.Threads = append(c.ov.Threads, th)
	m.ov.Threads = append(m.ov.Threads, th)
	q, ok := m.opt.Query.(*fakeQuery)
	if !ok {
		t.Fatalf("query %T", m.opt.Query)
	}
	q.versions = map[string][]readmodel.ProposalVersion{th.ID: {{Kind: "plan", Version: 1, Body: "前の文の一行目\n\n前の文の二つ目の段落",
		WrittenBy: "agent:mcp:claude", AuthorKind: "agent", At: time.Now().Add(-time.Hour)}}}
	m.width, m.height = 120, 40
	navPump(m, m.openThread(th.ID))
	out := screenOf(m)
	if !strings.Contains(out, "前の版 対応案 v1") {
		t.Fatalf("no version kept:\n%s", out)
	}
	if strings.Index(out, "前の版 対応案 v1") > strings.Index(out, "◆ 対応案 v2") {
		t.Errorf("the version kept is after the plan of now:\n%s", out)
	}
	tv, _ := m.top().(*threadView)
	flow := m.screenFlow(th)
	for i, it := range flow {
		if it.id == "v:plan:1" {
			tv.sel = i
		}
	}
	if !strings.HasPrefix(flow[tv.sel].id, "v:") {
		t.Fatalf("no version in the flow: %+v", flow)
	}
	keyCmd(m, "enter")
	if !m.verOpen[th.ID+"\x00v:plan:1"] {
		t.Fatalf("enter did not open it (status %q)", m.status)
	}
	if out := screenOf(m); !strings.Contains(out, gl().Unfold+" 前の版 対応案 v1") {
		t.Errorf("opened:\n%s", out)
	}
	keyCmd(m, "enter")
	if m.verOpen[th.ID+"\x00v:plan:1"] {
		t.Errorf("enter again did not fold it")
	}
	// enter elsewhere says how versions open.
	tv.sel = 0
	keyCmd(m, "enter")
	if !strings.Contains(m.status, "前の版") {
		t.Errorf("enter on a comment: %q", m.status)
	}
}

// The agent tab's row of a thread with both proposals names both, and its stage counts the
// plan waiting as the agent's move.
func TestPlanInTheAgentList(t *testing.T) {
	t.Parallel()
	m, c, _ := agentThreadsModel(t)
	for i := range m.ov.Threads {
		if m.ov.Threads[i].ID == "th_plan" {
			m.ov.Threads[i].Plan = planOf("waiting", 2, "対応の文")
		}
	}
	c.drafts = append(c.drafts, readmodel.DraftItem{Thread: "th_plan", Kind: "plan", Body: "対応の文", WrittenBy: "agent:mcp:claude",
		AuthorKind: "agent", Proposal: "waiting", Version: 2})
	m.ovGen++
	restage(m, c)
	navPump(m, m.loadConv())
	var e *agentEntry
	for _, x := range agentEntries(m, false) {
		if x.id == "th_plan" {
			e = &x
		}
	}
	if e == nil {
		t.Fatal("th_plan is not listed")
	}
	if e.stage != stagePlan || !strings.Contains(e.right, "返信案") || !strings.Contains(e.right, "対応案 v2") {
		t.Errorf("th_plan: stage %d, right %q", e.stage, e.right)
	}
	if len(e.props) != 2 || isPlan(e.props[0]) || !isPlan(e.props[1]) {
		t.Errorf("props = %+v", e.props)
	}
}

// The overview and the conversation are two readings: with a plan rewritten between them,
// the agent tab's a acts on the version drawn (which the store refuses as moved), never on
// the one the user has not seen; nor on a plan not drawn yet.
func TestPlanActsOnTheOneDrawn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		drawn *readmodel.Plan
		want  string
	}{
		{planOf("waiting", 1, "前の文"), "accept-plan user:tui th_loc v1"},
		{nil, ""},
	} {
		m, ch, w := agentThreadsModel(t)
		for i := range m.ov.Threads {
			if m.ov.Threads[i].ID == "th_loc" {
				m.ov.Threads[i].Plan = c.drawn
			}
		}
		ch.drafts = append(ch.drafts, readmodel.DraftItem{Thread: "th_loc", Kind: "plan", Body: "書き直した文", WrittenBy: "agent:mcp:claude",
			AuthorKind: "agent", Proposal: "waiting", Version: 2})
		navPump(m, m.loadConv())
		tv, ok := m.top().(*tabsView)
		if !ok {
			t.Fatalf("top %T", m.top())
		}
		tv.agent.sel = "th_loc"
		screenOf(m)
		runCmd(m, tv.agent.key(m, "a"))
		if got := w.got(); got != c.want {
			t.Errorf("drawn %+v: a wrote %q, want %q (status %q)", c.drawn, got, c.want, m.status)
		}
	}
}

// The dashboard's preview of the agent tab: a acts on the plan when no reply proposal waits
// (design-agent.md 4 章), in the version read.
func TestPlanPreviewKeys(t *testing.T) {
	t.Parallel()
	c, wr, _ := peekDash(t, 140, 40, func(ch *fakeChange) {
		ch.ov.Threads[0].Plan = planOf("waiting", 2, "対応の文")
		ch.drafts = []readmodel.DraftItem{{Thread: "th_1", Kind: "plan", Path: "a.go", Line: 3, Body: "対応の文",
			WrittenBy: "agent:mcp:claude", AuthorKind: "agent", Proposal: "waiting", Version: 2}}
	})
	c.dash.tab = tabAgent
	peekPress(c, "k", "j")
	if s := crossScreen(c); !strings.Contains(s, "◆ 対応案 v2") {
		t.Fatalf("the plan is not drawn:\n%s", s)
	}
	peekPress(c, "a")
	if got := wr.got(); got != "accept-plan user:tui th_1 v2" {
		t.Errorf("a: %q", got)
	}
}

// A plan is never sent: the drafts to send leave it out.
func TestPlanNotSendable(t *testing.T) {
	t.Parallel()
	got := sendableDrafts([]readmodel.DraftItem{{Thread: "a", Kind: "thread_reply"}, {Thread: "a", Kind: "plan"}, {Thread: "b", Kind: "line", Memo: true}})
	if len(got) != 1 || got[0].Kind != "thread_reply" {
		t.Errorf("sendable = %+v", got)
	}
}

// In the dashboard's section 4 a thread's reply and its plan are two rows (neither hides
// the other), the plan's named so; a on the plan's row accepts the plan, not the reply.
func TestPlanDashResults(t *testing.T) {
	t.Parallel()
	hv, wr := hereResults(t, 160, 44, "user", func(ch *fakeChange) {
		ch.ov.Threads[0].Plan = planOf("waiting", 2, "対応の文")
		ch.drafts = append(ch.drafts, readmodel.DraftItem{Thread: "th_a", Kind: "plan", Path: "a.go", Line: 42, Body: "対応の文",
			WrittenBy: "agent:mcp:claude", AuthorKind: "agent", Proposal: "waiting", Request: resReqA, Version: 2})
	})
	c := hv.c
	got := strings.Join(rowKinds(c), "|")
	if !strings.Contains(got, "  A th_a waiting") || !strings.Contains(got, "  A pth_a waiting") {
		t.Fatalf("rows = %s\n%s", got, crossScreen(c))
	}
	if s := crossScreen(c); !strings.Contains(s, "対応案") || !strings.Contains(s, "対応の文") {
		t.Errorf("the plan's row:\n%s", s)
	}
	for range 10 {
		rows := c.dashRows()
		if r := rows[c.dash.cursor(rows)]; r.Kind == readmodel.DashResult && r.Result.ID == "pth_a" {
			break
		}
		press2(c, "j")
	}
	press2(c, "a")
	if got := wr.got(); got != "accept-plan user:tui th_a v2" {
		t.Errorf("a on the plan's row wrote %q (status %q)", got, c.status)
	}
	// The preview has no tab to take a pick back with: a row's key leaves none behind.
	rows := c.dashRows()
	if pm := c.peekShown(rows[c.dash.cursor(rows)]); pm == nil || len(pm.propPick) != 0 {
		t.Errorf("the row's key left a pick on the preview's screen")
	}
}
