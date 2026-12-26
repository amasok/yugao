package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// What is removed on this computer after a merge (#258, openspec/changes/archive/2026-12-23-pr-followup
// design-merge.md 2・3 章): the part of the screen to merge that chooses it, the run after
// the merge (and again while something waits), and the TUI leaving a work tree that is to be
// removed (3.8).

var (
	tCleanRule    = i18n.New("merge したあとの片付け ─ space 入れる/外す", "cleanup after the merge ─ space in/out")
	tCleanNoRule  = i18n.New("merge したあとの片付け", "cleanup after the merge")
	tCleanNothing = i18n.New("片付けるものはありません", "there is nothing to clean up")
	tCleanUnread  = i18n.New("片付けるものを読めなかったので、何も消しません: %s", "could not read what to clean up, so nothing is removed: %s")

	tCleanTree     = i18n.New("worktree を消す", "remove the worktree")
	tCleanBranch   = i18n.New("ローカルのブランチを消す", "delete the local branch")
	tCleanFix      = i18n.New("@f の worktree を消す", "remove @f's worktree")
	tCleanNone     = i18n.New("─ ありません", "─ none")
	tCleanTreeOK   = i18n.New("きれい ・ 未 push のコミットなし ・ 作業中の頼みごとなし", "clean · no commit not pushed · no request being worked on")
	tCleanFixOK    = i18n.New("きれい ・ 作業中の頼みごとなし", "clean · no request being worked on")
	tCleanBranchIf = i18n.New("%s (merge した head のときだけ)", "%s (only at the head merged)")
	tCleanBranchWT = i18n.New("worktree を残すので、ブランチも残します", "it stays with its worktree")
	tCleanIgnored  = i18n.NewN("無視されたファイル %d 個も消えます (%s)", "%d ignored file goes too (%s)", "%d ignored files go too (%s)")
	tCleanCannot   = i18n.New("この行は選べません", "this row cannot be chosen")

	// Of the layers of a stack.
	tCleanCount      = i18n.New(" (%d)", " (%d)")
	tCleanCountOf    = i18n.New(" (%d/%d)", " (%d/%d)")
	tCleanSame       = i18n.New("同じ %d つ", "the same %d")
	tCleanNotChosen  = i18n.New("選んでいません (space で全部選びます)", "not chosen (space chooses all)")
	tCleanLayerStays = i18n.New("#%d は残します: %s", "#%d stays: %s")
	tCleanWhenAll    = i18n.New("・ 片付けは、%d 枚とも merge できてから行います", "· the cleanup runs once all %d are merged")
	tCleanWhenOne    = i18n.New("・ 片付けは、merge できてから行います", "· the cleanup runs once it is merged")
	tCleanNoUndo     = i18n.New("・ 片付けに失敗しても merge は戻しません", "· if the cleanup fails, the merge is not undone")
	tCleanUpper      = i18n.New("・ %s は #%d の base なので、GitHub のブランチは base が %s に変わってから、手元のブランチは b のあとに消します (merge から 10 分を過ぎたら、一覧の ⚠ の行の X で)",
		"· %s is the base of #%d: GitHub's branch goes once that base is %s, and the one here after b (past 10 minutes from the merge, by X on the list's ⚠ row)")
	tCleanNote = i18n.New("・ %s", "· %s")

	tCleanGH      = i18n.New("GitHub のブランチを消す", "delete GitHub's branch")
	tCleanGHIf    = i18n.New("%s (リポジトリの設定: 自動では消さない)", "%s (the repository's setting: not deleted by itself)")
	tCleanBase    = i18n.New("%s を早送りする", "fast-forward %s")
	tCleanBaseAny = i18n.New("base を早送りする", "fast-forward the base")
	tCleanBaseAt  = i18n.New("%s (%s を開いている所、きれい)", "%s (where %s is open, clean)")
	tCleanBaseIn  = i18n.New("%s (きれい)", "%s (clean)")
	tCleanBaseNo  = i18n.New("(開いている作業ツリーなし。ブランチだけ進めます)", "(not checked out: only the branch moves)")
	tCleanFrom    = i18n.New("取り先 %s ・ merge のコミットまで ・ フックは動かしません", "from %s · up to the merge's commit · no hooks run")

	tCleanNoteOpen = i18n.New("エディターやほかの端末がこの worktree を開いているかは確かめられません",
		"whether an editor or another terminal has this worktree open cannot be told")
	tCleanNoteShell = i18n.New("消したあとも、その中にいたシェルは消えたフォルダに残ります",
		"a shell in it stays in a folder that is gone")
	tCleanNoteWhen = i18n.New("片付けは merge が GitHub で確かめられてから行います。片付けに失敗しても merge は戻しません",
		"the cleanup runs once GitHub confirms the merge; if it fails, the merge is not undone")

	// After the merge.
	tCleanMoving     = i18n.New("片付けのため、この画面を消す worktree から移します", "leaving the worktree that is to be removed")
	tCleanMovedMain  = i18n.New("この画面はメインの作業ツリーに移りました", "this screen moved to the main work tree")
	tCleanMovedDash  = i18n.New("この画面はダッシュボードに戻りました", "this screen went back to the dashboard")
	tCleanMoveFailed = i18n.New("⚠ メインの作業ツリーに移れなかったので、worktree を残しました: %s", "⚠ could not move to the main work tree, so the worktree is kept: %s")
)

// ErrMove is RunCross's end when the repository's work tree the TUI started in is to be
// removed after a merge: cmd/yugao opens the TUI again elsewhere (CrossOptions.Moved).
var ErrMove = errors.New("tui: leave the work tree")

// Moved is what the TUI opened elsewhere goes on with: the cleanup of the screen it came
// from.
type Moved struct {
	// Cleanup is the screen's that was left; Left was called on it.
	Cleanup Cleaner
	// Failed is why the TUI could not be opened elsewhere (nil: it was).
	Failed error
	// card is the merge's, shown on the dashboard again (dash_merged.go; nil: none).
	card *mergeCard
	// retry is what the user said yes to (X) before it could go (nil: none).
	retry *readmodel.RetryPlan
}

// Leaving is what the TUI opened elsewhere goes on with, after RunCross ended with ErrMove:
// once, as the same place may be shown again when it could not be left.
func (h *HereRepo) Leaving() *Moved {
	mv := &Moved{Cleanup: h.Options.Cleanup, card: h.card, retry: h.retry}
	h.card, h.retry = nil, nil
	return mv
}

// cleanAgain is how often what is left to clean up is looked at again.
const cleanAgain = time.Minute

type (
	cleanedMsg struct {
		res readmodel.CleanupResult
		err error
	}
	cleanTickMsg struct{}
)

// clean runs the cleanup of the merges just made (and of those a process that stopped left).
func (m *Model) clean() tea.Cmd {
	if m.opt.Cleanup == nil {
		return nil
	}
	if m.cleaning {
		m.cleanMore = true // that run may have read the store before what is asked for now
		return nil
	}
	m.cleaning = true
	m.cleanMore = false
	c := m.opt.Cleanup
	return func() tea.Msg {
		res, err := c.Run(m.ctx, me)
		return cleanedMsg{res: res, err: err}
	}
}

func (msg cleanedMsg) apply(m *Model) tea.Cmd { return m.gotCleaned(msg) }

func (cleanTickMsg) apply(m *Model) tea.Cmd { return tea.Batch(m.clean(), m.cleanTick()) }

func (m *Model) gotCleaned(msg cleanedMsg) tea.Cmd {
	m.cleaning = false
	var more tea.Cmd
	if m.cleanMore {
		more = m.clean()
	}
	res := msg.res.WithBranches(m.branches)
	m.branches = nil
	m.cleaned = append(m.cleaned, res.Changes...)
	if len(res.Changes) > 0 {
		line, bad := res.Line(m.lang)
		m.setStatus(line)
		m.isErr = bad
	}
	if msg.res.Move {
		// The cross-repo view leaves once nothing is being typed or sent (moveDue).
		m.moveOut = true
		if m.status == "" {
			m.setStatus(tCleanMoving.In(m.lang))
		}
	}
	if msg.err != nil && m.ctx.Err() == nil {
		m.setErr(msg.err)
	}
	return more
}

// cleanTick has the cleanup looked at again in a minute, as long as the repository is open:
// what a run left, and what another process (one that stopped, the browser's) did (3.7).
func (m *Model) cleanTick() tea.Cmd {
	if m.opt.Cleanup == nil || m.opt.Poll < 0 {
		return nil
	}
	return tea.Tick(cleanAgain, func(time.Time) tea.Msg { return cleanTickMsg{} })
}

// cleanLines are the part of the screen to merge that chooses the cleanup, and the line of
// the row under the cursor in it (-1 none).
func (ms *mergeView) cleanLines(l i18n.Lang, w int) (out []string, at int) {
	at = -1
	p := ms.pv.Cleanup
	switch {
	case ms.cleanErr != nil:
		return append([]string{rule(tCleanNoRule.In(l), w)}, wrap(stWarn.Render(tCleanUnread.F(l, oneLine(readmodel.MessageText(l, ms.cleanErr)))), "   ", w)...), at
	case p == nil:
		return nil, at
	case p.Any():
		out = []string{cut(rule(tCleanRule.In(l), w), w)}
	case slices.ContainsFunc(p.Items, func(it readmodel.CleanupItem) bool { return !it.None && it.Step != review.CleanupBranch }):
		out = []string{rule(tCleanNoRule.In(l), w)} // none may be chosen: the rows say why
	default:
		return []string{rule(tCleanNoRule.In(l), w), "   " + tCleanNothing.In(l)}, at
	}
	for i, x := range p.Lines() {
		first := p.Items[x.At[0]]
		if x.Step == review.CleanupFix && first.Layer > 0 && !slices.ContainsFunc(x.At, func(i int) bool { return !p.Items[i].None }) {
			continue // (few layers have one: not said of a stack that has none)
		}
		row := ms.cleanRow(l, x.At[0], w)
		if first.Layer > 0 {
			row = ms.cleanLayersRow(l, x, w)
		}
		if i == ms.cur && p.LineCan(x) {
			at = len(out)
			row[0] = selLine(row[0], w, true)
		}
		out = append(out, row...)
	}
	return out, at
}

// cleanLayersW is the width of a row's words of the layers of a stack: with how many.
const cleanLayersW = 30

// cleanLayersRow is row x of the cleanup of a stack's layers (openspec/changes/archive/2026-12-25-stacked-prs
// design-tui.md 9 章): what goes of every layer, chosen together, and under it what stays
// and why, by its layer's number.
func (ms *mergeView) cleanLayersRow(l i18n.Lang, x readmodel.CleanupLine, w int) []string {
	p := ms.pv.Cleanup
	word := map[review.CleanupStep]i18n.Text{review.CleanupWorktree: tCleanTree, review.CleanupBranch: tCleanBranch,
		review.CleanupGHBranch: tCleanGH, review.CleanupFix: tCleanFix}[x.Step].In(l)
	on, of := p.LineOn(x)
	var names, under []string
	some := false // of them all: there is one to say something of
	for _, i := range x.At {
		it := p.Items[i]
		some = some || !it.None
		// Those that go, or, with none chosen, those that may.
		if p.Selectable(i) && (it.On || on == 0) {
			names = append(names, cleanName(it))
		}
		why := ""
		switch {
		case it.None:
		case !it.Can:
			why = it.Why.String()
		case p.WithWorktree(i):
			why = tCleanBranchWT.In(l)
		case !it.On && on > 0:
			why = tCleanNotChosen.In(l)
		}
		if why != "" {
			under = append(under, wrap(stDim.Render(tCleanLayerStays.F(l, it.Number, why)), "       ", w)...)
		}
		if n := it.Ignored.Count; n > 0 && it.Can {
			under = append(under, wrap(stWarn.Render(tMergeStackWarn.F(l, it.Number, tCleanIgnored.N(l, n, n, cleanNames(l, it.Names, n)))), "       ", w)...)
		}
	}
	if !some {
		return []string{stDim.Render(cut(" [ ] "+fit(word, cleanLayersW)+tCleanNone.In(l), w))}
	}
	if of == 0 {
		return append([]string{stDim.Render(cut(" [-] "+word, w))}, under...)
	}
	box, count := "[ ] ", tCleanCount.F(l, of)
	switch {
	case on == of:
		box = "[✓] "
	case on > 0:
		box, count = "[~] ", tCleanCountOf.F(l, on, of)
	}
	what := strings.Join(names, tSep.In(l))
	if x.Step == review.CleanupGHBranch && len(names) > 1 && slices.Equal(names, ms.branchNames()) {
		what = tCleanSame.F(l, len(names))
	}
	row := " " + box + fit(word+count, cleanLayersW)
	if cellWidth(row)+cellWidth(what) > w {
		// What is removed is always said whole.
		return append(append([]string{row}, wrap(stDim.Render(what), "       ", w)...), under...)
	}
	return append([]string{row + stDim.Render(what)}, under...)
}

// cleanName is what item it, of a stack's layer, is shown by: a worktree by its folder.
func cleanName(it readmodel.CleanupItem) string {
	s := it.Shown.String()
	if it.Step == review.CleanupWorktree || it.Step == review.CleanupFix {
		s = folderOf(s)
	}
	return oneLine(s)
}

// folderOf is the last part of path p.
func folderOf(p string) string { return p[strings.LastIndexAny(p, `/\`)+1:] }

// branchNames are the local branches of the stack's layers that are chosen.
func (ms *mergeView) branchNames() (out []string) {
	for i, it := range ms.pv.Cleanup.Items {
		if it.Step == review.CleanupBranch && ms.pv.Cleanup.Chosen(i) {
			out = append(out, cleanName(it))
		}
	}
	return out
}

// cleanRow is row i of the cleanup: its box, what it removes, and under it what was looked
// at or why it cannot be chosen.
func (ms *mergeView) cleanRow(l i18n.Lang, i, w int) []string {
	p := ms.pv.Cleanup
	it := p.Items[i]
	col := 26
	if ms.pv.Stack != nil {
		col = cleanLayersW
	}
	word, ok := tCleanTree.In(l), tCleanTreeOK
	what, shown := it.Shown.String(), it.Shown.String()
	switch it.Step {
	case review.CleanupBranch:
		word, what = tCleanBranch.In(l), tCleanBranchIf.F(l, what)
	case review.CleanupGHBranch:
		word, what = tCleanGH.In(l), tCleanGHIf.F(l, what)
	case review.CleanupBase:
		base := oneLine(termsafe.VisibleText(it.Branch))
		if word = tCleanBase.F(l, base); cellWidth(word) > 25 {
			word = tCleanBaseAny.In(l) // (the screen has its name above)
		}
		switch {
		case it.Path == "":
			what = tCleanBaseNo.In(l)
		case ms.pv.Stack != nil: // (its words are wider: what is clean would be cut)
			what = tCleanBaseIn.F(l, what)
		default:
			what = tCleanBaseAt.F(l, what, base)
		}
	case review.CleanupFix:
		word, ok = tCleanFix.In(l), tCleanFixOK
	}
	if it.None {
		return []string{stDim.Render(cut(" [ ] "+fit(word, col)+tCleanNone.In(l), w))}
	}
	var under []string
	if it.Step == review.CleanupBase {
		if it.URL != "" {
			under = append(under, stDim.Render(cut("       "+tCleanFrom.F(l, oneLine(it.URL)), w)))
		}
		for _, r := range it.Runs {
			under = append(under, "    "+ffRunLine(l, r, w-4))
		}
		if it.MoreRuns > 0 {
			under = append(under, stDim.Render(cut("    "+tPubMore.F(l, it.MoreRuns), w)))
		}
	}
	if it.Can && (it.Step == review.CleanupWorktree || it.Step == review.CleanupFix) {
		under = append(under, stDim.Render(cut("       "+ok.In(l), w)))
		if n := it.Ignored.Count; n > 0 {
			under = append(under, stWarn.Render(cut("       ⚠ "+tCleanIgnored.N(l, n, n, cleanNames(l, it.Names, n)), w)))
		}
	}
	if !p.Selectable(i) {
		why := it.Why.String()
		if it.Can {
			why = tCleanBranchWT.In(l)
		}
		return append([]string{stDim.Render(cut(" [-] "+fit(word, col)+shown, w)), stDim.Render(cut("       "+why, w))}, under...)
	}
	box := "[ ] "
	if it.On {
		box = "[✓] "
	}
	return append([]string{" " + box + fit(word, col) + stDim.Render(cut(what, w-col-5))}, under...)
}

// cleanNames are the first of the ignored files' names.
func cleanNames(l i18n.Lang, names []termsafe.Text, n int) string {
	s := make([]string, len(names))
	for i, x := range names {
		s[i] = x.String()
	}
	return readmodel.CleanupNames(l, s, n)
}

// cleanNotes are the notes of the cleanup.
func (ms *mergeView) cleanNotes(l i18n.Lang) []string {
	p := ms.pv.Cleanup
	if !p.Any() {
		return nil
	}
	var out []string
	for _, it := range p.Items {
		if it.Can && it.Layer <= p.In && (it.Step == review.CleanupWorktree || it.Step == review.CleanupFix) {
			out = append(out, tCleanNoteOpen.In(l), tCleanNoteShell.In(l))
			break
		}
	}
	if ms.pv.Stack == nil {
		return append(out, tCleanNoteWhen.In(l))
	}
	for i := range out {
		out[i] = tCleanNote.F(l, out[i])
	}
	when := tCleanWhenOne.In(l)
	in, stay := ms.layers()
	if len(in) > 1 {
		when = tCleanWhenAll.F(l, len(in))
	}
	out = append([]string{when, tCleanNoUndo.In(l)}, out...)
	for i, it := range p.Items {
		if len(stay) > 0 && it.Layer == len(in) && (it.Step == review.CleanupBranch || it.Step == review.CleanupGHBranch) && p.Chosen(i) {
			return append(out, tCleanUpper.F(l, oneLine(in[len(in)-1].Head), stay[0].Number, oneLine(ms.pv.Base)))
		}
	}
	return out
}

// moveClean moves the cursor by d over the rows that may be chosen; false: there is none
// further.
func (ms *mergeView) moveClean(d int) bool {
	p := ms.pv.Cleanup
	ls := p.Lines()
	for i := ms.cur + d; i >= 0 && i < len(ls); i += d {
		if p.LineCan(ls[i]) {
			ms.cur, ms.follow = i, true
			return true
		}
	}
	return false
}

// cleanAt is the row under the cursor; false: none that may be chosen is.
func (ms *mergeView) cleanAt() (readmodel.CleanupLine, bool) {
	p := ms.pv.Cleanup
	ls := p.Lines()
	if ms.cur < 0 || ms.cur >= len(ls) || !p.LineCan(ls[ms.cur]) {
		return readmodel.CleanupLine{}, false
	}
	return ls[ms.cur], true
}

// firstClean puts the cursor on the first row that may be chosen.
func (ms *mergeView) firstClean() {
	ms.cur = -1
	ms.moveClean(1)
	ms.follow = false
}

// moveDue goes to another place when a work tree the TUI has open is to be removed, as soon
// as nothing is typed, asked or sent (design-merge.md 3.8): from a repository gone into,
// back to the dashboard, and its cleanup goes on; from the one started in, the program ends
// with ErrMove for cmd/yugao to open the TUI elsewhere.
func (c *CrossModel) moveDue() tea.Cmd {
	if c.after.moving || c.typing() {
		return nil
	}
	if in := c.inner; in != nil && in != c.here && in.moveOut {
		in.moveOut = false
		cl, closing := in.opt.Cleanup, c.into.close
		c.into.close = nil // (after the cleanup: its store is the screen's)
		cmd := c.leave()
		ctx, gone := c.ctx, tCleanMovedDash.In(c.lang)
		return tea.Batch(cmd, c.track(func() tea.Msg {
			cl.Left()
			res, err := cl.Run(ctx, me)
			if closing != nil {
				err = errors.Join(err, closing())
			}
			return movedMsg{res: res, err: err, where: gone}
		}))
	}
	if c.here != nil && c.here.moveOut && !c.here.typing() {
		c.after.moving = true
		c.takeCard(c.here)
		c.opt.Here.card = c.after.card
		return tea.Quit
	}
	return nil
}

// movedMsg is how the cleanup went after the TUI left the work tree; where: what is said of
// where it is now.
type movedMsg struct {
	res   readmodel.CleanupResult
	err   error
	where string
	// stayed: where says that it could not leave.
	stayed bool
	here   bool // the TUI was opened again: its own screen's cleanup was held till now
}

// movedLine is a line said after the TUI left a work tree; bad: something was kept.
type movedLine struct {
	text string
	bad  bool
}

// goOn goes on with the cleanup of the screen the TUI came from (CrossOptions.Moved).
func (c *CrossModel) goOn() tea.Cmd {
	mv := c.opt.Moved
	if mv == nil {
		return nil
	}
	where := tCleanMovedMain.In(c.lang)
	switch {
	case mv.Failed != nil:
		where = tCleanMoveFailed.F(c.lang, oneLine(readmodel.MessageText(c.lang, mv.Failed)))
	case c.opt.Here == nil:
		where = tCleanMovedDash.In(c.lang)
	}
	if mv.card != nil {
		mv.card.at = c.opt.Now()
		c.after.card = mv.card
	}
	if mv.card != nil || mv.retry != nil {
		c.toDashMine()
	}
	ctx, cl := c.ctx, mv.Cleanup
	return c.track(func() tea.Msg {
		res, err := cl.Run(ctx, me)
		if mv.retry != nil && ctx.Err() == nil {
			again, rerr := cl.RetryCleanup(ctx, me, *mv.retry)
			res.Changes, err = append(res.Changes, again.Changes...), errors.Join(err, rerr)
		}
		return movedMsg{res: res, err: err, where: where, stayed: mv.Failed != nil, here: true}
	})
}

func (c *CrossModel) gotMoved(msg movedMsg) tea.Cmd {
	c.after.said = nil
	res, said := msg.res, false
	res.Changes = nil
	for _, ch := range msg.res.Changes {
		c.after.noteLeft(ch)
		if c.after.card.note(ch, c.opt.Now()) {
			said = true // on the card
		} else {
			res.Changes = append(res.Changes, ch)
		}
	}
	if line, bad := res.Line(c.lang); line != "" {
		c.after.said = append(c.after.said, movedLine{line, bad})
	}
	if said && !msg.stayed {
		c.after.card.where = msg.where
	} else {
		c.after.said = append(c.after.said, movedLine{msg.where, msg.stayed})
	}
	if msg.err != nil && c.ctx.Err() == nil {
		c.setErr(msg.err)
	}
	if msg.here && c.here != nil {
		return c.wrapHere(c.here.clean())
	}
	return nil
}

// movedLines are the lines on top of the dashboard after the TUI left a work tree, till a
// repository is gone into.
func (c *CrossModel) movedLines(w int) []string {
	var out []string
	for _, s := range c.after.said {
		st := stAdd
		if s.bad {
			st = stWarn
		}
		out = append(out, st.Render(cut(" "+oneLine(s.text), w)))
	}
	return out
}

// prepareClean is what may be removed after the merge pv shows (nil without a cleanup).
func (m *Model) prepareClean(ctx context.Context, pv readmodel.MergePreview) (*readmodel.CleanupPlan, error) {
	if m.opt.Cleanup == nil {
		return nil, nil
	}
	return m.opt.Cleanup.Prepare(ctx, me, pv)
}
