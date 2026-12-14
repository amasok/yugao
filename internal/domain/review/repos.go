package review

import (
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// OwnerRepo is a repository of an owner as ghsync read and checked it from GitHub
// (openspec/changes/archive/2026-12-14-ghq-anywhere/design-github.md 1 章). It is kept in memory only.
type OwnerRepo struct {
	GitHub        string // nameWithOwner: of the registration's github form, of the owner asked
	Private       bool
	Visibility    string // PUBLIC, PRIVATE, INTERNAL, or "" when GitHub said another
	Archived      bool
	Fork          bool
	DiskKiB       int64 // 0 or more
	PushedAt      time.Time
	DefaultBranch string // terminal-safe, at most 128 characters; shown only
}

// OwnerRepos is a reading of an owner's repositories (or of one owner/name typed in).
type OwnerRepos struct {
	Owner string // the owner's login as GitHub spells it
	Repos []OwnerRepo
	// Total is GitHub's count of the owner's repositories, Read how many it answered,
	// More how many were not read (beyond the ten pages, or stopped for the points).
	Total, Read, More int
	// Hidden are the disabled and locked repositories (not given), Dropped those whose
	// name was not of its form or not of the owner asked.
	Hidden, Dropped int
	// Low is whether the reading stopped because few of GitHub's points were left: GitHub's
	// reading pauses until they are reset.
	Low bool
	// Spent is the points the reading cost.
	Spent int
}

// OwnerReadError is an owner (or owner/name) GitHub does not show the token, or whose
// organization's SAML SSO has not let the token in. Name is checked of its form.
type OwnerReadError struct {
	Name string
	SSO  bool
}

var (
	tOwnerNotFound = i18n.New("%s は見つかりません", "%s is not found")
	tOwnerSSO      = i18n.New("%s は SSO の許可が要ります (gh auth refresh か GitHub の設定でトークンを許可してください)", "%s needs SSO authorization (authorize the token with gh auth refresh or in GitHub's settings)")
)

func (e *OwnerReadError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *OwnerReadError) Localize(l i18n.Lang) string {
	if e.SSO {
		return tOwnerSSO.F(l, e.Name)
	}
	return tOwnerNotFound.F(l, e.Name)
}
