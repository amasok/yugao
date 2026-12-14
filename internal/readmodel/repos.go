package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// OwnerRepo is a repository of an owner as GitHub answered it
// (openspec/changes/archive/2026-12-14-ghq-anywhere/design-github.md 1 章、design-cli.md 2 章).
type OwnerRepo struct {
	GitHub        termsafe.Text `json:"github"` // nameWithOwner (GitHub's spelling)
	Private       bool          `json:"private"`
	Visibility    string        `json:"visibility,omitempty"` // PUBLIC, PRIVATE or INTERNAL
	Archived      bool          `json:"archived"`
	Fork          bool          `json:"fork"`
	DiskKiB       int64         `json:"disk_kib"`
	PushedAt      *time.Time    `json:"pushed_at,omitempty"`
	DefaultBranch termsafe.Text `json:"default_branch,omitempty"`
	// Local is where it is on this computer, as the registration looks it up under ghq's
	// roots (LocalOK, LocalBare, LocalMissing, LocalUnreadable; "" when not looked up), and
	// Registered whether the registration has it (yugao repos search, design-cli.md 2 章).
	Local      string `json:"local,omitempty"`
	Registered bool   `json:"registered"`
}

// The values of OwnerRepo.Local.
const (
	LocalOK         = "ok"
	LocalBare       = "bare"
	LocalMissing    = "missing"
	LocalUnreadable = "unreadable"
)

// RegisteredRepos is the global registration as `yugao repos list --json` prints it
// (openspec/changes/archive/2026-12-14-ghq-anywhere design-cli.md 2 章). It has no path of this computer:
// a repository is named by its owner/name (or, without one, its folder's name).
type RegisteredRepos struct {
	SchemaVersion int `json:"schema_version"`
	// Source is ReposToml, or FoldersToml while the registration is read from folders.toml.
	Source string           `json:"source"`
	Repos  []RegisteredRepo `json:"repos"`
	// Skipped are the entries not read (of the wrong form, beyond the bounds).
	Skipped int `json:"skipped"`
	// Refused says why the registration may not be used ("" when it may).
	Refused termsafe.Text `json:"refused,omitempty"`
	// Unmovable is how many entries of folders.toml cannot be moved into repos.toml, and
	// UnmovableReason why folders.toml may not be used at all (while Source is FoldersToml).
	Unmovable       int           `json:"unmovable,omitempty"`
	UnmovableReason termsafe.Text `json:"unmovable_reason,omitempty"`
}

// RegisteredReposVersion is RegisteredRepos.SchemaVersion: keys are only added while it
// stays.
const RegisteredReposVersion = 1

// The values of RegisteredRepos.Source.
const (
	ReposToml   = "repos.toml"
	FoldersToml = "folders.toml"
)

// RegisteredRepo is an entry of the registration. Status is the same as `yugao status
// --json`'s repos[].status (ok, nodata, older, newer, missing, unreadable), Form how its
// folder holds git (FormNormal, FormBare1, FormBare2, FormBare3; "" when it is not here).
type RegisteredRepo struct {
	// Key names it for yugao repos remove and set-worktrees: its owner/name, or its name
	// when it has none. Two clones of one owner/name share it.
	Key    string        `json:"key"`
	GitHub string        `json:"github"`
	Name   string        `json:"name"`
	Status string        `json:"status"`
	Bare   bool          `json:"bare"`
	Form   string        `json:"form"`
	Reason termsafe.Text `json:"reason"`
	// Worktrees is where its worktrees are, relative to it ("" for the default; an
	// absolute place, of form 3, is not shown: WorktreesAbsolute).
	Worktrees         string `json:"worktrees"`
	WorktreesAbsolute bool   `json:"worktrees_absolute,omitempty"`
}

// The values of RegisteredRepo.Form.
const (
	FormNormal = "normal"
	FormBare1  = "bare1"
	FormBare2  = "bare2"
	FormBare3  = "bare3"
)

// OwnerRepos is a reading of an owner's repositories. Archived ones are left out and
// counted in HiddenArchived unless they were asked for.
type OwnerRepos struct {
	Owner termsafe.Text `json:"owner"`
	// Total is GitHub's count, Read how many it answered, More how many were not read
	// (beyond the thousand, or stopped for GitHub's points: Low).
	Total          int       `json:"total"`
	Read           int       `json:"read"`
	More           int       `json:"more"`
	HiddenArchived int       `json:"hidden_archived"`
	Hidden         int       `json:"hidden_disabled,omitempty"` // disabled or locked
	Dropped        int       `json:"dropped,omitempty"`         // not of their form
	Low            bool      `json:"low,omitempty"`
	ReadAt         time.Time `json:"read_at"`
	// Kept is whether the reading is the one kept from less than a minute ago.
	Kept  bool        `json:"kept,omitempty"`
	Repos []OwnerRepo `json:"repos"`
}

// OwnerReposOf is r read at, with its archived repositories when withArchived.
func OwnerReposOf(r review.OwnerRepos, at time.Time, withArchived bool) OwnerRepos {
	out := OwnerRepos{Owner: termsafe.VisibleText(r.Owner), Total: r.Total, Read: r.Read, More: r.More,
		Hidden: r.Hidden, Dropped: r.Dropped, Low: r.Low, ReadAt: at, Repos: []OwnerRepo{}}
	for _, o := range r.Repos {
		if o.Archived && !withArchived {
			out.HiddenArchived++
			continue
		}
		or := OwnerRepo{GitHub: termsafe.VisibleText(o.GitHub), Private: o.Private, Visibility: termsafe.Visible(o.Visibility),
			Archived: o.Archived, Fork: o.Fork, DiskKiB: max(o.DiskKiB, 0), DefaultBranch: termsafe.TextOf(o.DefaultBranch)}
		if !o.PushedAt.IsZero() {
			t := o.PushedAt
			or.PushedAt = &t
		}
		out.Repos = append(out.Repos, or)
	}
	return out
}
