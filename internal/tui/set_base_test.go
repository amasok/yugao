package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The screen to start a stacked branch and the one to change the base before the pull
// request (openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 11 章, tasks 7), on the fakes: the
// design's feat/due-list on feat/due-sort (not in yugao) on feat/due-type (#364) on main.

// dueBases are the design's choices for feat/due-list.
func dueBases() readmodel.BaseChoices {
	return readmodel.BaseChoices{Head: "feat/due-list", HeadOID: "5e0c2aa" + strings.Repeat("0", 33), Title: "一覧に期限の列を出す",
		List: []readmodel.BaseCandidate{
			{Branch: "feat/due-sort", Commits: 2, Added: 31, Removed: 6, Sized: true, Title: "期限のないタスクを最後に並べる", Under: "feat/due-type"},
			{Branch: "feat/due-type", Commits: 5, Added: 49, Removed: 10, Sized: true, Title: "タスクに期限を足す", ChangeID: "c364", Number: 364, Under: "main"},
			{Branch: "main", Commits: 7, Added: 71, Removed: 11, Sized: true, Trunk: true},
		}}
}

// BaseChoices is what the test put for the fakes' change.
func (q *fakeQuery) BaseChoices(_ context.Context, viewer actor.Actor, ref string, sizes bool) (readmodel.BaseChoices, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if viewer != me || !sizes {
		return readmodel.BaseChoices{}, fmt.Errorf("bases read as %s, sizes %v", viewer, sizes)
	}
	if _, err := q.find(ref); err != nil {
		return readmodel.BaseChoices{}, err
	}
	return q.bases, q.basesErr
}

// SetBase changes the fake change's base, or fails as the test said.
func (w *fakeReview) SetBase(_ context.Context, by actor.Actor, ref, base string) (review.Change, error) {
	var out review.Change
	err := w.update(by, actor.OpSetBase, func() error {
		c, err := w.q.find(ref)
		if err != nil {
			return err
		}
		if w.q.setBaseErr != nil {
			return w.q.setBaseErr
		}
		w.q.setBases = append(w.q.setBases, base)
		c.ov.Base = termsafe.TextOf(base)
		c.change().BaseBranch = base
		out = *c.change()
		return nil
	})
	return out, err
}

func setBaseModel(t *testing.T, w int, edit func(*readmodel.Overview)) (*Model, *fakeQuery) {
	t.Helper()
	q := ovStackQuery(t, ovStackOpt{})
	c := q.changes[0]
	c.ov.Stack, c.ov.PRNumber, c.ov.PR, c.ov.State = nil, 0, nil, string(review.StateOpen)
	c.ov.Head, c.ov.Base = "feat/due-list", "feat/due-type"
	if edit != nil {
		edit(&c.ov)
	}
	q.bases = dueBases()
	q.bases.List[1].Current = true
	m, _ := navModel(t, q)
	m.opt.Review = q.writes()
	m.width = w
	navPump(m, m.restore(navPlace{kind: navOverview, change: stk366}))
	m.syncNav()
	return m, q
}

// b on a change before its pull request: the bases with the one it has picked, how the
// layers would stand, and y changes it.
func TestSetBaseScreen(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80} {
		m, q := setBaseModel(t, w, nil)
		navPump(m, m.oview.key(m, "b"))
		v, ok := m.top().(*setBaseView)
		if !ok {
			t.Fatalf("top %T, status %q", m.top(), m.status)
		}
		s := screenOf(m)
		t.Logf("%d cells:\n%s", w, s)
		noLinePast(t, s, w)
		for _, want := range []string{"base を変える ─ feat/due-list   PR の前", "( ) feat/due-sort", "(●) feat/due-type", "今の base",
			"コミット 5", "+49 −10", "こう積まれます", "この変更", "PR #364", "y この base に変える"} {
			if !strings.Contains(s, want) {
				t.Errorf("%d: no %q", w, want)
			}
		}
		// y on the base it has: nothing is written.
		navPump(m, keyCmd(m, "k"))
		if v.pick.at().Branch != "feat/due-sort" || !strings.Contains(screenOf(m), "まだ yugao にない") {
			t.Errorf("k: on %s:\n%s", v.pick.at().Branch, screenOf(m))
		}
		navPump(m, keyCmd(m, "y"))
		if len(q.setBases) != 1 || q.setBases[0] != "feat/due-sort" || m.top() == view(v) || !strings.Contains(m.status, "base を feat/due-sort にしました") {
			t.Errorf("y: set %v, top %T, status %q", q.setBases, m.top(), m.status)
		}
	}
}

// y on the base it has writes nothing, a failure keeps the screen, and with no other base
// the screen says so.
func TestSetBaseScreenEdges(t *testing.T) {
	t.Parallel()
	m, q := setBaseModel(t, 120, nil)
	navPump(m, m.oview.key(m, "b"))
	navPump(m, keyCmd(m, "y"))
	if len(q.setBases) != 0 || onTop[*setBaseView](m) || !strings.Contains(m.status, "今のまま") {
		t.Errorf("the same base: %v, top %T, status %q", q.setBases, m.top(), m.status)
	}
	q.setBaseErr = errors.New("だめ")
	navPump(m, m.oview.key(m, "b"))
	navPump(m, keyCmd(m, "j"))
	navPump(m, keyCmd(m, "y"))
	if !onTop[*setBaseView](m) || !m.isErr {
		t.Errorf("a failure: top %T, status %q", m.top(), m.status)
	}
	navPump(m, keyCmd(m, "esc"))
	q.bases.List = q.bases.List[2:]
	navPump(m, m.oview.key(m, "b"))
	navPump(m, keyCmd(m, "y"))
	if !strings.Contains(screenOf(m), "ほかに選べる base がありません") || len(q.setBases) != 0 {
		t.Errorf("no other base:\n%s", screenOf(m))
	}
}

// Only one's own open change before its pull request has the screen.
func TestSetBaseOnlyBeforeThePR(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(*readmodel.Overview){
		"published": func(o *readmodel.Overview) { o.PRNumber, o.State = 366, "published" },
		"closed":    func(o *readmodel.Overview) { o.State = "closed" },
		"theirs":    func(o *readmodel.Overview) { o.Role = "theirs" },
	} {
		m, _ := setBaseModel(t, 120, edit)
		navPump(m, m.baseKey())
		if onTop[*setBaseView](m) || !strings.Contains(m.status, "することはありません") {
			t.Errorf("%s: top %T, status %q", name, m.top(), m.status)
		}
	}
}

// pickCross is the view with the planned branch feat/due-list asked for, its bases read as b.
func pickCross(t *testing.T, w, h int, b readmodel.BaseChoices, err error) *CrossModel {
	t.Helper()
	c := stackModel(t, w, h, false, false)
	c.opt.PlannedBases = func(_ context.Context, _, _, branch string, entries []readmodel.StackEntry) (readmodel.BaseChoices, error) {
		if branch != "feat/due-list" || len(entries) == 0 {
			t.Errorf("asked of %s with %d layers", branch, len(entries))
		}
		return b, err
	}
	cmd := c.askPlanned(crossItem{repo: "tasknote", plan: &readmodel.PlannedRow{Head: "feat/due-list", Branch: "feat/due-list", Worktree: ".worktrees/feat-due-list"}})
	if c.planAsk == nil || !c.planAsk.reading || cmd == nil {
		t.Fatalf("asked %+v", c.planAsk)
	}
	// While it is read: y starts nothing.
	if s := crossScreen(c); !strings.Contains(s, "候補を読んでいます") {
		t.Errorf("while reading:\n%s", s)
	}
	if got := c.planAskKey("y"); got != nil || c.planAsk == nil {
		t.Fatal("y while the bases are read")
	}
	c.Update(cmd())
	return c
}

// The screen as the design draws it, at 120 and 80 cells: the nearest base picked, the
// layer not in yugao taken in, and what y starts.
func TestPlannedPickScreen(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80} {
		c := pickCross(t, w, 30, dueBases(), nil)
		s := crossScreen(c)
		t.Logf("%d cells:\n%s", w, s)
		noLinePast(t, s, w)
		for _, want := range []string{"始める ─ tasknote の feat/due-list   PR 予定", "feat/due-list @ 5e0c2aa", "PR を出す確かめの画面で直せます",
			"(●) feat/due-sort  コミット 2  +31 −6   いちばん近いブランチ", "( ) feat/due-type  コミット 5  +49 −10", "( ) main           コミット 7  +71 −11  積まずに",
			"こう積まれます", "今から始める", "まだ yugao にない", "PR #364", "[✓] feat/due-sort  base は feat/due-type", "GitHub には何も送りません",
			"y 始める"} {
			if !strings.Contains(s, want) {
				t.Errorf("%d: no %q", w, want)
			}
		}
	}
	// Short: how the layers stand is left out, what y starts is not.
	c := pickCross(t, 80, 18, dueBases(), nil)
	if s := crossScreen(c); strings.Contains(s, "こう積まれます") || !strings.Contains(s, "[✓] feat/due-sort") {
		t.Errorf("18 rows:\n%s", s)
	}
}

// The keys: j and k pick, space leaves the lower layer out and takes it in again, other
// keys do nothing, esc gives up; y goes in with the base and the layers.
func TestPlannedPickKeys(t *testing.T) {
	t.Parallel()
	b := dueBases()
	b.List[1].ChangeID, b.List[1].Number = "", 0 // two layers not in yugao
	c := pickCross(t, 120, 30, b, nil)
	p := c.planAsk.pick
	names := func() string {
		var out []string
		for _, x := range p.together() {
			out = append(out, x.Branch.String()+" on "+x.Under.String())
		}
		return strings.Join(out, ", ")
	}
	if got := names(); got != "feat/due-type on main, feat/due-sort on feat/due-type" {
		t.Errorf("from the bottom up: %s", got)
	}
	for _, want := range []string{"feat/due-sort on feat/due-type", "", "feat/due-type on main, feat/due-sort on feat/due-type"} {
		c.planAskKey("space")
		if got := names(); got != want {
			t.Errorf("space: %q, want %q", got, want)
		}
	}
	c.planAskKey("x")
	c.planAskKey("k")
	c.planAskKey("j")
	if c.planAsk == nil || p.at().Branch != "feat/due-type" || names() != "feat/due-type on main" {
		t.Errorf("j: on %s, %s", p.at().Branch, names())
	}
	c.planAskKey("j")
	c.planAskKey("j")
	if p.at().Branch != "main" || names() != "" || strings.Contains(crossScreen(c), "一緒に始める ─") {
		t.Errorf("on the trunk: %s, %s", p.at().Branch, names())
	}
	c.planAskKey("esc")
	if c.planAsk != nil {
		t.Error("esc")
	}

	// y: the screen gone into starts the layers under it first.
	c = pickCross(t, 120, 30, dueBases(), nil)
	var base string
	c.opt.StartPlanned = func(_ context.Context, _, _, _, b string, _ bool) (Options, func() error, error) {
		base = b
		return Options{}, nil, errors.New("stop here")
	}
	cmd := c.planAskKey("y")
	if c.way.wait != nil {
		cmd = c.doEnter(*c.way.wait) // (the view's reading had not stopped yet)
	}
	msgsOf(cmd)
	if base != "feat/due-sort" {
		t.Errorf("started on %q", base)
	}
}

// On a screen too low for what y starts, y starts nothing and says why.
func TestPlannedPickTooLow(t *testing.T) {
	t.Parallel()
	b := dueBases()
	b.List[1].ChangeID, b.List[1].Number = "", 0
	c := pickCross(t, 80, 30, b, nil)
	c.height = 7
	if cmd := c.planAskKey("y"); cmd != nil || c.planAsk == nil || !strings.Contains(c.status, "画面が低くて") {
		t.Errorf("y on 7 rows: %+v, status %q", c.planAsk, c.status)
	}
}

// The note of a base says what is so: rewritten here and not pushed, in the history though
// it is none of the candidates, and gone from it.
func TestBasePickNotes(t *testing.T) {
	t.Parallel()
	b := dueBases()
	b.List[0].Unpushed = true
	b.List[1].Current, b.List[1].Far, b.List[1].InHistory = true, true, true
	p := newBasePick(b, 0)
	s := strings.Join(p.rows(i18n.Ja, 80), "\n")
	if !strings.Contains(s, "push 前: push まで差分は広く出ます") || !strings.Contains(s, "今の base") || strings.Contains(s, "履歴の途中にありません") {
		t.Errorf("rows:\n%s", s)
	}
	b.List[1].InHistory = false
	if s := strings.Join(p.rows(i18n.Ja, 80), "\n"); !strings.Contains(s, "履歴の途中にありません") {
		t.Errorf("rebased:\n%s", s)
	}
}

// With the default branch only, or when git cannot tell, the confirmation is the one
// before; an answer for a confirmation given up is dropped.
func TestPlannedPickNotOffered(t *testing.T) {
	t.Parallel()
	only := dueBases()
	only.List = only.List[2:]
	for _, c := range []*CrossModel{pickCross(t, 120, 30, only, nil), pickCross(t, 120, 30, readmodel.BaseChoices{}, errors.New("no git"))} {
		if s := crossScreen(c); c.planAsk.pick != nil || c.planAsk.reading || !strings.Contains(s, "のレビューを始めますか") || !strings.Contains(s, "既定のブランチ") {
			t.Errorf("not as before:\n%s", s)
		}
	}
	c := pickCross(t, 120, 30, dueBases(), nil)
	old := planTicket{view: c.ticket(), ask: c.planAsk}
	c.planAskKey("esc")
	c.Update(late.Of(old, planBases{b: dueBases()}))
	if c.planAsk != nil {
		t.Error("an answer opened a confirmation given up")
	}
}

// stackStarts is a Review that records StartStack.
type stackStarts struct {
	*starts
	in      app.StartStackInput
	started []string
}

func (s *stackStarts) StartStack(_ context.Context, _ actor.Actor, in app.StartStackInput) (review.Change, []string, error) {
	s.in = in
	return s.change(), s.started, s.err
}

// The layers are started from the bottom up under the head, each titled by its branch;
// when one fails, those started are named.
func TestStartPlannedStack(t *testing.T) {
	t.Parallel()
	lower := []readmodel.BaseCandidate{{Branch: "feat/a", Under: "main"}, {Branch: "feat/b", Under: "feat/a"}}
	s := &stackStarts{starts: &starts{id: startedID}, started: []string{"feat/a", "feat/b"}}
	m := startsModel(t, s.starts)
	m.opt.Review = s
	hand(m, msgsOf(m.startPlannedOn("feat/c", "feat/b", lower)))
	if s.in.Head != "feat/c" || s.in.Base != "feat/b" || len(s.in.Lower) != 2 || s.in.Lower[0] != (app.StartInput{Head: "feat/a", Base: "main", Title: "feat/a"}) {
		t.Errorf("asked %+v", s.in)
	}
	if m.isErr || !strings.Contains(m.status, "下の feat/a, feat/b も") || m.changeID != startedID {
		t.Errorf("status %q, on %q", m.status, m.changeID)
	}
	s.err, s.started = errors.New("だめ"), []string{"feat/a"}
	m = startsModel(t, s.starts)
	m.opt.Review = s
	hand(m, msgsOf(m.startPlannedOn("feat/c", "feat/b", lower)))
	if !m.isErr || !strings.Contains(m.status, "feat/a は始めました") || !strings.Contains(m.status, "だめ") {
		t.Errorf("status %q", m.status)
	}
}
