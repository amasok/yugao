package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The dashboard after a merge (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 5 章).

const mergedID = "chg_merged00000000000000001"

func leftRow(step review.CleanupStep, state review.CleanupState, why review.CleanupReason) review.CleanupRow {
	return review.CleanupRow{ChangeID: mergedID, ApprovalID: "apr_1", Step: step, State: state, Reason: why}
}

// mergedRow31 is tasknote #31, merged ago before now, its cleanup's steps as given.
func mergedRow31(ago time.Duration, steps ...review.CleanupRow) readmodel.MergedRow {
	r := xrow("tasknote", mergedID, "user")
	r.State, r.PRNumber, r.PRState, r.Title, r.Head = "closed", 31, review.PRMerged, "期限のないタスクを最後に", "feat/due-date"
	return readmodel.MergedRow{CrossRow: r, MergedAt: reposNow.Add(-ago), Steps: steps}
}

// mergedModel is the dashboard's 2 自分の PR with api-gw #88 open and merged of tasknote.
func mergedModel(t *testing.T, opt CrossOptions, w int, merged ...readmodel.MergedRow) *CrossModel {
	t.Helper()
	open := xrow("api-gw", "chg_open0000000000000000001", "user")
	open.State, open.PRNumber, open.PRState, open.Title = "published", 88, review.PROpen, "ログインの失敗を数える"
	tn := okRepo("tasknote")
	tn.Merged = merged
	c := startModel(t, opt, w, 30, regOf("api-gw", "tasknote"), map[string]readmodel.CrossRepo{"api-gw": okRepo("api-gw", open), "tasknote": tn})
	giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow}})
	rpress(c, "2")
	return c
}

func drawn(c *CrossModel) string { return ansi.Strip(c.render()) }

func mustHave(t *testing.T, s string, want ...string) {
	t.Helper()
	for _, x := range want {
		if !strings.Contains(s, x) {
			t.Errorf("lacks %q:\n%s", x, s)
		}
	}
}

func mustLack(t *testing.T, s string, not ...string) {
	t.Helper()
	for _, x := range not {
		if strings.Contains(s, x) {
			t.Errorf("has %q:\n%s", x, s)
		}
	}
}

// A change merged stays for a day, grey, its state green, below the open ones and counted
// nowhere; is:closed has it after.
func TestDashMergedRow(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 90, 70, 50} {
		c := mergedModel(t, reposOpts(), w, mergedRow31(3*time.Hour))
		s := drawn(c)
		t.Logf("%d\n%s", w, s)
		mustHave(t, s, "✓ merge 済み (3 時間前)", "2 自分の PR 1")
		if i, j := strings.Index(s, "88 "), strings.LastIndex(s, "31 "); i < 0 || j < i {
			t.Errorf("order: #88 at %d, #31 at %d", i, j)
		}
		if !strings.Contains(c.render(), stAdd.Render("✓ merge 済み (3 時間前)")) {
			t.Error("the state is not green")
		}
		for i, l := range strings.Split(s, "\n") {
			if cellWidth(l) > w {
				t.Errorf("line %d is %d cells wide", i, cellWidth(l))
			}
		}
	}
	c := mergedModel(t, reposOpts(), 120, mergedRow31(24*time.Hour))
	mustLack(t, drawn(c), "期限のない")
	c.dash.filters[readmodel.DashMine] = dashFilter{is: []string{"closed"}}
	mustHave(t, drawn(c), "期限のない", "2 自分の PR 1")
}

// What the cleanup left: one row of the change with why, till it is removed; a day does not
// end it, and what waited less than review.CleanupAuto is not one yet.
func TestDashLeftRow(t *testing.T) {
	t.Parallel()
	tree := leftRow(review.CleanupWorktree, review.CleanupKept, review.KeptDirty)
	branch := leftRow(review.CleanupBranch, review.CleanupKept, review.KeptDirty)
	for _, w := range []int{120, 90, 50} {
		c := mergedModel(t, reposOpts(), w, mergedRow31(72*time.Hour, tree, branch))
		rpress(c, "G")
		s := drawn(c)
		t.Logf("%d\n%s", w, s)
		mustHave(t, s, "⚠ worktree を残しました ・ tasknote #31", "2 自分の PR 1", "X ")
		mustLack(t, s, "merge 済み (")
		if n := strings.Count(s, "⚠ worktree"); n > 2 || n < 1 {
			t.Errorf("%d rows of it", n)
		}
	}
	c := mergedModel(t, reposOpts(), 120, mergedRow31(72*time.Hour, tree))
	rpress(c, "G")
	mustHave(t, drawn(c), "確かめてから X で消せます", "片付けに失敗しても merge は戻しません", "X 残った worktree を消す")
	if c.leftOf(c.dashRows()[1], reposNow)[0].why == "" {
		t.Error("no reason")
	}
	// Removed by hand: found not there.
	gone := mergedRow31(72*time.Hour, tree)
	gone.Gone = map[review.CleanupStep]bool{review.CleanupWorktree: true}
	mustLack(t, drawn(mergedModel(t, reposOpts(), 120, gone)), "⚠ worktree")
	pending := leftRow(review.CleanupWorktree, review.CleanupPending, "")
	mustLack(t, drawn(mergedModel(t, reposOpts(), 120, mergedRow31(review.CleanupAuto-time.Second, pending))), "⚠ worktree")
	mustHave(t, drawn(mergedModel(t, reposOpts(), 120, mergedRow31(review.CleanupAuto+time.Second, pending))), "⚠ worktree")
}

// GitHub's branch not deleted is a row too: enter sends it again, X does nothing.
func TestDashLeftGitHubBranch(t *testing.T) {
	t.Parallel()
	r := mergedRow31(72 * time.Hour)
	r.GHBranch = "failed"
	c := mergedModel(t, reposOpts(), 120, r)
	rpress(c, "G")
	s := drawn(c)
	mustHave(t, s, "⚠ GitHub のブランチを消せませんでした", "enter で開いて")
	mustLack(t, s, "X 残った")
	rpress(c, "X")
	if c.after.busy || c.confirm != nil || !strings.Contains(c.status, "r で送り直す") {
		t.Errorf("X: %q", c.status)
	}
}

func retryPlan() readmodel.RetryPlan {
	return readmodel.RetryPlan{ChangeID: mergedID, Number: 31, ApprovalID: "apr_signed", Steps: []readmodel.CleanupDone{
		{Step: review.CleanupWorktree, Shown: "~/src/tasknote/.worktrees/feat-due-date"}, {Step: review.CleanupBranch, Shown: "feat/due-date"}}}
}

// leftModel is mergedModel on the row of what is left, tasknote opened with cl.
func leftModel(t *testing.T, cl *fakeCleaner) *CrossModel {
	t.Helper()
	opt := reposOpts()
	opt.Enter = func(_ context.Context, name string, migrate bool, _ int) (Options, func() error, error) {
		cl.note("open:" + name)
		if migrate {
			t.Error("migrated")
		}
		return Options{Cleanup: cl}, func() error { cl.note("closed"); return nil }, nil
	}
	opt.Cross = &hereCross{}
	c := mergedModel(t, opt, 120, mergedRow31(72*time.Hour, leftRow(review.CleanupWorktree, review.CleanupKept, review.KeptDirty)))
	rpress(c, "G")
	return c
}

func pressMsg(t *testing.T, c *CrossModel, k string) tea.Msg {
	t.Helper()
	cmd := c.key(keyMsg(k))
	if cmd == nil {
		t.Fatalf("%s does nothing (%q)", k, c.status)
	}
	return cmd()
}

// X asks about what the approval names, and y tries that plan again as the user; what is
// said and the row's reason are of that run.
func TestDashCleanAsksFirst(t *testing.T) {
	t.Parallel()
	why := readmodel.CleanupWhy(i18n.Ja, review.KeptDirty, review.WorktreeCheck{Names: []string{"notes.md"}, Count: 1})
	cl := &fakeCleaner{retry: retryPlan(), retried: readmodel.CleanupResult{Left: true, Changes: []readmodel.CleanupChange{{ChangeID: mergedID, Number: 31,
		Steps: []readmodel.CleanupDone{{Step: review.CleanupWorktree, State: review.CleanupKept, Reason: review.KeptDirty, Why: why}}}}}}
	c := leftModel(t, cl)
	c.Update(pressMsg(t, c, "X"))
	s := drawn(c)
	mustHave(t, s, "worktree ~/src/tasknote/.worktrees/feat-due-date とブランチ feat/due-date を消しますか (y/N)")
	if cl.said() != "open:tasknote left ask:user:tui:"+mergedID+" closed" {
		t.Errorf("X: %q", cl.said())
	}
	cl.log = nil
	msg := pressMsg(t, c, "y")
	rpress(c, "X")
	if !strings.Contains(c.status, "いま片付けています") {
		t.Errorf("X while it runs: %q", c.status)
	}
	c.Update(msg)
	if cl.said() != "open:tasknote left retry:user:tui:apr_signed closed" {
		t.Errorf("y: %q", cl.said())
	}
	s = drawn(c)
	t.Logf("\n%s", s)
	if !c.isErr || c.after.busy || strings.Count(s, "notes.md") < 2 {
		t.Errorf("status %q err %v, the row:\n%s", c.status, c.isErr, s)
	}
}

// Nothing is removed without y, nor asked about after another key or on another row.
func TestDashCleanNotAsked(t *testing.T) {
	t.Parallel()
	cl := &fakeCleaner{retry: retryPlan()}
	c := leftModel(t, cl)
	c.Update(pressMsg(t, c, "X"))
	rpress(c, "n")
	if c.confirm != nil || c.after.busy {
		t.Fatal("n went on")
	}
	msg := pressMsg(t, c, "X")
	rpress(c, "k")
	c.Update(msg)
	if c.confirm != nil {
		t.Error("asked after another key")
	}
	cl.log = nil
	rpress(c, "home")
	if cmd := c.key(keyMsg("X")); cmd != nil || cl.said() != "" || !strings.Contains(c.status, "⚠ の行") {
		t.Errorf("X on an open row: %q %q", cl.said(), c.status)
	}
	rpress(c, "G")
	cl.retryErr = i18n.Errorf(tLeftBusy)
	c.Update(pressMsg(t, c, "X"))
	if c.confirm != nil || !c.isErr || c.status != tLeftBusy.In(i18n.Ja) {
		t.Errorf("refused: %q", c.status)
	}
	if strings.Contains(cl.said(), "retry") {
		t.Errorf("ran: %q", cl.said())
	}
}

// The question keeps its (y/N) and the ends of the paths on a narrow screen.
func TestLeftAskNarrow(t *testing.T) {
	t.Parallel()
	c := &CrossModel{lang: i18n.Ja}
	p := retryPlan()
	p.Steps = append(p.Steps, readmodel.CleanupDone{Step: review.CleanupFix, Shown: termsafe.PathText("~/src/tasknote/.worktrees/fix-31\x1b[31m")})
	for _, w := range []int{20, 60, 100, 200} {
		s := c.leftAsk(p, w)
		t.Logf("%d %s", w, s)
		if cellWidth(s) > w || !strings.HasSuffix(s, "(y/N)") || strings.Contains(s, "\x1b") {
			t.Errorf("%d: %q", w, s)
		}
	}
	if s := c.leftAsk(retryPlan(), 80); !strings.Contains(s, "feat-due-date とブランチ feat/due-date") {
		t.Errorf("80: %q", s)
	}
}

// approveHere has the screen of the repository started in approve the merge of 31 with its
// cleanup, sent as res.
func approveHere(t *testing.T, w, h int) (*hereView, *fakeCleaner) {
	t.Helper()
	v := newHere(t, true)
	c, cl := v.c, &fakeCleaner{}
	c.width, c.height = w, h
	c.here.opt.Cleanup, c.opt.Here.Options.Cleanup = cl, cl
	v.q.changes = append(v.q.changes, &fakeChange{ov: readmodel.Overview{ID: mergedID, Title: "題", Repo: "acme/api"}})
	runAll(c, c.enterItem(crossItem{kind: itemChange, repo: hereKeyAPI, row: &readmodel.CrossRow{Key: hereKeyAPI, ChangeID: mergedID}}))
	if c.inner != c.here || c.here.changeID != mergedID {
		t.Fatal("not on the change")
	}
	c.here.pushView(mergeCleaning(mergedID, nil))
	c.here.gotConfirmDone(confirmDoneMsg{id: mergedID, kind: readmodel.ScreenMerge})
	return v, cl
}

func sent31() hereMsg {
	return hereMsg{msg: sendMsg{res: readmodel.SendResult{Merged: []string{mergedID}, Made: []readmodel.MergeMade{
		{ChangeID: mergedID, Number: 31, Base: "main", Method: "squash", Commit: "3e8a1f0aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}}}}
}

func cleaned31(state review.CleanupState, why string) readmodel.CleanupResult {
	res := cleanedResult()
	res.Changes[0].ChangeID = mergedID
	if state != review.CleanupDone {
		for i := range res.Changes[0].Steps {
			s := &res.Changes[0].Steps[i]
			s.State, s.Reason, s.Why = state, review.KeptDirty, readmodel.CleanupWhy(i18n.Ja, review.KeptDirty, review.WorktreeCheck{Names: []string{why}, Count: 1})
		}
	}
	return res
}

// The merge approved here and sent: the dashboard's 2 with the card, its steps as they go;
// a key ends it.
func TestMergeCard(t *testing.T) {
	t.Parallel()
	v, _ := approveHere(t, 120, 30)
	c := v.c
	c.Update(sent31())
	if c.inner != nil || c.dash.sec != readmodel.DashMine {
		t.Fatalf("inner %v, section %v", c.inner != nil, c.dash.sec)
	}
	s := drawn(c)
	mustHave(t, s, "✓ api #31 を merge しました (squash → main 3e8a1f0", "変更を閉じました", "merge ✓ → worktree … → ローカルのブランチ …")
	c.Update(hereMsg{msg: cleanedMsg{res: cleaned31(review.CleanupDone, "")}})
	s = drawn(c)
	t.Logf("\n%s", s)
	mustHave(t, s, "merge ✓ → worktree ✓ → ローカルのブランチ ✓", "消した worktree: ~/src/tasknote/.worktrees/feat-due-date")
	mustLack(t, s, "#31 の片付け")
	if n := len(strings.Split(s, "\n")); n != 30 {
		t.Errorf("%d lines", n)
	}
	rpress(c, "j")
	mustLack(t, drawn(c), "merge しました")
}

// Something kept is on the card in yellow with why, and the card goes by itself.
func TestMergeCardKept(t *testing.T) {
	t.Parallel()
	v, _ := approveHere(t, 120, 30)
	c := v.c
	now := reposNow
	c.opt.Now = func() time.Time { return now }
	c.Update(sent31())
	now = now.Add(50 * time.Second)
	c.Update(hereMsg{msg: cleanedMsg{res: cleaned31(review.CleanupKept, "notes.md")}})
	now = now.Add(cardFor - time.Second)
	s := drawn(c)
	mustHave(t, s, "worktree ─ 残した", "⚠ worktree を残しました", "notes.md")
	if strings.Count(s, "notes.md") != 1 {
		t.Errorf("the branch's reason is said too:\n%s", s)
	}
	now = now.Add(time.Second)
	mustLack(t, drawn(c), "merge しました")
}

// Sizes: the card never makes the screen taller nor wider, and leaves the rows.
func TestMergeCardSizes(t *testing.T) {
	t.Parallel()
	for _, h := range []int{6, 10, 13, 14, 15, 17, 20, 30} {
		for _, w := range []int{20, 40, 80, 120} {
			v, _ := approveHere(t, w, h)
			v.c.Update(sent31())
			ls := strings.Split(drawn(v.c), "\n")
			if len(ls) != h {
				t.Errorf("%dx%d: %d lines", w, h, len(ls))
			}
			for _, l := range ls {
				if cellWidth(l) > w {
					t.Errorf("%dx%d: %q", w, h, l)
				}
			}
		}
	}
}

// While something is typed or another change is looked at, the screen stays; going back
// shows the card.
func TestMergeCardWaits(t *testing.T) {
	t.Parallel()
	v, _ := approveHere(t, 120, 30)
	c := v.c
	c.here.confirm = &confirmState{text: "?"}
	c.Update(sent31())
	if c.inner == nil {
		t.Fatal("left while it asked")
	}
	c.here.confirm = nil
	c.here.changeID = "chg_other"
	c.Update(crossWatchMsg{})
	if c.inner == nil {
		t.Fatal("left another change")
	}
	c.leave()
	mustHave(t, drawn(c), "を merge しました")
}

// What else went wrong in the send is on the card, which takes the place of the screen's
// own line.
func TestMergeCardSaysWhatWentWrong(t *testing.T) {
	t.Parallel()
	v, _ := approveHere(t, 120, 30)
	msg := sent31()
	send := msg.msg.(sendMsg)
	send.res.Stopped, send.res.RevokeFailed = "GitHub につながりません", 1
	msg.msg = send
	v.c.Update(msg)
	s := drawn(v.c)
	t.Logf("\n%s", s)
	mustHave(t, s, "✓ api #31 を merge しました", "GitHub につながりません", tPubRevokeFailed.N(i18n.Ja, 1, 1))
}

// On the repositories' page there is no card: the result is said as before, and the card
// waits for the dashboard.
func TestMergeCardWaitsForTheDashboard(t *testing.T) {
	t.Parallel()
	v, _ := approveHere(t, 120, 30)
	c := v.c
	c.leave()
	c.toPage(pageRepos)
	c.Update(sent31())
	if c.after.card != nil || c.here.card == nil {
		t.Fatal("the card was taken where it is not drawn")
	}
	c.Update(hereMsg{msg: cleanedMsg{res: cleaned31(review.CleanupKept, "notes.md")}})
	if !strings.Contains(c.hereNote.text, "notes.md") {
		t.Errorf("the result is not said: %q", c.hereNote.text)
	}
	c.toPage(pageDash)
	c.Update(crossWatchMsg{})
	mustHave(t, drawn(c), "✓ api #31 を merge しました", "notes.md")
}

// X on what is left in the very work tree the TUI is in: the TUI leaves it, and the place
// opened elsewhere removes what the user said yes to, once.
func TestDashCleanLeavesFirst(t *testing.T) {
	t.Parallel()
	h := newHere(t, true)
	c, cl := h.c, &fakeCleaner{retried: cleaned31(review.CleanupDone, "")}
	c.here.opt.Cleanup, c.opt.Here.Options.Cleanup = cl, cl
	c.after.busy = true
	_, cmd := c.Update(leftDoneMsg{key: hereKeyAPI, plan: retryPlan(), res: readmodel.CleanupResult{Move: true, Left: true}})
	if !c.after.moving || !quits(cmd) || cl.said() != "" {
		t.Fatalf("moving %v, cleanup %q", c.after.moving, cl.said())
	}
	opt := newHere(t, true).c.opt
	opt.Moved = c.opt.Here.Leaving()
	if again := c.opt.Here.Leaving(); again.retry != nil {
		t.Error("to be tried twice")
	}
	n := NewCross(context.Background(), opt)
	n.width, n.height = 120, 30
	runAll(n, n.Init())
	if want := "run retry:user:tui:" + retryPlan().ApprovalID; cl.said() != want {
		t.Errorf("cleanup %q, want %q", cl.said(), want)
	}
	mustHave(t, drawn(n), "worktree ✓", "この画面はメインの作業ツリーに移りました")
}

// The TUI leaves the work tree removed: the card is on the dashboard opened elsewhere, with
// what the cleanup did and where the TUI is.
func TestMergeCardMoves(t *testing.T) {
	t.Parallel()
	v, cl := approveHere(t, 120, 30)
	c := v.c
	c.Update(sent31())
	_, cmd := c.Update(hereMsg{msg: cleanedMsg{res: readmodel.CleanupResult{Move: true, Left: true}}})
	if !quits(cmd) {
		t.Fatal("did not leave")
	}
	cl.results = []readmodel.CleanupResult{cleaned31(review.CleanupDone, "")}
	opt := newHere(t, true).c.opt
	opt.Moved = c.opt.Here.Leaving()
	n := NewCross(context.Background(), opt)
	n.width, n.height = 120, 30
	runAll(n, n.Init())
	s := drawn(n)
	t.Logf("\n%s", s)
	mustHave(t, s, "✓ api #31 を merge しました", "worktree ✓", "消した worktree: ~/src/tasknote/.worktrees/feat-due-date ・ この画面はメインの作業ツリーに移りました")
	mustLack(t, s, "#31 の片付け")
}
