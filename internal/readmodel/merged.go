package readmodel

import (
	"slices"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// MergedPR is how the pull request of one's own change was merged and how what the user
// chose to clean up afterwards went (get_review's merge, #258,
// openspec/changes/archive/2026-12-23-pr-followup design-merge.md 6 章): kinds and times only, no path, no
// branch and no file's name.
type MergedPR struct {
	State string `json:"state"` // merged
	// Method is merge, squash or rebase ("" for a merge not made by yugao).
	Method string `json:"method,omitempty"`
	// MergedAt is when yugao recorded its merge, or found the pull request merged.
	MergedAt time.Time `json:"merged_at,omitzero"`
	ByYugao  bool      `json:"by_yugao"`
	// Cleanup are the steps chosen, in the order they are done.
	Cleanup []MergedStep `json:"cleanup"`
}

// MergedStep is how a step of the cleanup went.
type MergedStep struct {
	Step   review.CleanupStep   `json:"step"`
	State  review.CleanupState  `json:"state"`
	Reason review.CleanupReason `json:"reason,omitempty"`
}

// MethodWord is merge method m (GitHub's MERGE, SQUASH, REBASE) in lower case, "" for any
// other.
func MethodWord(m string) string {
	return map[string]string{outbox.MethodMerge: "merge", outbox.MethodSquash: "squash", outbox.MethodRebase: "rebase"}[m]
}

// MergeMade is a merge a send made or found made, for the result on the dashboard
// (design-merge.md 5.1).
type MergeMade struct {
	ChangeID string
	Number   int
	Base     termsafe.Text
	Method   string // MethodWord
	Commit   string // the merge's on the base ("" when GitHub did not say)
}

// MergedRow is one of one's own changes merged, as the dashboard shows it (design-merge.md
// 5.2・5.3): grey for review.MergedShown, and what its cleanup left for as long as it is there.
type MergedRow struct {
	CrossRow // State closed
	MergedAt time.Time
	// Steps are the cleanup's (review.ValidCleanup).
	Steps []review.CleanupRow
	// Gone are the steps whose worktree or branch is there no more, whatever Steps says.
	Gone map[review.CleanupStep]bool
	// GHBranch is failed or held when the deletion of GitHub's branch waits for the user.
	GHBranch string
}

// MergedRowOf is m of the registered repository repo, its values checked. gone: the steps
// whose worktree or branch was found not there.
func MergedRowOf(repo string, m review.CrossMerged, gone map[review.CleanupStep]bool) MergedRow {
	out := MergedRow{CrossRow: CrossRowOf(repo, m.CrossChange), MergedAt: m.MergedAt, Gone: gone}
	out.State = "closed"
	for _, r := range m.Steps {
		if review.ValidCleanup(r) {
			out.Steps = append(out.Steps, r)
		}
	}
	switch m.GHBranch {
	case string(outbox.Failed), string(outbox.Held):
		out.GHBranch = m.GHBranch
	}
	return out
}

// Left are the steps on this computer that wait for the user at now, and are still there.
func (m *MergedRow) Left(now time.Time) []review.CleanupRow {
	if m == nil {
		return nil
	}
	var out []review.CleanupRow
	for _, r := range m.Steps {
		if r.LeftBehind(now, m.MergedAt) && !m.Gone[r.Step] {
			out = append(out, r)
		}
	}
	return out
}

// Recent reports whether the change was merged within review.MergedShown of now.
func (m *MergedRow) Recent(now time.Time) bool {
	return m != nil && !m.MergedAt.IsZero() && now.Sub(m.MergedAt) < review.MergedShown
}

// left reports whether something may wait for the user, now or later.
func (m *MergedRow) left() bool {
	return m.GHBranch != "" || slices.ContainsFunc(m.Steps, func(r review.CleanupRow) bool {
		return r.Step.OnThisComputer() && r.State != review.CleanupDone && !m.Gone[r.Step]
	})
}

var (
	tLeftTree     = i18n.New("worktree を残しました", "the worktree was kept")
	tLeftFix      = i18n.New("@f の worktree を残しました", "@f's worktree was kept")
	tLeftBranch   = i18n.New("ローカルのブランチを残しました", "the local branch was kept")
	tLeftTreeNo   = i18n.New("worktree を消せませんでした", "the worktree could not be removed")
	tLeftFixNo    = i18n.New("@f の worktree を消せませんでした", "@f's worktree could not be removed")
	tLeftBranchNo = i18n.New("ローカルのブランチを消せませんでした", "the local branch could not be removed")
	tLeftGH       = i18n.New("GitHub のブランチを消せませんでした", "GitHub's branch could not be deleted")
	tLeftWithTree = i18n.New("worktree と一緒に残したものです", "it was kept with its worktree")
	tLeftUndone   = i18n.New("片付けの途中で止まりました", "the cleanup stopped halfway")
)

// LeftWords are what r, a step left behind, left and why ("" when there is nothing more to
// say). treeGone: the change's worktree is there no more.
func LeftWords(l i18n.Lang, r review.CleanupRow, treeGone bool) (what string, why termsafe.Text) {
	failed := r.State == review.CleanupFailed
	switch r.Step {
	case review.CleanupFix:
		what = tLeftFix.In(l)
		if failed {
			what = tLeftFixNo.In(l)
		}
	case review.CleanupBranch:
		what = tLeftBranch.In(l)
		if failed {
			what = tLeftBranchNo.In(l)
		}
	default:
		what = tLeftTree.In(l)
		if failed {
			what = tLeftTreeNo.In(l)
		}
	}
	switch {
	case r.State == review.CleanupPending || r.State == review.CleanupRunning:
		return what, termsafe.TextOf(tLeftUndone.In(l))
	case r.Step == review.CleanupBranch && treeGone && ofWorktree(r.Reason):
		// The branch took its worktree's reason, and that is gone.
		return what, termsafe.TextOf(tLeftWithTree.In(l))
	case failed:
		return what, ""
	}
	return what, CleanupWhy(l, r.Reason, review.WorktreeCheck{})
}

// ofWorktree reports whether r is a reason only a worktree is kept for.
func ofWorktree(r review.CleanupReason) bool {
	switch r {
	case review.KeptOutside, review.KeptUnpushed, review.KeptDirty, review.KeptIgnored, review.KeptLocked, review.FailedStep:
		return true
	}
	return false
}

// LeftGHBranch is what is said of GitHub's branch that could not be deleted.
func LeftGHBranch(l i18n.Lang) string { return tLeftGH.In(l) }
