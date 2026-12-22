package readmodel

import (
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// What a cleanup after a merge did, in words (#258, openspec/changes/archive/2026-12-23-pr-followup
// design-merge.md 5.2): the TUI's status line and the result on the page of yugao web.

var (
	tCleaned         = i18n.New("#%d の片付け: %s", "#%d cleaned up: %s")
	tCleanedTree     = i18n.New("worktree", "worktree")
	tCleanedBranch   = i18n.New("ローカルのブランチ", "local branch")
	tCleanedFix      = i18n.New("@f の worktree", "@f's worktree")
	tCleanedOK       = i18n.New("%s ✓ %s", "%s ✓ %s")
	tCleanedKept     = i18n.New("⚠ %s を残しました: %s", "⚠ %s kept: %s")
	tCleanedFailed   = i18n.New("⚠ %s を消せませんでした", "⚠ %s could not be removed")
	tCleanedHalf     = i18n.New("⚠ %s は途中まで消えて残りました。中を確かめて、手で消してください (%s)", "⚠ %s was removed only in part; look in it and remove it yourself (%s)")
	tCleanedGH       = i18n.New("GitHub のブランチ", "GitHub's branch")
	tCleanedDone     = i18n.New("%s ✓", "%s ✓")
	tCleanedWhy      = i18n.New("⚠ %s を消せませんでした: %s", "⚠ %s could not be removed: %s")
	tCleanedBaseOK   = i18n.New("%s を早送り ✓", "%s fast-forwarded ✓")
	tCleanedBaseKept = i18n.New("⚠ %s を早送りしませんでした: %s", "⚠ did not fast-forward %s: %s")
	tCleanedBaseFail = i18n.New("⚠ %s を早送りできませんでした", "⚠ could not fast-forward %s")
	tCleanedThen     = i18n.New(" → ", " → ")
	tCleanedSep      = i18n.New(" ・ ", " · ")
)

// WithBranches is res with how GitHub's branches went before the other steps of their
// changes (the order they are done in).
func (res CleanupResult) WithBranches(branches []CleanupChange) CleanupResult {
	if len(branches) == 0 {
		return res
	}
	rest := slices.Clone(res.Changes)
	res.Changes = nil
	for _, b := range branches {
		steps := slices.Clone(b.Steps)
		if i := slices.IndexFunc(rest, func(c CleanupChange) bool { return c.ChangeID == b.ChangeID }); i >= 0 {
			steps = append(steps, rest[i].Steps...)
			rest = slices.Delete(rest, i, i+1)
		}
		res.Changes = append(res.Changes, CleanupChange{ChangeID: b.ChangeID, Number: b.Number, Steps: steps})
	}
	res.Changes = append(res.Changes, rest...)
	return res
}

// Line is what a run of the cleanup did, on one line; bad when something was not removed.
// With more than two steps, what is done is named without its place.
func (res CleanupResult) Line(l i18n.Lang) (line string, bad bool) {
	var out []string
	for _, c := range res.Changes {
		var parts []string
		for _, s := range c.Steps {
			p, ok := s.words(l, len(c.Steps) > 2)
			parts, bad = append(parts, p), bad || !ok
		}
		out = append(out, tCleaned.F(l, c.Number, strings.Join(parts, tCleanedThen.In(l))))
	}
	return strings.Join(out, tCleanedSep.In(l)), bad
}

var (
	tStepMerge   = i18n.New("merge ✓", "merge ✓")
	tStepBase    = i18n.New("%s を早送り", "fast-forward %s")
	tStepPending = i18n.New("%s …", "%s …")
	tStepKept    = i18n.New("%s ─ 残した", "%s ─ kept")
	tStepFailed  = i18n.New("%s ✗", "%s ✗")
)

// CleanupProgress is the merge and the steps after it, each with how it went or … while it
// is to be done, on one line (design-merge.md 5.1); base is the base branch. mark draws a
// step's words by its state.
func CleanupProgress(l i18n.Lang, steps []CleanupDone, base string, mark func(review.CleanupState, string) string) string {
	parts := []string{mark(review.CleanupDone, tStepMerge.In(l))}
	for _, s := range steps {
		word := stepWord[s.Step].In(l)
		if s.Step == review.CleanupBase {
			word = tStepBase.F(l, base)
		}
		t := tStepPending
		switch s.State {
		case review.CleanupDone:
			t = tCleanedDone
		case review.CleanupKept:
			t = tStepKept
		case review.CleanupFailed:
			t = tStepFailed
		}
		parts = append(parts, mark(s.State, t.F(l, word)))
	}
	return strings.Join(parts, tCleanedThen.In(l))
}

// Trouble is what s left and why, on one line ("" when it was done, or is to be).
func (s CleanupDone) Trouble(l i18n.Lang) string {
	if s.State != review.CleanupKept && s.State != review.CleanupFailed {
		return ""
	}
	out, _ := s.words(l, true)
	return out
}

var stepWord = map[review.CleanupStep]i18n.Text{review.CleanupWorktree: tCleanedTree, review.CleanupBranch: tCleanedBranch,
	review.CleanupFix: tCleanedFix, review.CleanupGHBranch: tCleanedGH}

// words is how s went; ok when it was done. short leaves out its place.
func (s CleanupDone) words(l i18n.Lang, short bool) (_ string, ok bool) {
	if s.Step == review.CleanupBase {
		switch s.State {
		case review.CleanupDone:
			return tCleanedBaseOK.F(l, s.Shown.String()), true
		case review.CleanupKept:
			return tCleanedBaseKept.F(l, s.Shown.String(), s.Why.String()), false
		}
		return tCleanedBaseFail.F(l, s.Shown.String()), false
	}
	word := stepWord[s.Step].In(l)
	switch {
	case s.State == review.CleanupDone && short:
		return tCleanedDone.F(l, word), true
	case s.State == review.CleanupDone:
		return tCleanedOK.F(l, word, s.Shown.String()), true
	case s.State == review.CleanupKept:
		return tCleanedKept.F(l, word, s.Why.String()), false
	case s.Half:
		return tCleanedHalf.F(l, word, s.Shown.String()), false
	case s.Step == review.CleanupGHBranch && s.Reason != review.FailedStep:
		return tCleanedWhy.F(l, word, s.Why.String()), false
	}
	return tCleanedFailed.F(l, word), false
}
