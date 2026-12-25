package review

import "time"

// Ask is how the viewer was asked to review another person's pull request
// (openspec/changes/archive/2026-12-05-cross-repo-view design.md 6.1).
type Ask string

const (
	AskDirect Ask = "direct" // the viewer was asked
	AskTeam   Ask = "team"   // a team the viewer is in was asked
	AskNone   Ask = "none"   // neither (to look at only)
)

// OtherPR is an open pull request of another person in a registered repository, as
// ghsync read and checked it from GitHub. It is kept in memory only.
type OtherPR struct {
	Repo        string // the registered owner/name it was read for
	Number      int
	Title       string
	Author      string // a login, or "?"
	Draft       bool
	UpdatedAt   time.Time
	Ask         Ask
	Teams       []string // the teams asked (owner/slug, or "?")
	ViewerTeams []string // the asked teams the viewer is in (owner/slug)
	TeamsKnown  bool     // whether the viewer's teams in this owner are known
	// TeamUnsure: whether a team the viewer is in was asked could not be told (the
	// search failed or had more than it gave), and a team was asked.
	TeamUnsure bool
	// What joins it to a stack (stack.go): its branches ("" when not of a branch's form),
	// whether the head is another repository's (a fork), the head's commit ("" when not of
	// an oid's form) and GitHub's stack it is in (zero: none).
	Head, Base string
	Fork       bool
	HeadOID    string
	Stack      StackRef
}

// MinePR is an open pull request authored by the viewer in a registered repository, as
// ghsync read and checked it from GitHub. It is kept in memory only.
type MinePR struct {
	Repo      string // the registered owner/name it was read for
	Number    int
	Title     string
	Head      string
	Base      string
	Draft     bool
	UpdatedAt time.Time
	// Reviews and Comments are how many reviews and comments it has (the counts only).
	Reviews, Comments int
	// What joins it to a stack besides its branches, as OtherPR's. Fork is always false
	// while the reading leaves the forks' out (OthersRead.MineFork counts them).
	Fork    bool
	HeadOID string
	Stack   StackRef
}

// OthersRead is one reading of the other people's open pull requests of the registered
// repositories, and the viewer's own open pull requests read in the same queries.
type OthersRead struct {
	PRs []OtherPR // direct, then team, then none; each newest first
	// RepoErrs are the repositories (owner/name) that could not be read, with why.
	RepoErrs map[string]string
	// RepoMore are the repositories with more open pull requests than were read.
	RepoMore map[string]int
	// DirectErr and TeamErr say why the searches for the viewer's and the teams' requests
	// failed ("" when they did not).
	DirectErr, TeamErr string
	// DirectScopes and TeamScopes are whether DirectErr and TeamErr are because the
	// token lacks read:org (#103).
	DirectScopes, TeamScopes bool
	// DirectMore and TeamMore are how many requests the searches had beyond those given.
	DirectMore, TeamMore int
	// Viewer is the token's login, of a login's form ("" when not).
	Viewer string
	// TeamsKnown is whether the viewer's teams are known for every owner read.
	TeamsKnown bool
	// OrgRefused is whether GitHub refused the search query as a whole because of org
	// (INSUFFICIENT_SCOPES or FORBIDDEN), so the reading tried again without org.
	OrgRefused bool
	// Mine are the viewer's own open pull requests (excluding forks, newest first).
	Mine []MinePR
	// MineFork are how many open pull requests of the viewer came from a fork, per
	// registered repository (owner/name).
	MineFork map[string]int
	// MinePartial is whether Mine was cut at its bound or the search had more than
	// returned.
	MinePartial bool
	// MineErr says why the search for the viewer's own pull requests failed ("" when it
	// did not).
	MineErr string
	// PRsCut is whether PRs was cut at its bound (the reading's), MineCut whether Mine was.
	PRsCut, MineCut bool
	// SearchPartial are the owners (lower case) whose searches of the requests failed or
	// had more than they gave; MinePartialOf those whose search of the viewer's own did.
	SearchPartial, MinePartialOf map[string]bool
	// Spent is the points the reading's queries cost (1 for a query whose cost was not
	// said), those of a reading stopped part way included
	// (openspec/changes/archive/2026-12-14-ghq-anywhere/design.md 7 章).
	Spent int
}
