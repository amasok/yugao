package review

import "time"

// One's own changes merged, as the dashboard shows them (#258, openspec/changes/archive/2026-12-23-pr-followup
// design-merge.md 5 章).

const (
	// MergedShown is how long after its merge a change stays in the dashboard's 2 自分の PR.
	MergedShown = 24 * time.Hour
	// MaxCrossMerged is how many merged changes of one store the dashboard reads, the
	// newest, and as many of the older ones whose cleanup left something.
	MaxCrossMerged = 50
)

// CrossMerged is one of one's own changes whose pull request was merged, as read from a
// store opened only to read: its values are the store's, checked when shown, never trusted.
type CrossMerged struct {
	CrossChange // State closed; UpdatedAt is when it was closed
	// MergedAt is when yugao's merge was recorded, else when the change was closed.
	MergedAt time.Time
	// Steps are the cleanup's, as the store has them.
	Steps []CleanupRow
	// GHBranch is the state of the deletion of GitHub's branch when it waits for the user:
	// failed or held ("" else).
	GHBranch string
	// What the merge's payload names. Its signature is not looked at here: these are only
	// for telling whether they are still there, and are neither shown nor removed.
	Named MergedNames
}

// MergedNames are the places the payload of a merge names for its cleanup ("": none).
type MergedNames struct {
	Worktree, Branch, FixWorktree string
}

// OnThisComputer reports whether s removes something of the user's here, which stays when
// it is kept: a worktree or a branch.
func (s CleanupStep) OnThisComputer() bool {
	return s == CleanupFix || s == CleanupWorktree || s == CleanupBranch
}

// LeftBehind reports whether r is a step on this computer that waits for the user at now: kept or
// failed, or not done CleanupAuto after the merge (nothing does it by itself any more).
func (r CleanupRow) LeftBehind(now, mergedAt time.Time) bool {
	if !r.Step.OnThisComputer() {
		return false
	}
	switch r.State {
	case CleanupKept, CleanupFailed:
		return true
	}
	return r.Waiting(now) && now.Sub(mergedAt) > CleanupAuto
}
