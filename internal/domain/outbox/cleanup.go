package outbox

import (
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
)

// What an approval to merge removes afterwards (openspec/changes/archive/2026-12-23-pr-followup
// design-merge.md 3.1): part of the merge's payload, so in its fingerprint and its
// signature. What to remove is read from here only, never from the store's rows of how it
// went (merge_cleanups).

// CleanupTree is a worktree to remove: its real path as git and the file system had it
// when the screen opened, and the branch it was on.
type CleanupTree struct {
	Path   string `json:"path"`
	Branch string `json:"branch"`
	// Ignored are the ignored files the user said yes to losing with it (nil: none may be
	// there).
	Ignored *CleanupIgnored `json:"ignored,omitempty"`
}

// CleanupIgnored are the ignored files approved to go: how many, and the digest of their
// names.
type CleanupIgnored struct {
	Count  int    `json:"count"`
	Digest string `json:"digest"`
}

// CleanupBase is the local base branch to fast-forward to the merge, as the screen showed it
// (3.6): the branch and its commit, the work tree it is checked out in ("": none), where the
// commits are fetched from, and the digest of the settings of git's that go into it
// (PushRunsDigest of FastForwardRuns).
type CleanupBase struct {
	Branch   string `json:"branch"`
	OID      string `json:"oid"`
	Worktree string `json:"worktree,omitempty"`
	URL      string `json:"url"`
	Runs     string `json:"runs"`
}

// MergeCleanup is what is cleaned up after the merge: GitHub's branch by an operation of its
// own (KindDeleteBranch), the rest on this computer. nil in a payload: nothing (as every
// approval before it).
type MergeCleanup struct {
	GHBranch bool         `json:"gh_branch,omitempty"` // GitHub's branch
	Base     *CleanupBase `json:"base,omitempty"`      // the base's fast-forward
	Fix      *CleanupTree `json:"fix,omitempty"`       // @f's worktree
	Worktree *CleanupTree `json:"worktree,omitempty"`  // the change's worktree
	Branch   string       `json:"branch,omitempty"`    // the change's local branch
}

// Steps are the steps chosen, in the order they are done (none for nil).
func (c *MergeCleanup) Steps() []review.CleanupStep {
	if c == nil {
		return nil
	}
	var out []review.CleanupStep
	if c.GHBranch {
		out = append(out, review.CleanupGHBranch)
	}
	if c.Base != nil {
		out = append(out, review.CleanupBase)
	}
	if c.Fix != nil {
		out = append(out, review.CleanupFix)
	}
	if c.Worktree != nil {
		out = append(out, review.CleanupWorktree)
	}
	if c.Branch != "" {
		out = append(out, review.CleanupBranch)
	}
	return out
}

// Valid reports whether c is of its form for a merge of branch into base: paths that stay
// as they are when written and read again (CleanupPathOK), and the branches the merge's own.
func (c *MergeCleanup) Valid(branch, base string) bool {
	if c == nil {
		return true
	}
	if b := c.Base; b != nil && (b.Branch == "" || b.Branch != base || b.Branch == branch || !review.ValidOID(b.OID) || b.URL == "" ||
		len(b.Runs) != 64 || b.Worktree != "" && !CleanupPathOK(b.Worktree)) {
		return false
	}
	if c.GHBranch && (branch == "" || branch == base) {
		return false
	}
	ok := func(t *CleanupTree) bool {
		return t == nil || CleanupPathOK(t.Path) && t.Branch != "" &&
			(t.Ignored == nil || t.Ignored.Count > 0 && t.Ignored.Count <= review.MaxCleanupIgnored && len(t.Ignored.Digest) == 64)
	}
	return len(c.Steps()) > 0 && ok(c.Fix) && ok(c.Worktree) &&
		(c.Fix == nil || review.IsFixBranch(c.Fix.Branch)) &&
		(c.Worktree == nil || c.Worktree.Branch == branch) &&
		(c.Branch == "" || c.Branch == branch)
}

// CleanupPathOK reports whether path may be named in a payload: absolute and clean, and
// the same once written to the store and read again (JSON and termsafe change bytes not of
// UTF-8 and control characters; such a path would name another place, or none).
func CleanupPathOK(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && utf8.ValidString(path) &&
		!strings.ContainsFunc(path, func(r rune) bool { return r == utf8.RuneError || unicode.In(r, unicode.C, unicode.Zl, unicode.Zp) })
}

// RevokeCleanupID is what revokes the cleanup of merge approval approvalID: put when the
// approval is discarded, never when its merge is done (3.1). Unlike the approval's own
// revocation, which both make, it tells one from the other whatever the store says.
func RevokeCleanupID(approvalID string) string { return approvalID + "#cleanup" }
