package review

import "github.com/amasok/yugao/internal/i18n"

// The base of a change before its pull request (openspec/changes/archive/2026-12-25-stacked-prs
// design-local.md 2 章): what it may be stacked on, and when it may be changed.

// BranchTip is the head of a branch as git lists it: a local one, or a remote's as last
// fetched. Name is git's as it is, not checked.
type BranchTip struct {
	Name, OID string
	// Worktree: the local branch is checked out somewhere.
	Worktree bool
}

// MaxBaseCandidates is the most branches told as what a change may be stacked on.
const MaxBaseCandidates = 5

var (
	tBasePublished = i18n.New("PR を出したあとは、yugao から base を変えられません (GitHub で変えると、b で合わせられます)",
		"the base cannot be changed from yugao after the PR is opened (change it on GitHub, then align with b)")
	// ErrBasePublished is why the base of a change with a pull request is not changed.
	ErrBasePublished = i18n.Errorf(tBasePublished)
)

// CheckBaseSettable is nil when the change's base may change: one's own, open, and before
// its pull request.
func (c *Change) CheckBaseSettable() error {
	switch {
	case c.IsTheirs():
		return ErrTheirs
	case c.State == StateClosed:
		return ErrChangeClosed
	case c.State != StateOpen, c.PRNumber != 0, c.PRNodeID != "":
		return ErrBasePublished
	}
	return nil
}
