package review

import (
	"slices"
	"time"
)

// The cleanup after a merge (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 2・3・7
// 章): what the user chose to remove once the pull request is merged. What is removed is
// read from the signed payload of the merge's approval only (outbox.MergeCleanup); a row
// here says how each step went, never what it is on (no path is kept in the store).

// CleanupStep is a step of the cleanup.
type CleanupStep string

const (
	CleanupGHBranch CleanupStep = "gh_branch" // GitHub's branch (the operation delete_branch)
	CleanupBase     CleanupStep = "base"      // the base's fast-forward
	CleanupFix      CleanupStep = "fix"       // the worktree of @f
	CleanupWorktree CleanupStep = "worktree"  // the change's worktree
	CleanupBranch   CleanupStep = "branch"    // the change's local branch
)

// CleanupSteps are the steps in the order they are done (3.7).
var CleanupSteps = []CleanupStep{CleanupGHBranch, CleanupBase, CleanupFix, CleanupWorktree, CleanupBranch}

// ValidCleanupStep reports whether s is a step.
func ValidCleanupStep(s CleanupStep) bool { return slices.Contains(CleanupSteps, s) }

// CleanupState is how a step went.
type CleanupState string

const (
	CleanupPending CleanupState = "pending" // to be done
	CleanupRunning CleanupState = "running" // a process does it (until its lease ends)
	CleanupDone    CleanupState = "done"
	CleanupKept    CleanupState = "kept"   // a check did not pass: nothing removed
	CleanupFailed  CleanupState = "failed" // tried, and it failed
)

// CleanupReason is why a step was kept or failed (the table's CHECK): never a path or a
// file's name.
type CleanupReason string

const (
	KeptOutside    CleanupReason = "outside"  // not a linked worktree in the registered places
	KeptUnpushed   CleanupReason = "unpushed" // a commit the merge does not have, or another branch
	KeptDirty      CleanupReason = "dirty"
	KeptIgnored    CleanupReason = "ignored" // ignored files not approved, or not those approved
	KeptLocked     CleanupReason = "locked"
	KeptBusy       CleanupReason = "busy"
	KeptSettings   CleanupReason = "settings"
	KeptMoved      CleanupReason = "moved" // the branch, or the head merged, is not the one approved
	KeptBaseBranch CleanupReason = "base_branch"
	// The base's fast-forward (3.6).
	KeptBaseDirty CleanupReason = "base_dirty"  // its work tree is not clean, or cannot be moved
	KeptBaseNotFF CleanupReason = "base_not_ff" // the local base has commits the merge has not
	KeptBaseMoved CleanupReason = "base_moved"  // the local base, its work tree or the way to GitHub changed
	// GitHub's branch (4.1).
	KeptOtherPR   CleanupReason = "other_pr_base" // another open pull request is on it
	KeptProtected CleanupReason = "protected"
	KeptFork      CleanupReason = "fork"
	KeptGHAuto    CleanupReason = "gh_auto" // GitHub deletes it by itself
	FailedStep    CleanupReason = "failed"
)

// cleanupReasons are every reason the table takes.
var cleanupReasons = []CleanupReason{KeptOutside, KeptUnpushed, KeptDirty, KeptIgnored, KeptLocked, KeptBusy, KeptSettings,
	KeptMoved, KeptBaseDirty, KeptBaseNotFF, KeptBaseMoved, KeptOtherPR, KeptProtected, KeptFork, KeptBaseBranch, KeptGHAuto, FailedStep}

// The bounds of a cleanup's run (3.7).
const (
	// CleanupLease is how long a step taken is the taker's: past it, it is pending again.
	CleanupLease = 2 * time.Minute
	// CleanupAuto is how long after the merge a step left pending is done by itself.
	CleanupAuto = 10 * time.Minute
	// MaxCleanupOwner bounds the mark of the process that does a step.
	MaxCleanupOwner = 64
	// MaxCleanupIgnored is the most ignored files a worktree may have to be removed with
	// them (Q9): with more, they cannot be approved.
	MaxCleanupIgnored = 1000
)

// CleanupRow is one step of a change's cleanup as the store has it.
type CleanupRow struct {
	ChangeID   ChangeID
	ApprovalID string
	Step       CleanupStep
	State      CleanupState
	Reason     CleanupReason // kept and failed only
	Owner      string        // running only
	LeaseUntil time.Time     // running only
	UpdatedAt  time.Time
}

// ValidCleanup reports whether r has its state's fields, each of its values.
func ValidCleanup(r CleanupRow) bool {
	if r.ChangeID == "" || r.ApprovalID == "" || !ValidCleanupStep(r.Step) || len(r.Owner) > MaxCleanupOwner {
		return false
	}
	switch r.State {
	case CleanupPending, CleanupDone:
		return r.Reason == "" && r.Owner == "" && r.LeaseUntil.IsZero()
	case CleanupRunning:
		return r.Reason == "" && r.Owner != "" && !r.LeaseUntil.IsZero()
	case CleanupKept, CleanupFailed:
		return slices.Contains(cleanupReasons, r.Reason) && r.Owner == "" && r.LeaseUntil.IsZero()
	}
	return false
}

// Waiting reports whether r is to be done at now: pending, or running past its lease.
func (r CleanupRow) Waiting(now time.Time) bool {
	return r.State == CleanupPending || r.State == CleanupRunning && !now.Before(r.LeaseUntil)
}

// WorktreeCheck is what looking at a worktree before it is removed found (gitrepo's
// CheckRemovable, design-merge.md 3.2).
type WorktreeCheck struct {
	// Reason is why it is not removed ("" it may be, but for Ignored and what git does not
	// know).
	Reason CleanupReason
	// Names are up to MaxCleanupNames of the files the reason (dirty) is of, and Count how
	// many there are. They are as git gave them: the screen makes them safe to show.
	Names []string
	Count int
	// NoAccess: the reason (dirty) is a folder that cannot be read or emptied (Names), in
	// which git sees no changes.
	NoAccess bool
	// Half: the removal failed with a part of the worktree gone (with an error).
	Half bool
	// OID is the worktree's HEAD.
	OID string
	// Ignored are the ignored files in it.
	Ignored IgnoredFiles
}

// RemoveAsk is a worktree to remove as it was approved: its path, the branch it is on, the
// commit merged, which must have its commits ("": they stay on the branch), the branches a
// worktree on which is never removed, and the ignored files that may go with it (0: none).
type RemoveAsk struct {
	Path, Branch, Head string
	Keep               []string
	IgnoredCount       int
	IgnoredDigest      string
}

// MaxCleanupNames is how many names of files a check gives to show.
const MaxCleanupNames = 3

// IgnoredFiles are a worktree's ignored files: how many, the digest of their names, and
// the first of them to show. TooMany: more than MaxCleanupIgnored, or a repository of its
// own among them (its files are not listed): they cannot be approved.
type IgnoredFiles struct {
	Count   int
	Digest  string
	Names   []string
	TooMany bool
}
