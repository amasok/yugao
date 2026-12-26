package tui

import (
	"context"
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
)

// The cleanup after the merge of a stack, and what is said after it (openspec/changes/archive/
// 2026-12-25-stacked-prs design-tui.md 2.2・9 章, tasks.md 8b.1・8b.2).

// chosen are the items of the open screen's cleanup to be done, as step:layer.
func chosen(m *Model) string {
	var out []string
	p := viewOf[*mergeView](m).pv.Cleanup
	for i, it := range p.Items {
		if p.Chosen(i) {
			out = append(out, string(it.Step)+":"+itoa(it.Layer))
		}
	}
	return strings.Join(out, " ")
}

// space chooses a step of every layer that goes in, together; a layer put in later comes
// with what its row says, and one that stays has nothing cleaned up.
func TestMergeStackCleanupKeys(t *testing.T) {
	t.Parallel()
	m := stackMergeModel(t, 120, &stackRec{})
	press := func(want string, keys ...string) {
		t.Helper()
		for _, k := range keys {
			m.Update(keyMsg(k))
		}
		if got := chosen(m); got != want {
			t.Errorf("%v: %q, want %q", keys, got, want)
		}
	}
	const rest = "gh_branch:1 gh_branch:2 base:0"
	press("worktree:1 worktree:2 branch:1 branch:2 " + rest)
	press(rest, "space") // the branches stay with their worktrees
	press("worktree:1 worktree:2 branch:1 branch:2 "+rest, "space")
	press("worktree:1 worktree:2 "+rest, "j", "space")
	press("worktree:1 gh_branch:1 base:0", "J")
	// (put out and in again, the worktrees are those that went in then; the branches are out)
	press("worktree:1 worktree:2 gh_branch:1 gh_branch:2 gh_branch:3 base:0", "K", "K")
	hasNoneOf(t, screenOf(m), "の base なので")
	hasAllOf(t, screenOf(m), "[~] worktree を消す (2/3)", "#368 は残します: 選んでいません")
	press("worktree:1 worktree:2 gh_branch:1 gh_branch:2 gh_branch:3", "j", "j", "space")
}

// What stays is said by its layer's number with why; the rest can be chosen.
func TestMergeStackCleanupKept(t *testing.T) {
	t.Parallel()
	p := stackPlan()
	p.Items[0].Can, p.Items[0].On = false, false
	p.Items[0].Why = readmodel.CleanupWhy(i18n.Ja, review.KeptDirty, review.WorktreeCheck{Names: []string{"notes.md"}, Count: 1})
	p.Items[1].On, p.Items[1].Ignored.Count, p.Items[1].Names = true, 3, nil
	ms := &mergeView{pv: stackPV("chg_x")}
	ms.pv.Cleanup = p
	ms.firstClean()
	s := ansi.Strip(strings.Join(stackText(ms, i18n.Ja, 80), "\n"))
	t.Logf("\n%s", s)
	hasAllOf(t, s, "[✓] worktree を消す (1)", "#364 は残します: まだコミットしていない変更が 1 ファイル (notes.md)", "⚠ #366: 無視されたファイル 3 個も消えます",
		"[✓] ローカルのブランチを消す (1)", "#364 は残します: worktree を残すので", "[✓] GitHub のブランチを消す (2)")
	hasNoneOf(t, s, "feat-due-type ・")
	// Of three not all chosen: how many, and which not.
	ms = &mergeView{pv: stackPV("chg_x")}
	ms.pv.Cleanup = stackPlan()
	ms.pv.Cleanup.Items[0].On = false
	s = ansi.Strip(strings.Join(stackText(ms, i18n.Ja, 80), "\n"))
	hasAllOf(t, s, "[~] worktree を消す (1/2)", "#364 は残します: 選んでいません")
	// Not read: said, and nothing chosen.
	m := &mergeView{pv: stackPV("chg_x"), cleanErr: context.DeadlineExceeded}
	hasAllOf(t, ansi.Strip(strings.Join(stackText(m, i18n.Ja, 80), "\n")), "何も消しません", "worktree とローカルのブランチは残します")
}

// syncRec notes the changes read again.
type syncRec struct {
	noAutoLink
	ids []string
}

func (s *syncRec) SyncPR(_ context.Context, _ actor.Actor, id string, _ app.SyncOptions) (readmodel.SyncResult, error) {
	s.ids = append(s.ids, id)
	return readmodel.SyncResult{}, nil
}

// After GitHub merged: the branches on GitHub are sent for, the layer left is read again,
// and the topmost's branch sent for after that; then nothing more is.
func TestMergeStackSendsTheBranches(t *testing.T) {
	t.Parallel()
	rec := &stackRec{follows: []readmodel.SendResult{bothIn}, sends: []readmodel.SendResult{atIt, {BranchWaits: true},
		{Branches: []readmodel.CleanupChange{{ChangeID: "chg_x", Number: 366, Steps: []readmodel.CleanupDone{{Step: review.CleanupGHBranch, State: review.CleanupDone, Shown: "feat/due-sort"}}}}}}}
	m := stackMergeModel(t, 120, rec)
	id := m.changeID
	in := bothIn
	in.Made = slices.Clone(in.Made)
	in.Made[1].ChangeID = id
	rec.follows[0] = in
	sync := &syncRec{}
	m.opt.Sync = sync
	_, cmd := m.Update(keyMsg("y"))
	rec.settle(m, cmd)
	if !slices.Equal(sync.ids, []string{"chg_368"}) || rec.sent != 3 || m.branchWaits {
		t.Errorf("synced %v, sent %d times, waits %v", sync.ids, rec.sent, m.branchWaits)
	}
	if k := m.card; k == nil || k.from != id || len(k.made) != 2 || len(k.left) != 1 {
		t.Fatalf("card %+v", k)
	}
}

func stackCard(now time.Time) *mergeCard {
	pv := stackPV("chg_x")
	pv.Cleanup = stackPlan()
	s := sentOf(pv)
	made := func(i, n int) readmodel.MergeMade {
		return readmodel.MergeMade{ChangeID: s.goes[i], Number: n, Base: "main", Method: "squash", Commit: "3e8a1f0aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	}
	return &mergeCard{from: "chg_x", made: []readmodel.MergeMade{made(0, 364), made(1, 366)}, left: s.left, steps: s.steps, repo: "tasknote", at: now}
}

// Only a part of the layers went in: nothing is cleaned up, and the card waits for nothing.
func TestMergeCardOfAHalf(t *testing.T) {
	t.Parallel()
	m := stackMergeModel(t, 120, &stackRec{})
	pv := stackPV("chg_x")
	pv.Cleanup = stackPlan()
	for n, steps := range map[int]bool{1: false, 2: true} {
		m.merged = sentOf(pv)
		var res readmodel.SendResult
		for _, id := range m.merged.goes[:n] {
			res.Made = append(res.Made, readmodel.MergeMade{ChangeID: id, Number: 364, Base: "main"})
		}
		if m.cardOf(res); m.card == nil || len(m.card.steps) > 0 != steps {
			t.Errorf("%d went in: %+v", n, m.card)
		}
	}
}

// The card of a stack's merge: both numbers, the steps of the layers as one, what is left,
// and that GitHub moved it once that was read.
func TestMergeCardOfAStack(t *testing.T) {
	t.Parallel()
	left := xrow("tasknote", "chg_368", "user")
	left.State, left.PRNumber, left.Base = "published", 368, "feat/due-sort"
	c := mergedModel(t, reposOpts(), 120)
	cr := c.repos["tasknote"]
	cr.Rows = []readmodel.CrossRow{left}
	c.repos["tasknote"] = cr
	c.after.card = stackCard(c.opt.Now())
	done := func(id string, steps ...review.CleanupStep) {
		ch := readmodel.CleanupChange{ChangeID: review.ChangeID(id)}
		for _, s := range steps {
			d := readmodel.CleanupDone{Step: s, State: review.CleanupDone}
			if s == review.CleanupWorktree {
				d.Shown = "~/src/tasknote/.worktrees/x"
			}
			ch.Steps = append(ch.Steps, d)
		}
		c.after.card.note(ch, c.opt.Now())
	}
	s := drawn(c)
	mustHave(t, s, "✓ tasknote #364 と #366 を merge しました (squash → main 3e8a1f0)", "変更を 2 つ閉じました", "残り 1 枚: #368",
		"merge ✓ → GitHub のブランチ … → main を早送り … → worktree … → ローカルのブランチ …", "片付けています…")
	mustLack(t, s, "積み直しました")
	done("chg_364", review.CleanupGHBranch, review.CleanupWorktree, review.CleanupBranch)
	mustHave(t, drawn(c), "GitHub のブランチ …", "worktree …") // the other layer's is not done
	done("chg_x", review.CleanupWorktree, review.CleanupBase)
	mustHave(t, drawn(c), "main を早送り ✓ → worktree ✓ → ローカルのブランチ …", "#368 の base でなくなってから消します")
	left.BaseMoved = &readmodel.BaseMoved{From: "feat/due-sort", To: "main"}
	cr.Rows = []readmodel.CrossRow{left}
	c.repos["tasknote"] = cr
	done("chg_x", review.CleanupGHBranch, review.CleanupBranch)
	s = drawn(c)
	t.Logf("\n%s", s)
	mustHave(t, s, "残り 1 枚: #368 ・ GitHub が main の上に積み直しました", "merge ✓ → GitHub のブランチ ✓ → main を早送り ✓ → worktree ✓ → ローカルのブランチ ✓")

	// One layer's trouble is said with its number, and is the step's.
	c.after.card = stackCard(c.opt.Now())
	c.after.card.note(readmodel.CleanupChange{ChangeID: "chg_364", Steps: []readmodel.CleanupDone{{Step: review.CleanupWorktree, State: review.CleanupKept, Reason: review.KeptDirty, Why: "notes.md"}}}, c.opt.Now())
	done("chg_x", review.CleanupWorktree)
	mustHave(t, drawn(c), "worktree ─ 残した", "#364: ⚠ worktree を残しました: notes.md")
}

// A repository left while GitHub merges: once merged, the layer left is read again, the
// branches are deleted, and the cleanup runs with its work tree no longer open; its store
// is closed after them all.
func TestLeaveCleansUpAfterTheMerge(t *testing.T) {
	t.Parallel()
	h := newHere(t, true)
	c := h.c
	rec := &stackRec{follows: []readmodel.SendResult{bothIn}}
	res := cleanedResult()
	res.Changes[0].Number = 364
	cl, sync := &fakeCleaner{results: []readmodel.CleanupResult{res}}, &syncRec{}
	in := New(context.Background(), Options{Query: h.q, Review: noWrites{}, Publish: rec, Cleanup: cl, Sync: sync, Scope: "octo/hello", Poll: -1, SyncPoll: -1})
	pv := stackPV("chg_x")
	pv.Cleanup = stackPlan()
	in.merged, in.following = sentOf(pv), true
	closed := ""
	c.inner, c.into.cancel, c.into.close = in, func() {}, func() error { closed = cl.said(); return nil }
	runAll(c, c.backOut())
	if closed != "left run" || rec.sent != 1 || !slices.Equal(sync.ids, []string{"chg_368"}) {
		t.Errorf("closed after %q, sent %d, synced %v", closed, rec.sent, sync.ids)
	}
	if !strings.Contains(c.status, "#364 と #366 を merge しました ・ 残り 1 枚: #368") || len(c.after.said) != 1 || !strings.Contains(c.after.said[0].text, "worktree ✓") {
		t.Errorf("%q, %+v", c.status, c.after.said)
	}
}

// The dashboard after it (the design's 2.2): the layer left marked, the merged ones faint
// under it in the same stack.
func TestDashAfterAStacksMerge(t *testing.T) {
	t.Parallel()
	entry := func(id string, n int, head, base, state string) readmodel.StackEntry {
		return readmodel.StackEntry{Mine: true, Title: "題 " + head, PRState: state, Node: review.StackNode{ChangeID: id, Number: n, Head: head, Base: base}}
	}
	ids := []string{"chg_00000000000000000000000364", "chg_00000000000000000000000366", "chg_00000000000000000000000368"}
	merged := func(i, n int, head string) readmodel.MergedRow {
		r := mergedRow31(0)
		r.ChangeID, r.PRNumber, r.Head, r.Title = ids[i], n, "", "題"
		return r
	}
	left := xrow("tasknote", ids[2], "user")
	left.State, left.PRNumber, left.PRState, left.Title = "published", 368, review.PROpen, "一覧に期限の列を出す"
	left.BaseMoved = &readmodel.BaseMoved{From: "c", To: "main"}
	tn := okRepo("tasknote", left)
	tn.Merged = []readmodel.MergedRow{merged(0, 364, "a"), merged(1, 366, "b")}
	e := entry(ids[2], 368, "c", "b", review.PROpen)
	e.BaseMoved = true
	tn.StackEntries = []readmodel.StackEntry{e, entry(ids[0], 364, "a", "main", review.PRMerged), entry(ids[1], 366, "b", "a", review.PRMerged)}
	c := startModel(t, reposOpts(), 120, 30, regOf("tasknote"), map[string]readmodel.CrossRepo{"tasknote": tn})
	giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow}})
	rpress(c, "2")
	c.after.card = stackCard(c.opt.Now())
	s := drawn(c)
	t.Logf("\n%s", s)
	mustHave(t, s, "┌ #368", "└ #364", "⚠ base")
	if strings.Count(s, "✓ merge 済み (") < 2 {
		t.Errorf("the merged layers are not there:\n%s", s)
	}
}
