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

// What is removed on this computer after a merge (#258, openspec/changes/pr-followup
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

	tCleanNoteOpen = i18n.New("エディターやほかの端末がこの worktree を開いているかは確かめられません",
		"whether an editor or another terminal has this worktree open cannot be told")
	tCleanNoteShell = i18n.New("消したあとも、その中にいたシェルは消えたフォルダに残ります",
		"a shell in it stays in a folder that is gone")
	tCleanNoteWhen = i18n.New("片付けは merge が GitHub で確かめられてから行います。片付けに失敗しても merge は戻しません",
		"the cleanup runs once GitHub confirms the merge; if it fails, the merge is not undone")

	// After the merge.
	tCleaned         = i18n.New("#%d の片付け: %s", "#%d cleaned up: %s")
	tCleanedTree     = i18n.New("worktree", "worktree")
	tCleanedBranch   = i18n.New("ローカルのブランチ", "local branch")
	tCleanedFix      = i18n.New("@f の worktree", "@f's worktree")
	tCleanedOK       = i18n.New("%s ✓ %s", "%s ✓ %s")
	tCleanedKept     = i18n.New("⚠ %s を残しました: %s", "⚠ kept the %s: %s")
	tCleanedFailed   = i18n.New("⚠ %s を消せませんでした", "⚠ could not remove the %s")
	tCleanedHalf     = i18n.New("⚠ %s は途中まで消えて残りました。中を確かめて、手で消してください (%s)", "⚠ the %s was removed only in part; look in it and remove it yourself (%s)")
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

func (m *Model) gotCleaned(msg cleanedMsg) tea.Cmd {
	m.cleaning = false
	var more tea.Cmd
	if m.cleanMore {
		more = m.clean()
	}
	switch {
	case msg.err != nil:
		if m.ctx.Err() == nil {
			m.setErr(msg.err)
		}
		return more
	case len(msg.res.Changes) > 0:
		line, bad := cleanedLine(m.lang, msg.res)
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

// cleanedLine is what a run of the cleanup did, on one line; bad when something was not
// removed.
func cleanedLine(l i18n.Lang, res readmodel.CleanupResult) (line string, bad bool) {
	var out []string
	for _, c := range res.Changes {
		var parts []string
		for _, s := range c.Steps {
			word := map[review.CleanupStep]i18n.Text{review.CleanupWorktree: tCleanedTree, review.CleanupBranch: tCleanedBranch,
				review.CleanupFix: tCleanedFix}[s.Step].In(l)
			switch s.State {
			case review.CleanupDone:
				parts = append(parts, tCleanedOK.F(l, word, s.Shown.String()))
			case review.CleanupKept:
				bad = true
				parts = append(parts, tCleanedKept.F(l, word, s.Why.String()))
			default:
				bad = true
				if s.Half {
					parts = append(parts, tCleanedHalf.F(l, word, s.Shown.String()))
					continue
				}
				parts = append(parts, tCleanedFailed.F(l, word))
			}
		}
		out = append(out, tCleaned.F(l, c.Number, strings.Join(parts, own(" → "))))
	}
	return strings.Join(out, tSep.In(l)), bad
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
		out = []string{rule(tCleanRule.In(l), w)}
	case slices.ContainsFunc(p.Items, func(it readmodel.CleanupItem) bool { return !it.None && it.Step != review.CleanupBranch }):
		out = []string{rule(tCleanNoRule.In(l), w)} // none may be chosen: the rows say why
	default:
		return []string{rule(tCleanNoRule.In(l), w), "   " + tCleanNothing.In(l)}, at
	}
	for i := range p.Items {
		row := ms.cleanRow(l, i, w)
		if i == ms.cur && p.Selectable(i) {
			at = len(out)
			row[0] = selLine(row[0], w, true)
		}
		out = append(out, row...)
	}
	return out, at
}

// cleanRow is row i of the cleanup: its box, what it removes, and under it what was looked
// at or why it cannot be chosen.
func (ms *mergeView) cleanRow(l i18n.Lang, i, w int) []string {
	p := ms.pv.Cleanup
	it := p.Items[i]
	word, ok := tCleanTree, tCleanTreeOK
	switch it.Step {
	case review.CleanupBranch:
		word = tCleanBranch
	case review.CleanupFix:
		word, ok = tCleanFix, tCleanFixOK
	}
	if it.None {
		return []string{stDim.Render(cut(" [ ] "+fit(word.In(l), 26)+tCleanNone.In(l), w))}
	}
	what := it.Shown.String()
	if it.Step == review.CleanupBranch {
		what = tCleanBranchIf.F(l, what)
	}
	var under []string
	if it.Can && it.Step != review.CleanupBranch {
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
		return append([]string{stDim.Render(cut(" [-] "+fit(word.In(l), 26)+it.Shown.String(), w)), stDim.Render(cut("       "+why, w))}, under...)
	}
	box := "[ ] "
	if it.On {
		box = "[✓] "
	}
	return append([]string{" " + box + fit(word.In(l), 26) + stDim.Render(cut(what, w-31))}, under...)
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
		if it.Can && it.Step != review.CleanupBranch {
			out = append(out, tCleanNoteOpen.In(l), tCleanNoteShell.In(l))
			break
		}
	}
	return append(out, tCleanNoteWhen.In(l))
}

// moveClean moves the cursor by d over the rows that may be chosen; false: there is none
// further.
func (ms *mergeView) moveClean(d int) bool {
	p := ms.pv.Cleanup
	if p == nil {
		return false
	}
	for i := ms.cur + d; i >= 0 && i < len(p.Items); i += d {
		if p.Selectable(i) {
			ms.cur, ms.follow = i, true
			return true
		}
	}
	return false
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
	if c.moving || c.typing() {
		return nil
	}
	if in := c.inner; in != nil && in != c.here && in.moveOut {
		in.moveOut = false
		cl, closing := in.opt.Cleanup, c.innerClose
		c.innerClose = nil // (after the cleanup: its store is the screen's)
		cmd := c.leave()
		ctx, gone := c.ctx, tCleanMovedDash.In(c.lang)
		return tea.Batch(cmd, func() tea.Msg {
			cl.Left()
			res, err := cl.Run(ctx, me)
			if closing != nil {
				err = errors.Join(err, closing())
			}
			return movedMsg{res: res, err: err, where: gone}
		})
	}
	if c.here != nil && c.here.moveOut && !c.here.typing() {
		c.moving = true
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
	ctx, cl := c.ctx, mv.Cleanup
	return func() tea.Msg {
		res, err := cl.Run(ctx, me)
		return movedMsg{res: res, err: err, where: where, stayed: mv.Failed != nil, here: true}
	}
}

func (c *CrossModel) gotMoved(msg movedMsg) tea.Cmd {
	c.moved = nil
	if line, bad := cleanedLine(c.lang, msg.res); line != "" {
		c.moved = append(c.moved, movedLine{line, bad})
	}
	c.moved = append(c.moved, movedLine{msg.where, msg.stayed})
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
	for _, s := range c.moved {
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
