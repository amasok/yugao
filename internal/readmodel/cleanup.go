package readmodel

import (
	"slices"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// CleanupPlan is the part of the screen to merge that says what is cleaned up afterwards
// (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 2 章): the TUI's and the page's of
// yugao web, never in JSON for others (it has local paths).
type CleanupPlan struct {
	// Items are in the order the screen shows them (design-merge.md 2 章); the approval's
	// payload has the order they are done in (outbox.MergeCleanup.Steps).
	// Of a stack's merge they are every layer's that may go in (CleanupItem.Layer), those of
	// one step together.
	Items []CleanupItem
	// In is how many layers go in, of a stack's merge (MergeStack.Merging, which
	// MergePreview.SetMerging moves with it): nothing of those above is cleaned up.
	In int
	// Unread is why what may be cleaned up was not read (the page of yugao web's, which has
	// no items then): nothing is removed.
	Unread termsafe.Text
}

// CleanupItem is one step on the screen.
type CleanupItem struct {
	Step review.CleanupStep
	// Layer is the place from the bottom (1 is the lowest) of the layer it is of, and Number
	// its pull request's: 0 for a merge of one, and for the base, which all the layers move.
	Layer, Number int
	// Path is the worktree's real path, as the approval signs it ("" for the branch), and
	// Shown the same to show (under ~, terminal-safe).
	Path  string
	Shown termsafe.Text
	// Branch is the branch as git has it (what the approval signs).
	Branch string
	None   bool // there is none to remove
	Can    bool // it may be chosen
	On     bool // chosen
	// Why is why it may not be.
	Why termsafe.Text
	// Ignored are the ignored files that go with the worktree, and Names the first of them
	// to show.
	Ignored review.IgnoredFiles
	Names   []termsafe.Text
	// Base is the base's fast-forward as the approval signs it (that step only), and URL,
	// Runs and MoreRuns the way to GitHub to show, as the fast-forward's screen does.
	Base     *outbox.CleanupBase
	URL      termsafe.Text
	Runs     []FFRun
	MoreRuns int
}

// ByRepoSettings reports whether what it does goes by git settings set inside the
// repository, which an agent in a sandbox may write.
func (it CleanupItem) ByRepoSettings() bool {
	return slices.ContainsFunc(it.Runs, func(r FFRun) bool { return r.InRepo && r.Use == string(outbox.FFPinned) })
}

// treeOf is the worktree of the layer item i is of (nil when it has none).
func (p *CleanupPlan) treeOf(i int) *CleanupItem {
	for j := range p.Items {
		if p.Items[j].Step == review.CleanupWorktree && p.Items[j].Layer == p.Items[i].Layer {
			return &p.Items[j]
		}
	}
	return nil
}

// Selectable reports whether item i may be chosen now: its layer goes in, and the branch
// waits for its worktree, which stays checked out on it unless it goes too.
func (p *CleanupPlan) Selectable(i int) bool {
	return p != nil && i >= 0 && i < len(p.Items) && p.Items[i].Can && p.Items[i].Layer <= p.In && !p.WithWorktree(i)
}

// WithWorktree reports whether item i is the branch of a worktree that is not to be
// removed: it stays with it.
func (p *CleanupPlan) WithWorktree(i int) bool {
	if p.Items[i].Step != review.CleanupBranch {
		return false
	}
	w := p.treeOf(i)
	return w != nil && !w.None && !(w.Can && w.On)
}

// Any reports whether an item may be chosen (the branch too, once its worktree is).
func (p *CleanupPlan) Any() bool {
	if p == nil {
		return false
	}
	for i, it := range p.Items {
		if !it.Can || it.Layer > p.In {
			continue
		}
		if w := p.treeOf(i); it.Step != review.CleanupBranch || w == nil || w.None || w.Can {
			return true
		}
	}
	return false
}

// Toggle chooses item i, or no longer.
func (p *CleanupPlan) Toggle(i int) {
	if p.Selectable(i) {
		p.Items[i].On = !p.Items[i].On
	}
}

// Chosen reports whether item i is to be done.
func (p *CleanupPlan) Chosen(i int) bool { return p.Selectable(i) && p.Items[i].On }

// CleanupLine is a row of the screen: an item, or those of one step of a stack's layers,
// chosen together (openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 9 章).
type CleanupLine struct {
	Step review.CleanupStep
	At   []int // its items in CleanupPlan.Items, from the bottom layer
}

// Lines are the rows of what goes in now, in the screen's order.
func (p *CleanupPlan) Lines() []CleanupLine {
	if p == nil {
		return nil
	}
	var out []CleanupLine
	for i, it := range p.Items {
		switch n := len(out); {
		case it.Layer > p.In:
		case n > 0 && it.Layer > 0 && out[n-1].Step == it.Step:
			out[n-1].At = append(out[n-1].At, i)
		default:
			out = append(out, CleanupLine{Step: it.Step, At: []int{i}})
		}
	}
	return out
}

// LineCan reports whether an item of row l may be chosen now, and LineOn how many of them
// are, of how many that may be.
func (p *CleanupPlan) LineCan(l CleanupLine) bool { return slices.ContainsFunc(l.At, p.Selectable) }

func (p *CleanupPlan) LineOn(l CleanupLine) (on, of int) {
	for _, i := range l.At {
		if p.Selectable(i) {
			of++
		}
		if p.Chosen(i) {
			on++
		}
	}
	return on, of
}

// SetStep chooses step of every layer that goes in that may be, or, off, of no layer at all:
// one put in later does not bring back what the user put out. false: none may be chosen.
func (p *CleanupPlan) SetStep(step review.CleanupStep, on bool) bool {
	found := false
	for i := range p.Items {
		it := &p.Items[i]
		if it.Step != step {
			continue
		}
		switch {
		case !on:
			it.On, found = false, true
		case it.Can && it.Layer <= p.In:
			it.On, found = true, true
		}
	}
	return found
}

// ToggleLine chooses all of row l, or, when all are chosen, none.
func (p *CleanupPlan) ToggleLine(l CleanupLine) {
	if on, of := p.LineOn(l); of > 0 {
		p.SetStep(l.Step, on < of)
	}
}

// CleanupResult is what a run of the cleanup did.
type CleanupResult struct {
	Changes []CleanupChange
	// Move: the work tree this process has open is to be removed; it is not until the
	// process has left it (app.Cleanup.Left).
	Move bool
	// Left: something is still to be done, and may be tried again by itself.
	Left bool
}

// RetryPlan is what of a change's cleanup is left and may be tried again, as the user is
// asked about it (X on the dashboard, design-merge.md 5.3): the TUI's only (it has local
// paths).
type RetryPlan struct {
	ChangeID   review.ChangeID
	Number     int
	ApprovalID string
	Steps      []CleanupDone
}

// CleanupChange is a change's part of a run: the steps that ended in it.
type CleanupChange struct {
	ChangeID review.ChangeID
	Number   int
	Steps    []CleanupDone
}

// CleanupDone is a step that ended.
type CleanupDone struct {
	Step   review.CleanupStep
	State  review.CleanupState
	Reason review.CleanupReason
	// Shown is the worktree's path or the branch's name, to show.
	Shown termsafe.Text
	// Why is the reason in words ("" when done).
	Why termsafe.Text
	// Half: a worktree of which a part was removed before it failed.
	Half bool
}

var (
	tKeptOutside     = i18n.New("yugao が片付ける置き場所の worktree ではありません", "not a worktree in the places yugao cleans up")
	tKeptUnpushed    = i18n.New("merge に入っていないコミットか、別のブランチがあります", "it has commits not in the merge, or is on another branch")
	tKeptDirty       = i18n.NewN("まだコミットしていない変更が %d ファイル (%s)", "%d file with changes not committed (%s)", "%d files with changes not committed (%s)")
	tKeptDirtyAny    = i18n.New("まだコミットしていない変更があります", "it has changes not committed")
	tKeptNoAccess    = i18n.New("読めないか書けないフォルダがあります (%s)", "it has a folder that cannot be read or written (%s)")
	tKeptIgnored     = i18n.New("無視されたファイルが、承認したときと違います", "its ignored files are not those approved")
	tKeptIgnoredMany = i18n.New("無視されたファイルが多すぎるか、中に別のリポジトリがあります", "it has too many ignored files, or another repository in it")
	tKeptLocked      = i18n.New("ロックされているか、サブモジュールがあります", "it is locked, or has submodules")
	tKeptBusy        = i18n.New("使っているものがあります (agent の頼みごと・見張り・ほかの yugao)", "in use (an agent's request or watch, or another yugao)")
	tKeptSettings    = i18n.New("リポジトリの git の設定がコマンドを動かします", "the repository's git settings run a command")
	tKeptMoved       = i18n.New("merge した head と違います", "it is not at the head merged")
	tKeptBase        = i18n.New("base か既定のブランチです", "it is a base or the default branch")
	tCleanupFailed   = i18n.New("消せませんでした", "could not remove it")
	tKeptBaseDirty   = i18n.New("開いている作業ツリーがきれいでないか、動かせない状態です", "the work tree it is open in is not clean, or cannot be moved")
	tKeptBaseNotFF   = i18n.New("手元にだけあるコミットがあり、早送りできません", "it has commits only here, so it cannot be fast-forwarded")
	tKeptBaseMoved   = i18n.New("手元のブランチか、GitHub へのつなぎ方が、承認したときと違います", "the local branch, or the way to GitHub, is not as approved")
	tKeptOtherPR     = i18n.New("ほかの開いた PR が使っています", "another open pull request uses it")
	tKeptProtected   = i18n.New("GitHub の保護のルールがあります", "GitHub's protection rules keep it")
	tKeptFork        = i18n.New("fork のブランチです", "it is a fork's branch")
	tKeptGHAuto      = i18n.New("GitHub が消します (リポジトリの設定)", "GitHub deletes it (the repository's setting)")
	tBaseFailed      = i18n.New("早送りできませんでした", "could not fast-forward it")
)

// StepWhy is CleanupWhy of step: what failed is said as the step's.
func StepWhy(l i18n.Lang, step review.CleanupStep, reason review.CleanupReason, chk review.WorktreeCheck) termsafe.Text {
	if step == review.CleanupBase && reason == review.FailedStep {
		return termsafe.TextOf(tBaseFailed.In(l))
	}
	return CleanupWhy(l, reason, chk)
}

// CleanupWhy is reason in l, with what the check found of it (chk's names of files).
func CleanupWhy(l i18n.Lang, reason review.CleanupReason, chk review.WorktreeCheck) termsafe.Text {
	switch reason {
	case "":
		return ""
	case review.KeptOutside:
		return termsafe.TextOf(tKeptOutside.In(l))
	case review.KeptUnpushed:
		return termsafe.TextOf(tKeptUnpushed.In(l))
	case review.KeptDirty:
		if chk.NoAccess {
			return termsafe.TextOf(tKeptNoAccess.F(l, CleanupNames(l, chk.Names, chk.Count)))
		}
		if chk.Count == 0 || len(chk.Names) == 0 {
			return termsafe.TextOf(tKeptDirtyAny.In(l))
		}
		return termsafe.TextOf(tKeptDirty.N(l, chk.Count, chk.Count, CleanupNames(l, chk.Names, chk.Count)))
	case review.KeptIgnored:
		if chk.Ignored.TooMany {
			return termsafe.TextOf(tKeptIgnoredMany.In(l))
		}
		return termsafe.TextOf(tKeptIgnored.In(l))
	case review.KeptLocked:
		return termsafe.TextOf(tKeptLocked.In(l))
	case review.KeptBusy:
		return termsafe.TextOf(tKeptBusy.In(l))
	case review.KeptSettings:
		return termsafe.TextOf(tKeptSettings.In(l))
	case review.KeptMoved:
		return termsafe.TextOf(tKeptMoved.In(l))
	case review.KeptBaseBranch:
		return termsafe.TextOf(tKeptBase.In(l))
	case review.KeptBaseDirty:
		return termsafe.TextOf(tKeptBaseDirty.In(l))
	case review.KeptBaseNotFF:
		return termsafe.TextOf(tKeptBaseNotFF.In(l))
	case review.KeptBaseMoved:
		return termsafe.TextOf(tKeptBaseMoved.In(l))
	case review.KeptOtherPR:
		return termsafe.TextOf(tKeptOtherPR.In(l))
	case review.KeptProtected:
		return termsafe.TextOf(tKeptProtected.In(l))
	case review.KeptFork:
		return termsafe.TextOf(tKeptFork.In(l))
	case review.KeptGHAuto:
		return termsafe.TextOf(tKeptGHAuto.In(l))
	}
	return termsafe.TextOf(tCleanupFailed.In(l))
}

var tNamesMore = i18n.New("%s ほか", "%s, and others")

// CleanupNames is the first of names of count files, on one line.
func CleanupNames(l i18n.Lang, names []string, count int) string {
	if len(names) == 0 {
		return ""
	}
	first := termsafe.Path(names[0])
	if count > 1 {
		return tNamesMore.F(l, first)
	}
	return first
}
