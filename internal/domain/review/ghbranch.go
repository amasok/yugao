package review

import "strings"

// GHBranch is what GitHub says of a pull request's head branch, for deleting it after the
// merge (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 4 章): the pull request, its
// repository, and the branch of that name in it. A value not of its form is "".
type GHBranch struct {
	Found   bool   // the pull request is there
	State   string // OPEN, CLOSED or MERGED
	HeadOID string // the pull request's head
	Head    string // its head branch
	Base    string // its base branch
	Fork    bool   // its head is of another repository
	// Repo is the base's repository (owner/name) and RepoID its node id; Default its default
	// branch, and AutoDelete its setting that GitHub deletes a merged branch by itself.
	Repo, RepoID, Default string
	AutoDelete            bool
	// There: the repository has the branch, at OID.
	There bool
	OID   string
	// Used: another open pull request has the branch as its base or its head (GitHub closes
	// it when the branch goes).
	Used bool
	// Protected: a protection rule is of the branch, or a ruleset keeps it from being
	// deleted.
	Protected bool
}

// Kept is why the branch is not deleted ("" it may be: gone already, or as it must be),
// whatever is not certain keeping it: branch at head, merged into base of repo.
func (b GHBranch) Kept(repo, branch, base, head string) CleanupReason {
	switch {
	case !b.Found || !strings.EqualFold(b.Repo, repo) || b.Head != branch || b.HeadOID == "" || b.HeadOID != head:
		return KeptMoved
	case b.Fork:
		return KeptFork
	case branch == base || branch == b.Base || b.Default == "" || branch == b.Default:
		return KeptBaseBranch
	case !b.There:
		return ""
	case b.OID != head:
		return KeptMoved
	case b.Used:
		return KeptOtherPR
	case b.Protected:
		return KeptProtected
	}
	return ""
}
