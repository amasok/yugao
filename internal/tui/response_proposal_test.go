package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The response screen's proposals (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 3 章, 8 章).

const respPropID = "th_prop"

var respPropNow = time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)

// respWrites records what the user's keys do, the moves refused when moved is set (the
// agent rewrote the proposal since it was read).
type respWrites struct {
	convWrites
	moved bool
	gone  error // AcceptPlan's refusal
}

func (w *respWrites) AcceptPlan(ctx context.Context, by actor.Actor, lane review.Lane, th, seen string, v int) (review.ThreadPlan, error) {
	if w.moved {
		return review.ThreadPlan{}, review.ErrProposalMoved
	}
	if w.gone != nil {
		return review.ThreadPlan{}, w.gone
	}
	return w.convWrites.AcceptPlan(ctx, by, lane, th, seen, v)
}

func (w *respWrites) PickSeen(_ context.Context, by actor.Actor, th, seen string, v int, on bool) (review.GHReply, error) {
	if w.moved {
		return review.GHReply{}, review.ErrProposalMoved
	}
	w.rec(fmt.Sprintf("pick %s %s %v v%d %s", by, th, on, v, seen))
	return review.GHReply{}, nil
}

func (w *respWrites) DeleteReply(_ context.Context, by actor.Actor, th, seen string, v int) error {
	if w.moved {
		return review.ErrProposalMoved
	}
	w.rec(fmt.Sprintf("delete %s %s v%d %s", by, th, v, seen))
	return nil
}

func (w *respWrites) DeleteDraft(_ context.Context, by actor.Actor, cm string) (bool, error) {
	w.rec(fmt.Sprintf("delete-draft %s %s", by, cm))
	return false, nil
}

func (w *respWrites) MarkSeen(context.Context, actor.Actor, string) error { return nil }

func respReply(st, body string, v int) *readmodel.ReplyDraft {
	r := &readmodel.ReplyDraft{ID: "rp_1", Body: termsafe.TextOf(body), WrittenBy: "agent:mcp:claude", AuthorKind: "agent", State: "draft",
		Proposal: st, Version: v, At: respPropNow.Add(-time.Minute)}
	if st == "" {
		r.WrittenBy, r.AuthorKind = "user:tui", "user"
	}
	return r
}

func respPlan(st, body string, v int) *readmodel.Plan {
	p := planOf(st, v, body)
	p.At = respPropNow.Add(-2 * time.Minute)
	if p.AcceptedAt != nil {
		at := respPropNow.Add(-time.Minute)
		p.AcceptedAt = &at
	}
	return p
}

// respPropModel is the response screen, w cells wide, of a GitHub thread of the fake
// change with reply draft r and plan p; edit changes the fakes before they are read.
func respPropModel(t *testing.T, w int, r *readmodel.ReplyDraft, p *readmodel.Plan, edit func(*fakeQuery, *fakeChange)) (*Model, *respWrites, *responseView) {
	t.Helper()
	q, c := fakeFixture()
	c.ov.State, c.ov.PRNumber = string(review.StatePublished), 61
	th := askGHThread(respPropID, 3, "octocat", "auto", false, "unreplied")
	th.Comments[0].Body = "ゼロ値を比べる 2 行が分かりにくい"
	th.GitHub.CanReply, th.ReplyDraft, th.Plan = true, r, p
	other := askGHThread("th_other", 4, "octocat", "auto", false, "unreplied")
	other.GitHub.CanReply = true
	c.ov.Threads = []readmodel.Thread{th, other}
	if edit != nil {
		edit(q, c)
	}
	wr := &respWrites{}
	opt := q.options()
	opt.Poll, opt.SyncPoll, opt.Review, opt.Now = -1, -1, wr, func() time.Time { return respPropNow }
	m := New(context.Background(), opt)
	m.width, m.height, m.changeID = w, 60, c.ov.ID
	ov, err := q.Overview(context.Background(), me, c.ov.ID)
	if err != nil {
		t.Fatal(err)
	}
	m.ov = &ov
	m.pushView(m.oview)
	navPump(m, m.loadConv())
	navPump(m, m.openResponse(respPropID))
	rv := viewOf[*responseView](m)
	screenOf(m)
	return m, wr, rv
}

func planVersion(v int, body string) readmodel.ProposalVersion {
	return readmodel.ProposalVersion{Kind: kindPlan, Version: v, Body: termsafe.TextOf(body), WrittenBy: "agent:mcp:claude", AuthorKind: "agent",
		At: respPropNow.Add(-time.Duration(10-v) * time.Minute)}
}

func replyVersion(v int, body string) readmodel.ProposalVersion {
	p := planVersion(v, body)
	p.Kind = kindReply
	return p
}

// toSec moves with tab to section sec.
func toSec(t *testing.T, m *Model, rv *responseView, sec int) {
	t.Helper()
	for range secCount {
		if rv.sec == sec {
			screenOf(m)
			return
		}
		press(m, "tab")
	}
	t.Fatalf("no section %d", sec)
}

func wantOrder(t *testing.T, s string, words ...string) {
	t.Helper()
	at := 0
	for _, w := range words {
		i := strings.Index(s[at:], w)
		if i < 0 {
			t.Fatalf("no %q after the words before it:\n%s", w, s)
		}
		at += i + len(w)
	}
}

// The plan has its own section: on the right over the fix from width 120, between the reply
// and the fix below it; without one the screen has none, and tab skips it.
func TestResponsePlanSection(t *testing.T) {
	t.Parallel()
	versions := func(q *fakeQuery, _ *fakeChange) {
		q.versions = map[string][]readmodel.ProposalVersion{respPropID: {planVersion(1, "前の対応")}}
	}
	reply, plan := respReply("waiting", "切り出しました", 1), respPlan("waiting", "dueLess を足す", 2)
	m, _, _ := respPropModel(t, 80, reply, plan, versions)
	out := screenOf(m)
	wantOrder(t, out, "指摘 (GitHub)", "ゼロ値を", "ローカルのやりとり", "返信の下書き", "◆ 返信案 v1 ・ 受け入れ待ち", "切り出しました",
		"─ 対応案 (GitHub には送りません)", "◆ 対応案 v2 ・ 受け入れ待ち ・ v1 から 2 行", "dueLess を足す", "▸ 前の版 対応案 v1", "前の対応", "修正 この行を変えたコミット")
	if n := strings.Count(out, "dueLess を足す"); n != 1 {
		t.Errorf("the plan is drawn %d times:\n%s", n, out)
	}

	m, _, rv := respPropModel(t, 130, reply, plan, versions)
	out = screenOf(m)
	for _, l := range strings.Split(out, "\n") {
		if a := ansi.Truncate(l, 64, ""); strings.Contains(a, "dueLess を足す") || strings.HasSuffix(a, "…") {
			t.Errorf("the left has the plan, or a heading cut off:\n%s", a)
		}
	}
	first := strings.Split(out, "\n")
	row := func(s string) int {
		return slices.IndexFunc(first, func(l string) bool { return strings.Contains(l, s) })
	}
	if a, b := row("指摘 (GitHub)"), row("対応案 (GitHub には送りません)"); a < 0 || a != b {
		t.Errorf("the plan's section is not beside the review's (%d, %d):\n%s", a, b, out)
	}
	if a, b := row("前の版 対応案 v1"), row("修正 この行を変えたコミット"); a < 0 || b <= a {
		t.Errorf("the fix is not under the plan (%d, %d):\n%s", a, b, out)
	}
	// The sections of the right side scroll it; the left stays.
	toSec(t, m, rv, secPlan)
	press(m, "j")
	if rv.roff != 1 || rv.off != 0 {
		t.Errorf("j on the plan: roff %d, off %d", rv.roff, rv.off)
	}

	m, _, rv = respPropModel(t, 130, reply, nil, nil)
	if out := screenOf(m); strings.Contains(out, "対応案") {
		t.Errorf("a plan's section without a plan:\n%s", out)
	}
	press(m, "tab")
	if rv.sec != secFix {
		t.Errorf("tab from the reply without a plan: section %d", rv.sec)
	}
	press(m, "shift+tab")
	if rv.sec != secReply {
		t.Errorf("shift+tab back: section %d", rv.sec)
	}
}

// a, e and x act on the proposal of the section: the reply's proposal, the plan; D on the
// user's own draft and in the local exchange (openspec review-parity design.md 1・2.1).
func TestResponseKeysOnTheSectionsProposal(t *testing.T) {
	t.Parallel()
	plan := func() *readmodel.Plan { return respPlan("waiting", "対応の文", 2) }
	for _, tc := range []struct {
		name  string
		reply *readmodel.ReplyDraft
		plan  *readmodel.Plan
		sec   int
		keys  []string
		want  string
	}{
		{"a on the reply", respReply("waiting", "返信の文", 3), plan(), secReply, []string{"a"}, "accept user:tui th_prop"},
		{"a on the review", respReply("waiting", "返信の文", 3), plan(), secReview, []string{"a"}, "accept user:tui th_prop"},
		{"a on the plan", respReply("waiting", "返信の文", 3), plan(), secPlan, []string{"a"}, "accept-plan user:tui th_prop v2"},
		{"a without a reply", nil, plan(), secReply, []string{"a"}, ""},
		{"a on the user's draft", respReply("", "私の文", 1), plan(), secReply, []string{"a"}, "pick user:tui th_prop true v1 私の文"},
		{"a on the reply accepted", respReply("accepted", "返信の文", 3), nil, secReply, []string{"a"}, "pick user:tui th_prop true v3 返信の文"},
		{"x y on the reply", respReply("waiting", "返信の文", 3), plan(), secReply, []string{"x", "y"}, "discard user:tui th_prop"},
		{"x n on the reply", respReply("waiting", "返信の文", 3), plan(), secReply, []string{"x", "n"}, ""},
		{"x y on the plan", respReply("waiting", "返信の文", 3), plan(), secPlan, []string{"x", "y"}, "discard-plan user:tui th_prop v2"},
		{"x n on the plan", respReply("waiting", "返信の文", 3), plan(), secPlan, []string{"x", "n"}, ""},
		{"x y on the plan accepted", nil, respPlan("accepted", "対応の文", 2), secPlan, []string{"x", "y"}, "discard-accepted-plan user:tui th_prop v2"},
		{"x n on the plan accepted", nil, respPlan("accepted", "対応の文", 2), secPlan, []string{"x", "n"}, ""},
		{"D y on the reply accepted", respReply("accepted", "返信の文", 3), plan(), secReply, []string{"D", "y"}, "delete user:tui th_prop v3 返信の文"},
		{"D y on the user's draft", respReply("", "私の文", 1), plan(), secReply, []string{"D", "y"}, "delete user:tui th_prop v1 私の文"},
		{"D y on the local exchange", respReply("waiting", "返信の文", 3), plan(), secLocal, []string{"D", "y"}, "delete-draft user:tui cm_mine"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, w, rv := respPropModel(t, 130, tc.reply, tc.plan, func(_ *fakeQuery, c *fakeChange) {
				d := fakeComment("cm_mine", me, "ローカルの下書き")
				d.Draft = true
				c.ov.Threads[0].Comments = append(c.ov.Threads[0].Comments, d)
			})
			toSec(t, m, rv, tc.sec)
			for _, k := range tc.keys {
				navPump(m, keyCmd(m, k))
			}
			if got := w.got(); got != tc.want {
				t.Errorf("wrote %q, want %q", got, tc.want)
			}
		})
	}
	// e opens the text of the section's proposal, and saves it as the version read.
	for _, tc := range []struct {
		sec           int
		initial, want string
	}{
		{secReply, "返信の文", "edit user:tui th_prop 直した"},
		{secPlan, "対応の文", "edit-plan user:tui th_prop v2 直した"},
		{secLocal, "ローカルの下書き", ""},
	} {
		m, w, rv := respPropModel(t, 130, respReply("waiting", "返信の文", 3), plan(), func(_ *fakeQuery, c *fakeChange) {
			d := fakeComment("cm_mine", me, "ローカルの下書き")
			d.Draft = true
			c.ov.Threads[0].Comments = append(c.ov.Threads[0].Comments, d)
		})
		toSec(t, m, rv, tc.sec)
		press(m, "e")
		if m.input == nil || m.input.initial != tc.initial {
			t.Fatalf("section %d: e opened %+v, want %q", tc.sec, m.input, tc.initial)
		}
		if tc.want == "" {
			continue
		}
		m.input.ta.SetValue("直した")
		navPump(m, keyCmd(m, "ctrl+s"))
		if got := w.got(); got != tc.want {
			t.Errorf("section %d: saved %q, want %q", tc.sec, got, tc.want)
		}
	}
}

// A plan the agent rewrote since the screen was read is not accepted: it is told so and read
// again. One gone since leaves the reply alone.
func TestResponsePlanMoved(t *testing.T) {
	t.Parallel()
	var fc *fakeChange
	m, w, rv := respPropModel(t, 130, respReply("waiting", "返信の文", 1), respPlan("waiting", "二つ目", 2), func(_ *fakeQuery, c *fakeChange) { fc = c })
	w.moved = true
	toSec(t, m, rv, secPlan)
	fc.ov.Threads[0].Plan = respPlan("waiting", "三つ目の案", 3)
	navPump(m, keyCmd(m, "a"))
	if got := w.got(); got != "" {
		t.Errorf("wrote %q", got)
	}
	if out := screenOf(m); !strings.Contains(out, "案が書き直されました") || !strings.Contains(out, "対応案 v3") {
		t.Errorf("not told, or not read again:\n%s", out)
	}
	w.moved = false
	fc.ov.Threads[0].Plan = nil
	for _, k := range []string{"a", "e", "x", "D"} {
		m.ov.Threads[0].Plan, rv.sec = nil, secPlan
		navPump(m, keyCmd(m, k))
		if got := w.got(); got != "" || m.input != nil || m.confirm != nil {
			t.Errorf("%s on a plan gone: wrote %q, input %v, confirm %v", k, got, m.input != nil, m.confirm != nil)
		}
		if out := screenOf(m); !strings.Contains(out, "対応案はもうありません") || rv.sec != secReply {
			t.Errorf("%s on a plan gone: section %d\n%s", k, rv.sec, out)
		}
	}
}

// D deletes the draft on show when it was asked (#274): the one read again meanwhile is not
// what the user said yes to, and one refused is told so and read again.
func TestResponseDeleteAsAsked(t *testing.T) {
	t.Parallel()
	var fc *fakeChange
	m, w, rv := respPropModel(t, 130, respReply("", "私の文", 1), nil, func(_ *fakeQuery, c *fakeChange) { fc = c })
	toSec(t, m, rv, secReply)
	navPump(m, keyCmd(m, "D"))
	m.ov.Threads[0].ReplyDraft = respReply("", "ほかの画面で直した文", 1)
	navPump(m, keyCmd(m, "y"))
	if got := w.got(); got != "delete user:tui th_prop v1 私の文" {
		t.Errorf("deleted %q", got)
	}
	w.moved = true
	fc.ov.Threads[0].ReplyDraft = respReply("", "読み直した文", 1)
	navPump(m, keyCmd(m, "D"))
	navPump(m, keyCmd(m, "y"))
	if out := screenOf(m); !strings.Contains(out, "案が書き直されました") || !strings.Contains(out, "読み直した文") {
		t.Errorf("not told, or not read again:\n%s", out)
	}
}

// A plan decided or thrown away elsewhere since it was read is read again too.
func TestResponsePlanDecidedElsewhere(t *testing.T) {
	t.Parallel()
	for _, gone := range []error{review.ErrNotProposal, review.ErrPlanDecided, review.ErrNoPlan} {
		var fc *fakeChange
		m, w, rv := respPropModel(t, 130, nil, respPlan("waiting", "案", 1), func(_ *fakeQuery, c *fakeChange) { fc = c })
		w.gone = gone
		toSec(t, m, rv, secPlan)
		fc.ov.Threads[0].Plan = respPlan("accepted", "ほかの画面で直した案", 1)
		navPump(m, keyCmd(m, "a"))
		if out := screenOf(m); !strings.Contains(out, "ほかの画面で直した案") {
			t.Errorf("%v: not read again:\n%s", gone, out)
		}
	}
}

// failingDiffs fails the first readings of a versions' diff.
type failingDiffs struct {
	*fakeQuery
	fails int
}

func (q *failingDiffs) VersionDiff(ctx context.Context, viewer actor.Actor, ref string, kind review.ProposalKind, version int) (readmodel.VersionDiff, error) {
	if q.fails > 0 {
		q.fails--
		return readmodel.VersionDiff{}, fmt.Errorf("database is locked")
	}
	return q.fakeQuery.VersionDiff(ctx, viewer, ref, kind, version)
}

// A diff whose reading failed is read again by the next V that shows it.
func TestResponseVersionDiffReadAgain(t *testing.T) {
	t.Parallel()
	var fq *fakeQuery
	m, _, rv := respPropModel(t, 130, nil, respPlan("waiting", "二", 2), func(q *fakeQuery, _ *fakeChange) {
		fq = q
		q.versions = map[string][]readmodel.ProposalVersion{respPropID: {planVersion(1, "一")}}
	})
	m.opt.Query, rv.diffs = &failingDiffs{fakeQuery: fq, fails: 1}, nil
	toSec(t, m, rv, secPlan)
	navPump(m, keyCmd(m, "V"))
	if out := screenOf(m); !strings.Contains(out, "database is locked") {
		t.Fatalf("the failure is not told:\n%s", out)
	}
	navPump(m, keyCmd(m, "V")) // closed
	navPump(m, keyCmd(m, "V"))
	if out := screenOf(m); strings.Contains(out, "database is locked") || !strings.Contains(out, "− 一") {
		t.Errorf("not read again:\n%s", out)
	}
}

// V shows what changed since the version before, each press one version back, then closes
// (3.5); with no version before it says so.
func TestResponseVersionDiff(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 130} {
		m, _, rv := respPropModel(t, w, respReply("waiting", "返信の新しい文", 2), respPlan("waiting", "同じ行\n三つ目", 3), func(q *fakeQuery, _ *fakeChange) {
			q.versions = map[string][]readmodel.ProposalVersion{respPropID: {
				replyVersion(1, "返信の古い文"), planVersion(1, "同じ行\n一つ目"), planVersion(2, "同じ行\n二つ目\n消えた行")}}
		})
		v := func() string {
			t.Helper()
			navPump(m, keyCmd(m, "V"))
			return screenOf(m)
		}
		wantOrder(t, v(), "返信案 v2 と v1 の差 ─ 2 行", "− 返信の古い文", "+ 返信の新しい文")
		toSec(t, m, rv, secPlan)
		out := v()
		wantOrder(t, out, "対応案 v3 と v2 の差 ─ 3 行", "同じ行", "− 二つ目", "− 消えた行", "+ 三つ目")
		if strings.Contains(out, "返信案 v2 と v1 の差") {
			t.Errorf("two diffs at once:\n%s", out)
		}
		wantOrder(t, v(), "対応案 v2 と v1 の差 ─ 3 行", "− 一つ目", "+ 二つ目")
		if out := v(); strings.Contains(out, "の差 ─") {
			t.Errorf("not closed after the oldest:\n%s", out)
		}
		wantOrder(t, v(), "対応案 v3 と v2 の差")
		toSec(t, m, rv, secLocal)
		if v(); !strings.Contains(m.status, "tab で移る") {
			t.Errorf("V in the local exchange: %q", m.status)
		}
	}
	m, _, rv := respPropModel(t, 130, nil, respPlan("waiting", "一つだけ", 1), nil)
	toSec(t, m, rv, secPlan)
	navPump(m, keyCmd(m, "V"))
	if out := screenOf(m); strings.Contains(out, "の差 ─") || !strings.Contains(out, "前の版はありません") || strings.Contains(out, "から 0 行") {
		t.Errorf("V on the only version:\n%s", out)
	}
	// Too big: said, and neither drawn nor counted.
	m, _, rv = respPropModel(t, 130, nil, respPlan("waiting", strings.Repeat("a\n", 8<<10), 2), func(q *fakeQuery, _ *fakeChange) {
		q.versions = map[string][]readmodel.ProposalVersion{respPropID: {planVersion(1, "短い")}}
	})
	toSec(t, m, rv, secPlan)
	navPump(m, keyCmd(m, "V"))
	if out := screenOf(m); !strings.Contains(out, "差が大きすぎます") {
		t.Errorf("a diff too big is not told:\n%s", out)
	}
}

// V scrolls to the diff on the side it is drawn on, on a screen too low for it.
func TestResponseVersionDiffScroll(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 130} {
		m, _, rv := respPropModel(t, w, nil, respPlan("waiting", strings.Repeat("長い案\n\n", 30)+"終わり", 2), func(q *fakeQuery, _ *fakeChange) {
			q.versions = map[string][]readmodel.ProposalVersion{respPropID: {planVersion(1, strings.Repeat("長い案\n\n", 30)+"はじめの終わり")}}
		})
		m.height = 24
		toSec(t, m, rv, secPlan)
		navPump(m, keyCmd(m, "V"))
		if out := screenOf(m); !strings.Contains(out, "対応案 v2 と v1 の差") {
			t.Errorf("width %d: the diff is off the screen:\n%s", w, out)
		}
	}
}

// enter in the plan's section opens the versions kept, the latest first, then folds them;
// without any it goes to the diff as in the other sections.
func TestResponsePlanVersionsOpen(t *testing.T) {
	t.Parallel()
	m, _, rv := respPropModel(t, 130, nil, respPlan("waiting", "三つ目", 3), func(q *fakeQuery, _ *fakeChange) {
		q.versions = map[string][]readmodel.ProposalVersion{respPropID: {replyVersion(1, "返信の前の文"), planVersion(1, "一つ目"), planVersion(2, "二つ目")}}
	})
	toSec(t, m, rv, secPlan)
	out := screenOf(m)
	wantOrder(t, out, "▸ 前の版 対応案 v2", "▸ 前の版 対応案 v1")
	if strings.Contains(out, "返信の前の文") {
		t.Errorf("the reply's version under the plan:\n%s", out)
	}
	press(m, "enter")
	wantOrder(t, screenOf(m), "▾ 前の版 対応案 v2", "二つ目", "▸ 前の版 対応案 v1")
	press(m, "enter")
	wantOrder(t, screenOf(m), "▾ 前の版 対応案 v2", "▾ 前の版 対応案 v1", "一つ目")
	press(m, "enter")
	wantOrder(t, screenOf(m), "▸ 前の版 対応案 v2", "▸ 前の版 対応案 v1")
	toSec(t, m, rv, secReply)
	press(m, "enter")
	// (this model has no review screen under it to go to: it is told so)
	if m.status != tComNoLineDiff.In(m.lang) || len(m.verOpen) != 0 {
		t.Errorf("enter on the reply: %q, versions open %v", m.status, m.verOpen)
	}
}

// The heading tells that the user's word waits for the agent and for how long; the agent's
// answer, or its proposal, ends it (3.6).
func TestResponseAwaitingAgent(t *testing.T) {
	t.Parallel()
	say := func(by, kind string, ago time.Duration) readmodel.Message {
		return readmodel.Message{ID: "msg_" + by + ago.String(), Author: termsafe.TextOf(by), AuthorKind: kind, Kind: "say", Body: "文", Thread: respPropID, CreatedAt: respPropNow.Add(-ago)}
	}
	for _, w := range []int{80, 130} {
		for _, tc := range []struct {
			name string
			msgs []readmodel.Message
			want bool
		}{
			{"nothing said", nil, false},
			{"asked", []readmodel.Message{say("user:tui", "user", 20*time.Second)}, true},
			{"answered", []readmodel.Message{say("user:tui", "user", 20*time.Second), say("agent:mcp:claude", "agent", 5*time.Second)}, false},
		} {
			m, _, rv := respPropModel(t, w, nil, nil, func(_ *fakeQuery, c *fakeChange) { c.msgs = tc.msgs })
			if got := strings.Contains(ansi.Strip(rv.title(m)), "… agent の返事待ち 20 秒"); got != tc.want {
				t.Errorf("width %d, %s: title %q", w, tc.name, rv.title(m))
			}
			if cellWidth(rv.title(m)) >= w {
				t.Errorf("width %d, %s: the title is %d cells", w, tc.name, cellWidth(rv.title(m)))
			}
			m.opt.Now = func() time.Time { return respPropNow.Add(3 * time.Second) }
			if tc.want && !strings.Contains(rv.title(m), "返事待ち 23 秒") {
				t.Errorf("the seconds do not go on: %q", rv.title(m))
			}
		}
	}
}

// The overview's list of GitHub's threads tells of the plan and of what the agent does
// (4.3), the plan's mark alone when there is no room.
func TestOverviewGitHubThreadMarks(t *testing.T) {
	t.Parallel()
	base := func() readmodel.Thread {
		th := askGHThread(respPropID, 3, "octocat", "auto", false, "unreplied")
		th.NeedsAgent = true
		return th
	}
	row := func(th readmodel.Thread, w int) string { return ansi.Strip(ghThreadLine(i18n.Ja, th, w)) }
	none := row(base(), 160)
	for _, no := range []string{"対応案", "返事待ち", "対応中", "◆"} {
		if strings.Contains(none, no) {
			t.Errorf("%q on a thread with none: %s", no, none)
		}
	}
	th := base()
	th.Plan = respPlan("waiting", "案", 1)
	if s := row(th, 160); !strings.Contains(s, "未対応 ・ ◆ 対応案") {
		t.Errorf("a plan waiting: %s", s)
	}
	th.ReplyDraft = respReply("waiting", "返信", 1)
	th.AskedAt = respPropNow
	// No room: the marks alone, and the state and the mark of a new comment are not cut off.
	th.GitHub.Awaiting = true
	for _, w := range []int{80, 100, 120} {
		for _, isNew := range []bool{false, true} {
			th.Comments[0].New = isNew
			s := row(th, w)
			if cellWidth(s) > w || !strings.Contains(s, "◆ … ・ ◆ 返信の下書き ・ 返事がまだ") && !strings.Contains(s, "◆ ・ ◆ 返信の下書き") ||
				!strings.Contains(s, "返事がまだ") || strings.HasSuffix(s, "  新") != isNew {
				t.Errorf("no room in %d (%d cells), new %v: %s", w, cellWidth(s), isNew, s)
			}
		}
	}
	// Even with more words than the row has.
	full := th
	full.ReplyDraft = respReply("waiting", "返信", 1)
	full.ReplyDraft.Picked = true
	gh := *th.GitHub
	gh.NewPush, gh.Outdated, gh.ResolveOnSend = true, true, true
	full.GitHub, full.FixCommits = &gh, make([]readmodel.FixCommit, 2)
	for w := 60; w <= 160; w++ {
		if s := row(full, w); cellWidth(s) > w || !strings.HasSuffix(s, "  新") || !strings.Contains(s, "◆") {
			t.Errorf("all the words in %d (%d cells): %s", w, cellWidth(s), s)
		}
	}
	th = base()
	th.Plan, th.AskedAt, th.Comments[0].New = respPlan("accepted", "案", 1), respPropNow, true
	if s := row(th, 80); !strings.Contains(s, "✓ …") && !strings.Contains(s, "✓ ・") || !strings.HasSuffix(s, "  新") {
		t.Errorf("accepted, no room: %s", s)
	}
	th = base()
	th.Plan = respPlan("accepted", "案", 1)
	if s := row(th, 160); !strings.Contains(s, "✓ 対応案") || strings.Contains(s, "◆") {
		t.Errorf("a plan accepted: %s", s)
	}
	th = base()
	th.AskedAt = respPropNow
	if s := row(th, 160); !strings.Contains(s, "… agent の返事待ち") {
		t.Errorf("asked: %s", s)
	}
	th.AgentWorking = true
	if s := row(th, 160); !strings.Contains(s, "… agent が対応中") || strings.Contains(s, "返事待ち") {
		t.Errorf("taken: %s", s)
	}
}

// The keys' line changes with the section (3.4), at most six items in 78 cells.
func TestResponseFooter(t *testing.T) {
	t.Parallel()
	m, _, rv := respPropModel(t, 80, respReply("waiting", "返信", 1), respPlan("waiting", "案", 2), func(q *fakeQuery, _ *fakeChange) {
		q.versions = map[string][]readmodel.ProposalVersion{respPropID: {planVersion(1, "前")}}
	})
	for sec, want := range map[int]string{
		secReply:  "a 受け入れる  e 直す  x 捨てる  i 質問  d 差分へ",
		secReview: "a 受け入れる  e 直す  x 捨てる  i 質問  d 差分へ",
		secPlan:   "a 受け入れる  e 直す  x 捨てる  i 質問  V 前の版との差",
	} {
		rv.sec = sec
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			m.lang = l
			got := rv.keys(m)
			if l == i18n.Ja && got != want {
				t.Errorf("section %d: %q, want %q", sec, got, want)
			}
			if cellWidth(got) > 70 {
				t.Errorf("section %d: %d cells: %q", sec, cellWidth(got), got)
			}
		}
	}
}

// The fake's diff of versions is app's: the same versions, the same numbers and lines.
func TestFakeVersionDiffMatchesApp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixture(t)
	th, _, err := f.tui.Review.StartThread(ctx, me, app.CommentInput{Change: f.change, Path: "a.go", Line: 3, Body: "どう直す?"})
	if err != nil {
		t.Fatal(err)
	}
	bodies := []string{"一\n二", "一\n三", "零\n一\n三"}
	for _, b := range bodies {
		if _, err := f.other.Review.DraftReplyFor(ctx, agent, string(th.ID), "", b, ""); err != nil {
			t.Fatal(err)
		}
	}
	q, c := fakeFixture()
	c.ov.Threads = []readmodel.Thread{planThread(string(th.ID), respPlan("waiting", bodies[2], 3))}
	q.versions = map[string][]readmodel.ProposalVersion{string(th.ID): {planVersion(1, bodies[0]), planVersion(2, bodies[1])}}
	for v := 0; v <= 4; v++ {
		want, werr := f.tui.Query.VersionDiff(ctx, me, string(th.ID), review.ProposalPlan, v)
		got, gerr := q.VersionDiff(ctx, me, string(th.ID), review.ProposalPlan, v)
		if fmt.Sprint(want) != fmt.Sprint(got) || (werr == nil) != (gerr == nil) {
			t.Errorf("v%d: the fake's %+v %v, app's %+v %v", v, got, gerr, want, werr)
		}
	}
}
