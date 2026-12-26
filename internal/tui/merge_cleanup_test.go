package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The cleanup after a merge on the screens (#258, openspec/changes/archive/2026-12-23-pr-followup
// design-merge.md 2・3.8).

// cleanPlan is a plan with a worktree and its branch, both to go, and no @f.
func cleanPlan(edit func(tree, branch, fix *readmodel.CleanupItem)) *readmodel.CleanupPlan {
	p := &readmodel.CleanupPlan{Items: []readmodel.CleanupItem{
		{Step: review.CleanupWorktree, Path: "/home/me/src/tasknote/.worktrees/feat-due-date", Shown: "~/src/tasknote/.worktrees/feat-due-date", Branch: "feat/due-date", Can: true, On: true},
		{Step: review.CleanupBranch, Shown: "feat/due-date", Branch: "feat/due-date", Can: true, On: true},
		{Step: review.CleanupFix, Branch: "yugao/fix-31", None: true}}}
	if edit != nil {
		edit(&p.Items[0], &p.Items[1], &p.Items[2])
	}
	return p
}

// The states of the design's screen: a worktree that may go, one with a change not
// committed, and one with ignored files.
func dirtyTree(tree, _, _ *readmodel.CleanupItem) {
	tree.Can, tree.On = false, false
	tree.Why = readmodel.CleanupWhy(i18n.Ja, review.KeptDirty, review.WorktreeCheck{Names: []string{"notes.md"}, Count: 1})
}

func ignoredTree(tree, _, _ *readmodel.CleanupItem) {
	tree.On, tree.Ignored, tree.Names = false, review.IgnoredFiles{Count: 3}, []termsafe.Text{".env"}
}

// mergeCleaning is the screen to merge with a cleanup, as mergeFlow opens it.
func mergeCleaning(id string, edit func(tree, branch, fix *readmodel.CleanupItem)) *mergeView {
	pv := mergePreview(id)
	pv.Repo, pv.BaseRepo, pv.Number, pv.Head = "acme/tasknote", "acme/tasknote", 31, "feat/due-date"
	pv.Notes = []termsafe.Text{"ローカルのやりとり 4 件は、変更を閉じたあとも読めます"}
	pv.Cleanup = cleanPlan(edit)
	ms := &mergeView{pv: pv}
	ms.firstClean()
	return ms
}

// fakeCleaner gives out its results in turn (then nothing), and notes what was asked.
type fakeCleaner struct {
	mu      sync.Mutex
	plan    *readmodel.CleanupPlan
	planErr error
	results []readmodel.CleanupResult
	log     []string

	retry    readmodel.RetryPlan
	retryErr error
	retried  readmodel.CleanupResult
}

func (f *fakeCleaner) note(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.log = append(f.log, s)
}

func (f *fakeCleaner) said() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.log, " ")
}

func (f *fakeCleaner) Prepare(context.Context, actor.Actor, readmodel.MergePreview) (*readmodel.CleanupPlan, error) {
	return f.plan, f.planErr
}

func (f *fakeCleaner) Run(context.Context, actor.Actor) (readmodel.CleanupResult, error) {
	f.note("run")
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.results) == 0 {
		return readmodel.CleanupResult{}, nil
	}
	r := f.results[0]
	f.results = f.results[1:]
	return r, nil
}

func (f *fakeCleaner) Left() { f.note("left") }

func (f *fakeCleaner) PrepareRetry(_ context.Context, by actor.Actor, change string) (readmodel.RetryPlan, error) {
	f.note("ask:" + string(by) + ":" + change)
	return f.retry, f.retryErr
}

func (f *fakeCleaner) RetryCleanup(_ context.Context, by actor.Actor, plan readmodel.RetryPlan) (readmodel.CleanupResult, error) {
	f.note("retry:" + string(by) + ":" + plan.ApprovalID)
	return f.retried, nil
}

func cleanedResult() readmodel.CleanupResult {
	return readmodel.CleanupResult{Changes: []readmodel.CleanupChange{{Number: 31, Steps: []readmodel.CleanupDone{
		{Step: review.CleanupWorktree, State: review.CleanupDone, Shown: "~/src/tasknote/.worktrees/feat-due-date"},
		{Step: review.CleanupBranch, State: review.CleanupDone, Shown: "feat/due-date"}}}}}
}

// The screen, 120 cells wide, in each state (run with -v to see it).
func TestMergeCleanupScreens(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		edit      func(tree, branch, fix *readmodel.CleanupItem)
		has, lack []string
	}{
		"all may go": {nil, []string{
			"merge ─ acme/tasknote PR #31  feat/due-date → main ・ 開くときに GitHub から取り込みました",
			"( ) merge commit   (●) squash        1・2・3 で選ぶ",
			"─ merge したあとの片付け ─ space 入れる/外す ─",
			"▌[✓] worktree を消す           ~/src/tasknote/.worktrees/feat-due-date",
			"       きれい ・ 未 push のコミットなし ・ 作業中の頼みごとなし",
			" [✓] ローカルのブランチを消す  feat/due-date (merge した head のときだけ)",
			" [ ] @f の worktree を消す     ─ ありません",
			"エディターやほかの端末がこの worktree を開いているかは確かめられません",
			"消したあとも、その中にいたシェルは消えたフォルダに残ります",
			"片付けは merge が GitHub で確かめられてから行います。片付けに失敗しても merge は戻しません",
			"ローカルのやりとり 4 件は、変更を閉じたあとも読めます",
			"y 承認して merge  1-3 方法  space 片付けを入れる/外す  esc やめる",
		}, []string{"⚠", "[-]"}},
		"a change not committed": {dirtyTree, []string{
			"─ merge したあとの片付け ─",
			" [-] worktree を消す           ~/src/tasknote/.worktrees/feat-due-date",
			"       まだコミットしていない変更が 1 ファイル (notes.md)",
			" [-] ローカルのブランチを消す  feat/due-date",
			"y 承認して merge  1-3 方法  esc やめる",
		}, []string{"[✓]", "▌", "space", "きれい"}},
		"ignored files": {ignoredTree, []string{
			"▌[ ] worktree を消す           ~/src/tasknote/.worktrees/feat-due-date",
			"⚠ 無視されたファイル 3 個も消えます (.env ほか)",
			" [-] ローカルのブランチを消す  feat/due-date",
			"worktree を残すので、ブランチも残します",
		}, []string{"[✓]"}},
		"nothing there": {func(tree, branch, _ *readmodel.CleanupItem) { tree.None, tree.Can, branch.Can = true, false, false }, []string{
			"片付けるものはありません",
		}, []string{"[ ]", "[-]", "space", "エディター"}},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := viewModel(t, nil)
			m.width, m.height = 120, 28
			m.pushView(mergeCleaning(m.changeID, tc.edit))
			s := ansi.Strip(m.render())
			t.Logf("\n%s", s)
			for _, x := range tc.has {
				if !strings.Contains(s, x) {
					t.Errorf("lacks %q", x)
				}
			}
			for _, x := range tc.lack {
				if strings.Contains(s, x) {
					t.Errorf("has %q", x)
				}
			}
		})
	}
}

// space takes the worktree out, and its branch with it; what cannot be chosen is not; y
// approves what the screen shows.
func TestMergeCleanupKeys(t *testing.T) {
	t.Parallel()
	p, cl := &fakeMerger{}, &fakeCleaner{}
	m, c := viewModel(t, func(o *Options) { o.Publish, o.Cleanup = p, cl })
	open := func(edit func(tree, branch, fix *readmodel.CleanupItem)) *readmodel.CleanupPlan {
		pv := mergePreview(c.ov.ID)
		pv.Cleanup = cleanPlan(edit)
		m.update(mergePrep(c.ov.ID, pv, nil))
		return viewOf[*mergeView](m).pv.Cleanup
	}
	plan := open(nil)
	keyCmd(m, "space")
	if plan.Chosen(0) || plan.Chosen(1) {
		t.Errorf("space on the worktree: %+v", plan.Items)
	}
	keyCmd(m, "j") // the branch goes with its worktree: the cursor stays
	keyCmd(m, "space")
	keyCmd(m, "j")
	keyCmd(m, "space")
	if !plan.Chosen(0) || plan.Chosen(1) {
		t.Errorf("the branch alone: %+v", plan.Items)
	}
	msg := keyCmd(m, "y")()
	if got := p.approved[0].Cleanup; !got.Chosen(0) || got.Chosen(1) {
		t.Errorf("approved %+v", got.Items)
	}
	m.update(msg)
	plan = open(ignoredTree)
	if plan.Chosen(0) {
		t.Error("ignored files: chosen at first")
	}
	keyCmd(m, "space")
	if !plan.Chosen(0) || !plan.Chosen(1) {
		t.Errorf("ignored files, put in: %+v", plan.Items)
	}
	plan = open(dirtyTree)
	keyCmd(m, "space")
	keyCmd(m, "j")
	keyCmd(m, "space")
	if plan.Chosen(0) || plan.Chosen(1) {
		t.Errorf("not committed, and chosen: %+v", plan.Items)
	}
}

// What may be cleaned up could not be read: said, and the merge goes on without.
func TestMergeCleanupUnread(t *testing.T) {
	t.Parallel()
	ms := &mergeView{pv: mergePreview("chg_x"), cleanErr: errors.New("壊れた\x1b[31m git"), cur: -1}
	s, _ := ms.all(i18n.Ja, 120)
	if all := strings.Join(s, "\n"); !strings.Contains(ansi.Strip(all), "何も消しません: 壊れた") || strings.Contains(all, "\x1b[31m g") {
		t.Errorf("lines:\n%q", all)
	}
}

// A merge sent runs the cleanup, and what it did is said; one that is not a merge does not.
func TestCleanupAfterTheMergeSent(t *testing.T) {
	t.Parallel()
	cl := &fakeCleaner{results: []readmodel.CleanupResult{cleanedResult()}}
	m, _ := viewModel(t, func(o *Options) { o.Cleanup = cl })
	m.gotSend(sendMsg{res: readmodel.SendResult{PRNumber: 1}})
	if m.cleaning {
		t.Fatal("ran after a pull request was made")
	}
	m.gotSend(sendMsg{res: readmodel.SendResult{Merged: []string{m.changeID}}})
	if !m.cleaning || !m.sendingNow() {
		t.Fatal("not run")
	}
	m.cleaning = false
	m.update(m.clean()())
	if m.status != "#31 の片付け: worktree ✓ ~/src/tasknote/.worktrees/feat-due-date → ローカルのブランチ ✓ feat/due-date" || m.isErr || m.sendingNow() {
		t.Errorf("status %q", m.status)
	}
	kept := cleanedResult()
	kept.Changes[0].Steps = []readmodel.CleanupDone{{Step: review.CleanupWorktree, State: review.CleanupKept, Why: "わけ"},
		{Step: review.CleanupBranch, State: review.CleanupFailed}}
	m.update(cleanedMsg{res: kept})
	if m.status != "#31 の片付け: ⚠ worktree を残しました: わけ → ⚠ ローカルのブランチ を消せませんでした" || !m.isErr {
		t.Errorf("kept: %q", m.status)
	}
}

// What a process that stopped left is tried on opening, and again after a minute.
func TestCleanupOnOpening(t *testing.T) {
	t.Parallel()
	cl := &fakeCleaner{}
	m, _ := viewModel(t, func(o *Options) { o.Cleanup = cl })
	m.Init()
	if !m.cleaning {
		t.Error("not run on opening")
	}
	m.cleaning = false
	m.opt.Poll = 1
	if _, cmd := m.update(cleanTickMsg{}); !m.cleaning || cmd == nil {
		t.Error("the minute did not run it")
	}
	if m.cleanTick() == nil {
		t.Error("not looked at again, though another process may have left something")
	}
	if m.opt.Cleanup = nil; m.cleanTick() != nil {
		t.Error("a minute with no cleanup")
	}
}

// A worktree gone in part is said so, not as kept.
func TestCleanupHalfSaid(t *testing.T) {
	t.Parallel()
	r := readmodel.CleanupResult{Changes: []readmodel.CleanupChange{{Number: 31, Steps: []readmodel.CleanupDone{
		{Step: review.CleanupWorktree, State: review.CleanupFailed, Half: true, Shown: "~/w"}}}}}
	if s, bad := r.Line(i18n.Ja); !bad || s != "#31 の片付け: ⚠ worktree は途中まで消えて残りました。中を確かめて、手で消してください (~/w)" {
		t.Errorf("%q %v", s, bad)
	}
}

// The colors of the design's screen: green is what is as it should be only, the method
// chosen stands out, and a worktree that stays is not green.
func TestMergeCleanupColors(t *testing.T) {
	t.Parallel()
	ms := mergeCleaning("chg_x", nil)
	all := func() string { s, _ := ms.all(i18n.Ja, 120); return strings.Join(s, "\n") }
	for _, want := range []string{stAdd.Render("承認済み (✓ github:octocat)"), stAdd.Render("merge できる (CLEAN)"), stTreeFocus.Render("(●) squash"),
		stDim.Render("(GitHub と手元が同じ。この head のときだけ merge します)")} {
		if !strings.Contains(all(), want) {
			t.Errorf("lacks %q", want)
		}
	}
	ms.pv.ReviewDecision, ms.pv.ChecksState, ms.pv.MergeState, ms.pv.Approvers = "CHANGES_REQUESTED", "FAILURE", "UNSTABLE", nil
	if green := stAdd.Render("x"); strings.Contains(all(), green[:strings.Index(green, "x")]) {
		t.Errorf("green, with a change asked for and the checks failed:\n%q", all())
	}
	c := &CrossModel{lang: i18n.Ja}
	c.gotMoved(movedMsg{where: tCleanMoveFailed.F(i18n.Ja, "x"), stayed: true})
	if got := c.movedLines(120); len(got) != 1 || got[0] != stWarn.Render(" "+tCleanMoveFailed.F(i18n.Ja, "x")) {
		t.Errorf("not moved: %q", got)
	}
}

func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	switch msg := cmd().(type) {
	case tea.QuitMsg:
		return true
	case tea.BatchMsg:
		for _, c := range msg {
			if quits(c) {
				return true
			}
		}
	}
	return false
}

// The work tree the TUI started in is to go: the view ends for cmd/yugao once nothing is
// being typed, and nothing was removed till then.
func TestHereLeavesTheWorktree(t *testing.T) {
	t.Parallel()
	h := newHere(t, true)
	c, cl := h.c, &fakeCleaner{}
	c.here.opt.Cleanup = cl
	c.confirm = &confirmState{text: "?"}
	_, cmd := c.Update(hereMsg{msg: cleanedMsg{res: readmodel.CleanupResult{Move: true, Left: true}}})
	if c.after.moving || quits(cmd) {
		t.Fatal("left while a question was asked")
	}
	c.confirm = nil
	_, cmd = c.Update(crossWatchMsg{})
	if !c.after.moving || !quits(cmd) {
		t.Fatal("did not leave")
	}
	if cl.said() != "" {
		t.Errorf("cleanup %q before leaving", cl.said())
	}
}

// Opened again elsewhere: the cleanup of the screen left goes on, what it did is said on
// the dashboard, and only then the new screen's own runs.
func TestMovedGoesOnWithTheCleanup(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		here   bool
		failed error
		want   string
	}{
		"the main work tree": {true, nil, "この画面はメインの作業ツリーに移りました"},
		"a bare repository":  {false, nil, "この画面はダッシュボードに戻りました"},
		"not moved":          {true, errors.New("開けません"), "メインの作業ツリーに移れなかったので、worktree を残しました: 開けません"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			res, line := cleanedResult(), "#31 の片付け: worktree ✓ ~/src/tasknote/.worktrees/feat-due-date"
			if tc.failed != nil {
				busy := readmodel.CleanupWhy(i18n.Ja, review.KeptBusy, review.WorktreeCheck{})
				for i := range res.Changes[0].Steps {
					res.Changes[0].Steps[i].State, res.Changes[0].Steps[i].Why = review.CleanupKept, busy
				}
				line = "#31 の片付け: ⚠ worktree を残しました: " + busy.String()
			}
			old, own := &fakeCleaner{results: []readmodel.CleanupResult{res}}, &fakeCleaner{}
			opt := newHere(t, true).c.opt
			opt.Folder, opt.Moved = "/r/api", &Moved{Cleanup: old, Failed: tc.failed}
			if tc.here {
				here := *opt.Here
				here.Options.Cleanup = own
				opt.Here = &here
			} else {
				opt.Here = nil
			}
			c := NewCross(context.Background(), opt)
			c.width, c.height = 120, 24
			cmd := c.Init()
			if tc.here && c.here.cleaning {
				t.Error("two cleanups at once")
			}
			runAll(c, cmd)
			s := ansi.Strip(c.render())
			t.Logf("\n%s", s)
			if old.said() != "run" || tc.here && own.said() != "run" {
				t.Errorf("the one left %q, its own %q", old.said(), own.said())
			}
			for _, want := range []string{tc.want, line} {
				if !strings.Contains(s, want) {
					t.Errorf("lacks %q", want)
				}
			}
		})
	}
}

// A repository gone into (a bare one's worktree): back to the dashboard first, then the
// cleanup, and its store closed last.
func TestInnerLeavesTheWorktree(t *testing.T) {
	t.Parallel()
	h := newHere(t, true)
	c, cl := h.c, &fakeCleaner{}
	in := New(context.Background(), Options{Query: h.q, Review: noWrites{}, Cleanup: cl, Poll: -1, SyncPoll: -1})
	c.inner, c.into.cancel, c.into.close = in, func() {}, func() error { cl.note("closed"); return nil }
	c.into.leaving = true // asked to go back meanwhile
	cl.results = []readmodel.CleanupResult{cleanedResult()}
	_, cmd := giveInner(c, cleanedMsg{res: readmodel.CleanupResult{Move: true, Left: true}})
	if c.inner != nil || c.after.moving {
		t.Fatalf("inner %v, moving %v", c.inner != nil, c.after.moving)
	}
	runAll(c, cmd)
	if cl.said() != "left run closed" {
		t.Errorf("order %q", cl.said())
	}
	if s := ansi.Strip(c.render()); !strings.Contains(s, "この画面はダッシュボードに戻りました") {
		t.Errorf("screen:\n%s", s)
	}
}
