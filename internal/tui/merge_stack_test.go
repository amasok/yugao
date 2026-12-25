package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screen to merge the layers of a GitHub stack (openspec/changes/archive/2026-12-25-stacked-prs
// design-tui.md 9 章, tasks.md 8a.6), and waiting for GitHub after y.

// stackPV is the design's example: #364 and #366 go in, #368 stays.
func stackPV(id string) readmodel.MergePreview {
	pv := mergePreview(id)
	pv.Repo, pv.Number, pv.Head, pv.HeadOID = "tasknote", 366, "feat/due-sort", strings.Repeat("b", 40)
	pv.Methods = []string{outbox.MethodMerge, outbox.MethodSquash, outbox.MethodRebase}
	pv.Stack = &readmodel.MergeStack{Number: 900, Merging: 2, Max: 3, Layers: []readmodel.MergeStackLayer{
		{Number: 364, ChangeID: "chg_364", Title: "タスクに期限を足す", Head: "feat/due-type", HeadOID: strings.Repeat("a", 40),
			ReviewDecision: "APPROVED", ChecksState: "SUCCESS", Threads: 3},
		{Number: 366, ChangeID: id, Title: "期限のないタスクを最後に並べる", Head: "feat/due-sort", HeadOID: strings.Repeat("b", 40),
			ReviewDecision: "APPROVED", ChecksState: "SUCCESS", Threads: 2, Open: 1, Warnings: []termsafe.Text{"依頼したレビューが残っています"}},
		{Number: 368, ChangeID: "chg_368", Title: "一覧に期限の列を出す", Head: "feat/due-list", HeadOID: strings.Repeat("c", 40),
			ReviewDecision: "REVIEW_REQUIRED", ChecksState: "SUCCESS"},
	}}
	return pv
}

// stackPlan is what may be cleaned up of stackPV's three layers: a worktree, a branch here
// and one on GitHub each, and the base.
func stackPlan() *readmodel.CleanupPlan {
	p := &readmodel.CleanupPlan{In: 2}
	for _, step := range []review.CleanupStep{review.CleanupWorktree, review.CleanupBranch, review.CleanupGHBranch, review.CleanupFix} {
		for i, name := range []string{"due-type", "due-sort", "due-list"} {
			it := readmodel.CleanupItem{Step: step, Layer: i + 1, Number: 364 + 2*i, Branch: "feat/" + name, Shown: termsafe.Text("feat/" + name), Can: true, On: true}
			switch step {
			case review.CleanupWorktree:
				it.Path, it.Shown = "/home/me/src/tasknote/.worktrees/feat-"+name, termsafe.Text("~/src/tasknote/.worktrees/feat-"+name)
			case review.CleanupFix:
				it = readmodel.CleanupItem{Step: step, Layer: i + 1, Number: 364 + 2*i, None: true}
			}
			p.Items = append(p.Items, it)
		}
		if step == review.CleanupGHBranch {
			p.Items = append(p.Items, readmodel.CleanupItem{Step: review.CleanupBase, Branch: "main", Path: "/home/me/src/tasknote", Shown: "~/src/tasknote", Can: true, On: true})
		}
	}
	return p
}

// stackText are the lines of ms's screen of a stack.
func stackText(ms *mergeView, l i18n.Lang, w int) []string {
	ls, _ := ms.stackLines(l, w)
	return ls
}

// stackRec is a publisher whose merge is of a stack: what it approved, and what its sends
// and its waiting say next.
type stackRec struct {
	mergeRec
	edit    func(*readmodel.MergePreview)
	sends   []readmodel.SendResult
	follows []readmodel.SendResult
	ferr    error
	refuse  error // of the approval
	sent    int
	waited  int
}

func (p *stackRec) PrepareMerge(_ context.Context, _ actor.Actor, id string) (readmodel.MergePreview, error) {
	pv := stackPV(id)
	if p.edit != nil {
		p.edit(&pv)
	}
	return pv, nil
}

func (p *stackRec) ApproveMerge(ctx context.Context, by actor.Actor, pv readmodel.MergePreview) ([]outbox.Op, error) {
	if p.refuse != nil {
		return nil, p.refuse
	}
	return p.mergeRec.ApproveMerge(ctx, by, pv)
}

func next(rs *[]readmodel.SendResult) (r readmodel.SendResult) {
	if len(*rs) > 0 {
		r, *rs = (*rs)[0], (*rs)[1:]
	}
	return r
}

func (p *stackRec) Send(context.Context) (readmodel.SendResult, error) {
	p.sent++
	return next(&p.sends), nil
}

func (p *stackRec) FollowMerges(context.Context) (readmodel.SendResult, error) {
	p.waited++
	return next(&p.follows), p.ferr
}

// stackMergeModel is the screen to merge a stack open, w cells wide.
func stackMergeModel(t *testing.T, w int, rec *stackRec) *Model {
	t.Helper()
	m, _, _ := lateModel(t)
	m.opt.Publish, m.opt.Cleanup, m.opt.Sync, m.opt.Poll = rec, &fakeCleaner{plan: stackPlan()}, &syncRec{}, -1
	m.width, m.height = w, 45
	hand(m, msgsOf(m.prepareMerge()))
	if !onTop[*mergeView](m) {
		t.Fatalf("not opened: %T %q", m.top(), m.status)
	}
	return m
}

func hasAllOf(t *testing.T, s string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(s, w) {
			t.Errorf("no %q:\n%s", w, s)
		}
	}
}

func hasNoneOf(t *testing.T, s string, not ...string) {
	t.Helper()
	for _, w := range not {
		if strings.Contains(s, w) {
			t.Errorf("%q is there:\n%s", w, s)
		}
	}
}

// unbroken is s with its lines joined and the frame taken out, for sentences broken in two.
func unbroken(s string) string {
	var b strings.Builder
	for _, l := range strings.Split(s, "\n") {
		b.WriteString(strings.Trim(l, " │"))
	}
	return b.String()
}

func TestMergeStackScreen(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80} {
		m := stackMergeModel(t, w, &stackRec{})
		s := screenOf(m)
		t.Logf("%d cells:\n%s", w, s)
		noLinePast(t, s, w)
		hasAllOf(t, s, "merge ─ tasknote #364 と #366 を下から順に", "→ main", "入れる段 ─ K 1 段増やす ・ J 1 段減らす",
			"▌ #366", "▌ #364", "2 番目", "1 番目", "残す", "✓ 承認 CI ✓", "@me として merge する",
			"#366 bbbbbbb", "#364 aaaaaaa", "(●) squash", "残る段", "#368 一覧に期限の列を出す", "開いたまま残ります",
			"y 承認して 2 枚 merge  J/K 入れる段  1-3 方法  space 片付け  ",
			"merge したあとの片付け ─ space 入れる/外す", "[✓] worktree を消す (2)", "feat-due-type ・ feat-due-sort",
			"[✓] ローカルのブランチを消す (2)", "feat/due-type ・ feat/due-sort", "[✓] GitHub のブランチを消す (2)", "同じ 2 つ", "[✓] main を早送りする")
		hasNoneOf(t, s, "▌ #368", "feat-due-list", "残します")
		one := unbroken(s)
		hasAllOf(t, s, "~/src/tasknote (きれい)")
		for _, line := range strings.Split(s, "\n") {
			if strings.HasSuffix(strings.TrimRight(line, " │"), "・") {
				t.Errorf("a mark without its words: %q", line)
			}
		}
		if w == 80 {
			hasAllOf(t, one, "片付けは、2 枚とも merge できてから行います", "片付けに失敗しても merge は戻しません", "feat/due-sort は #368 の base なので")
		}
		if w == 80 {
			hasAllOf(t, one, "PR ごとに 1 コミット。2 枚とも入るか、1 枚も入らないか", "GitHub が main の上に積み直し、base を main に変えます",
				"手元の feat/due-list は古くなります", "⚠ #366: 依頼したレビューが残っています", "ローカルのやりとり 5 件は、あとからも読めます (未解決 1 件)")
		}
		// From the top down, the trunk last.
		at := func(x string) int { return strings.Index(s, x) }
		if !(at("一覧に期限の列") < at("▌ #366") && at("▌ #366") < at("▌ #364")) {
			t.Errorf("not from the top down:\n%s", s)
		}
		m.lang = i18n.En
		en := screenOf(m)
		noLinePast(t, en, w)
		hasAllOf(t, en, "#364, then #366", "layers to merge", "layers that stay", "approve and merge 2")
	}
}

// Four layers and more are said by the first and the last; one alone has no "all or none".
func TestMergeStackTitles(t *testing.T) {
	t.Parallel()
	pv := stackPV("chg_x")
	ms := &mergeView{pv: pv}
	m := &Model{width: 120}
	for n, want := range map[int]string{1: "tasknote #364  → main", 2: "tasknote #364 と #366 を下から順に", 3: "tasknote #364 から #368 までの 3 枚を下から順に"} {
		ms.pv.Stack.Merging = n
		if got := ansi.Strip(ms.title(m)); !strings.Contains(got, want) || strings.Contains(got, "承認し直す") {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
		all := ansi.Strip(strings.Join(stackText(ms, i18n.Ja, 80), "\n"))
		if strings.Contains(all, "1 枚も入らないか") != (n > 1) {
			t.Errorf("%d layers:\n%s", n, all)
		}
		if strings.Contains(all, "ありません (全部入ります)") != (n == 3) {
			t.Errorf("%d layers:\n%s", n, all)
		}
	}
	ms.pv.Stack.Merging = 1
	ms.pv.Stack.Layers[1].Reapprove = true
	if got := ansi.Strip(ms.title(m)); strings.Contains(got, "承認し直す") {
		t.Errorf("a layer that stays makes it an approval again: %q", got)
	}
	ms.pv.Stack.Merging = 2
	if got := ansi.Strip(ms.title(m)); !strings.Contains(got, "承認し直す") {
		t.Errorf("not said to be again: %q", got)
	}
}

// What is not green is said as it is, and a layer that cannot go in says why.
func TestMergeStackNotReady(t *testing.T) {
	t.Parallel()
	rec := &stackRec{edit: func(pv *readmodel.MergePreview) {
		pv.Stack.Max = 2
		pv.Stack.Layers[2].Why = "CI が失敗しています"
		pv.Stack.Layers[0].ChecksState, pv.Stack.Layers[0].FailedChecks = "FAILURE", []termsafe.Text{"lint"}
	}}
	m := stackMergeModel(t, 120, rec)
	hasAllOf(t, screenOf(m), "CI が失敗しています", "✗ 失敗")
	m.Update(keyMsg("K"))
	if v := viewOf[*mergeView](m); v.pv.Stack.Merging != 2 || m.status != "#368 は入れられません: CI が失敗しています" {
		t.Errorf("%d go in, %q", v.pv.Stack.Merging, m.status)
	}
}

// J and K choose how many go in, from the bottom, reading nothing again; y approves those.
func TestMergeStackChooseLayers(t *testing.T) {
	t.Parallel()
	rec := &stackRec{}
	m := stackMergeModel(t, 120, rec)
	step := func(key string, want int, status string) {
		t.Helper()
		m.status = ""
		_, cmd := m.Update(keyMsg(key))
		if got := viewOf[*mergeView](m).pv.Stack.Merging; got != want || m.status != status || len(msgsOf(cmd)) != 0 {
			t.Errorf("%s: %d go in, %q; want %d, %q", key, got, m.status, want, status)
		}
	}
	step("K", 3, "")
	hasAllOf(t, screenOf(m), "▌ #368", "y 承認して 3 枚 merge", "3 枚とも入るか")
	step("K", 3, "上の段はありません")
	step("J", 2, "")
	step("J", 1, "")
	hasAllOf(t, screenOf(m), "どれも開いたまま残ります", "y 承認して 1 枚 merge")
	hasNoneOf(t, screenOf(m), "▌ #366")
	step("J", 1, "いちばん下の 1 枚より少なくはできません")
	step("3", 1, "")
	yes(m)
	if len(rec.approved) != 1 || rec.approved[0].Stack.Merging != 1 || rec.approved[0].Method != outbox.MethodRebase ||
		rec.approved[0].Cleanup == nil || rec.approved[0].Cleanup.In != 1 {
		t.Fatalf("approved %+v", rec.approved)
	}
}

// Of a merge of one pull request J and K change nothing, and say what they are for.
func TestMergeStackKeysOfOne(t *testing.T) {
	t.Parallel()
	m, _, _ := lateModel(t)
	hand(m, msgsOf(m.prepareMerge()))
	m.Update(keyMsg("K"))
	if !onTop[*mergeView](m) || !strings.Contains(m.status, "GitHub の stack") {
		t.Errorf("top %T, %q", m.top(), m.status)
	}
}

// J and K are held with y for the second after the screen was opened from outside.
func TestMergeStackKeysHeld(t *testing.T) {
	t.Parallel()
	m := stackMergeModel(t, 120, &stackRec{})
	m.holdY(m.top())
	m.Update(keyMsg("J"))
	if viewOf[*mergeView](m).pv.Stack.Merging != 2 || m.status != tConfirmWait.In(i18n.Ja) {
		t.Errorf("J was taken: %q", m.status)
	}
}

// settle hands m what its commands give, till there is nothing left.
func (p *stackRec) settle(m *Model, cmd tea.Cmd) {
	for msgs := msgsOf(cmd); len(msgs) > 0; {
		var more []tea.Msg
		for _, msg := range msgs {
			_, c := m.Update(msg)
			more = append(more, msgsOf(c)...)
		}
		msgs = more
	}
}

var (
	atIt   = readmodel.SendResult{Waiting: []string{"chg_364", "chg_x"}}
	bothIn = readmodel.SendResult{Merged: []string{"chg_364", "chg_x"}, Made: []readmodel.MergeMade{{ChangeID: "chg_364", Number: 364}, {ChangeID: "chg_x", Number: 366}}}
)

// After y the screen stays and says GitHub is at it: nothing is approved again and the
// layers no longer change; once merged it closes, and what went in is said by number.
func TestMergeStackWaits(t *testing.T) {
	t.Parallel()
	rec := &stackRec{sends: []readmodel.SendResult{atIt}}
	m := stackMergeModel(t, 120, rec)
	_, cmd := m.Update(keyMsg("y"))
	hand(m, msgsOf(cmd)) // approved; its send is not run yet
	s := screenOf(m)
	hasAllOf(t, s, "GitHub が merge しています…", "esc で閉じても、結果は裏で見続けます")
	hasNoneOf(t, s, "y 承認して")
	for _, k := range []string{"y", "J", "K", "1", "space"} {
		m.Update(keyMsg(k))
	}
	if v := viewOf[*mergeView](m); v == nil || v.pv.Stack.Merging != 2 || v.pv.Method != outbox.MethodSquash || len(rec.approved) != 1 {
		t.Fatalf("a key was taken: %+v, %d approved", v, len(rec.approved))
	}
	m.Update(sendMsg{res: atIt})
	if !m.following || viewOf[*mergeView](m) == nil || m.sending {
		t.Fatalf("following %v, the screen %v, sending %v", m.following, viewOf[*mergeView](m), m.sending)
	}
	m.Update(sendMsg{res: bothIn, follow: true})
	if m.following || viewOf[*mergeView](m) != nil || !strings.Contains(m.status, "#364 と #366 を merge しました ・ 残り 1 枚: #368") {
		t.Errorf("following %v, the screen %v, %q", m.following, viewOf[*mergeView](m), m.status)
	}
}

// Esc closes the waiting screen and cancels nothing; the result is still said.
func TestMergeStackEscWhileWaiting(t *testing.T) {
	t.Parallel()
	m := stackMergeModel(t, 120, &stackRec{})
	_, cmd := m.Update(keyMsg("y"))
	hand(m, msgsOf(cmd))
	m.Update(sendMsg{res: atIt})
	m.Update(keyMsg("esc"))
	if viewOf[*mergeView](m) != nil || !m.following || m.status == tCancelled.In(i18n.Ja) {
		t.Fatalf("the screen %v, following %v, %q", viewOf[*mergeView](m), m.following, m.status)
	}
	m.Update(sendMsg{res: bothIn, follow: true})
	if !strings.Contains(m.status, "を merge しました") {
		t.Errorf("%q", m.status)
	}
}

// GitHub refused: the screen closes and why is said as an error.
func TestMergeStackFailed(t *testing.T) {
	t.Parallel()
	m := stackMergeModel(t, 120, &stackRec{})
	_, cmd := m.Update(keyMsg("y"))
	hand(m, msgsOf(cmd))
	m.Update(sendMsg{res: atIt})
	m.Update(sendMsg{res: readmodel.SendResult{Stopped: "GitHub が断りました"}, follow: true})
	if viewOf[*mergeView](m) != nil || !m.isErr || !strings.Contains(m.status, "GitHub が断りました") {
		t.Errorf("the screen %v, %q", viewOf[*mergeView](m), m.status)
	}
}

// Two minutes and not known, or a send that failed: the screen closes rather than say for
// ever that GitHub is at it. Another change's merge that ended leaves it.
func TestMergeStackScreenCloses(t *testing.T) {
	t.Parallel()
	another := atIt
	another.Merged = []string{"chg_other"}
	for name, tc := range map[string]struct {
		msg   sendMsg
		stays bool
		says  string
	}{
		"gave up":       {sendMsg{res: atIt, follow: true}, false, "GitHub が merge しています…"},
		"not looked at": {sendMsg{err: errors.New("offline"), follow: true}, false, "offline"},
		"not sent":      {sendMsg{err: errors.New("offline")}, false, "offline"},
		"another ended": {sendMsg{res: another, follow: true}, true, "merge しました"},
	} {
		m := stackMergeModel(t, 120, &stackRec{})
		_, cmd := m.Update(keyMsg("y"))
		hand(m, msgsOf(cmd))
		m.Update(tc.msg)
		if (viewOf[*mergeView](m) != nil) != tc.stays || !strings.Contains(m.status, tc.says) {
			t.Errorf("%s: the screen %v, %q", name, viewOf[*mergeView](m), m.status)
		}
	}
}

// Of a refused approval the screen closes, and nothing is waited for.
func TestMergeStackNotApproved(t *testing.T) {
	t.Parallel()
	rec := &stackRec{refuse: errors.New("変わっています")}
	m := stackMergeModel(t, 120, rec)
	_, cmd := m.Update(keyMsg("y"))
	rec.settle(m, cmd)
	if viewOf[*mergeView](m) != nil || !m.isErr || !strings.Contains(m.status, "変わっています") || rec.sent+rec.waited != 0 {
		t.Errorf("the screen %v, %q, sent %d, waited %d", viewOf[*mergeView](m), m.status, rec.sent, rec.waited)
	}
}

// One waiting at a time, whatever says there are merges GitHub is at; one that gave up
// leaves it to a look a minute (a timer: none with Poll off), and a failed one too.
func TestFollowMergesOnce(t *testing.T) {
	t.Parallel()
	rec := &stackRec{}
	m := stackMergeModel(t, 120, rec)
	if m.followMerges(sendMsg{}) != nil || m.following {
		t.Error("waits for nothing")
	}
	if m.followMerges(sendMsg{res: atIt}) == nil || !m.following {
		t.Fatal("not waited for")
	}
	if m.followMerges(sendMsg{res: atIt}) != nil {
		t.Error("waited for twice")
	}
	for name, msg := range map[string]sendMsg{"gave up": {res: atIt, follow: true}, "failed": {err: errors.New("busy"), follow: true}} {
		m.following, m.followed, m.followDue, m.opt.Poll = false, false, false, 0
		if m.followMerges(msg) == nil || m.following || !m.followed || !m.followDue {
			t.Errorf("%s: no look a minute later", name)
		}
		if m.followMerges(sendMsg{res: atIt}) != nil {
			t.Errorf("%s: two timers", name)
		}
	}
	m.sending = false
	_, cmd := m.Update(followTickMsg{})
	if cmd == nil || !m.sending || m.followDue {
		t.Error("the timer looks at nothing")
	}
	// Another change's merge is waited for closely again.
	if m.followed = true; m.followMerges(sendMsg{}) != nil || m.followed {
		t.Error("given up for good")
	}
}

// A follow's end leaves a send on its way alone.
func TestFollowLeavesTheSend(t *testing.T) {
	t.Parallel()
	m := stackMergeModel(t, 120, &stackRec{})
	m.sending, m.following = true, true
	m.Update(sendMsg{follow: true})
	if !m.sending || m.following {
		t.Errorf("sending %v, following %v", m.sending, m.following)
	}
}

// The whole way with the commands run: y, the send, the waiting, the result.
func TestMergeStackWholeWay(t *testing.T) {
	t.Parallel()
	rec := &stackRec{sends: []readmodel.SendResult{atIt}, follows: []readmodel.SendResult{bothIn}}
	m := stackMergeModel(t, 120, rec)
	_, cmd := m.Update(keyMsg("y"))
	rec.settle(m, cmd)
	if rec.waited != 1 || viewOf[*mergeView](m) != nil || len(rec.approved) != 1 {
		t.Errorf("waited %d times, approved %d, the screen %v, %q", rec.waited, len(rec.approved), viewOf[*mergeView](m), m.status)
	}
}

// A group approves no merge of a stack: it is said, with its screen left to M.
func TestMergeStackNotInAGroup(t *testing.T) {
	t.Parallel()
	m := stackMergeModel(t, 120, &stackRec{})
	if s, err := m.prepareItem(t.Context(), readmodel.ScreenMerge, m.changeID); !errors.Is(err, app.ErrStackAlone) || s != nil {
		t.Errorf("%+v, %v", s, err)
	}
}

// While GitHub is at it, the overview's list of what is sent says so.
func TestOverviewOutboxWaiting(t *testing.T) {
	t.Parallel()
	m, _, _ := lateModel(t)
	m.ov.Outbox = []readmodel.PublishOp{{Kind: "merge_pr", State: "waiting"}}
	if s := ansi.Strip(strings.Join(m.overviewOutbox(100), "\n")); !strings.Contains(s, "… GitHub が merge しています") {
		t.Errorf("%s", s)
	}
}

// The one at the bottom of pull requests only joined by their bases is merged as one is,
// told which stays, and that its branch is not deleted.
func TestMergeUnderAnother(t *testing.T) {
	t.Parallel()
	open := func(o ovStackOpt, change string, stack bool) string {
		m, _ := navModel(t, ovStackQuery(t, o))
		rec := &stackRec{edit: func(pv *readmodel.MergePreview) {
			pv.Number, pv.Head = 364, "feat/due-type"
			if !stack {
				pv.Stack = nil
			}
		}}
		m.opt.Publish = rec
		m.width, m.height = 120, 45
		navPump(m, m.restore(navPlace{kind: navOverview, change: change}))
		hand(m, msgsOf(m.prepareMerge()))
		if !onTop[*mergeView](m) {
			t.Fatalf("not opened: %T %q", m.top(), m.status)
		}
		return screenOf(m)
	}
	s := open(ovStackOpt{loose: true}, stk364, false)
	hasAllOf(t, s, "残る段", "上の #366 は開いたまま残ります", "#366 の base になっているので、GitHub のブランチ feat/due-type は消しません",
		"merge のあと、#366 の base を GitHub で main に変えます")
	hasNoneOf(t, open(ovStackOpt{loose: true}, stk368, false), "残る段") // (nothing is above it)
	hasNoneOf(t, open(ovStackOpt{}, stk364, false), "は消しません")
}

// What GitHub gave is one line each, without the terminal's control characters.
func TestMergeStackHostile(t *testing.T) {
	t.Parallel()
	pv := stackPV("chg_x")
	for i := range pv.Stack.Layers {
		l := &pv.Stack.Layers[i]
		l.Title = termsafe.TextOf("題\n▌ #999 \x1b[31m" + strings.Repeat("長", 200))
		l.Head = termsafe.TextOf("feat/\x1b]0;x\x07" + strings.Repeat("h", 200))
		l.Warnings = []termsafe.Text{termsafe.TextOf("w\nEVIL " + strings.Repeat("w", 200))}
	}
	pv.Stack.Layers[2].Why = termsafe.TextOf("why\nEVIL " + strings.Repeat("y", 300))
	ms := &mergeView{pv: pv}
	for _, w := range []int{120, 80, 40} {
		ls := stackText(ms, i18n.Ja, w)
		for _, l := range ls {
			p := ansi.Strip(l)
			if cellWidth(p) > w || strings.ContainsAny(p, "\n\x1b\x07") || strings.HasPrefix(strings.TrimSpace(p), "▌ #999") || strings.HasPrefix(p, "EVIL") {
				t.Errorf("%d cells: %q", w, p)
			}
		}
	}
	if !slices.ContainsFunc(stackText(ms, i18n.Ja, 80), func(l string) bool { return strings.Contains(l, "#366") }) {
		t.Error("the numbers are gone")
	}
}
