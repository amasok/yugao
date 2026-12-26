package outbox

import (
	"fmt"
	"strings"
)

// The fast-forward (design.md 5.7, ADR 0110): commits that are only on GitHub's branch
// (a suggestion applied there) are fetched in a repository of yugao's own outside the
// user's, and the local branch is moved forward to the commit the user saw. It writes
// nothing to GitHub, so it is not an operation of the outbox; it holds the send lock.
//
// The rules here decide what of git's configuration the fast-forward uses and what stops
// it. They read no files and run no git.

// MaxFFCommits is the most commits one fast-forward takes in; MaxFFListed is how many
// the confirmation screen lists (design.md 8 章).
const (
	MaxFFCommits = 500
	MaxFFListed  = 100
)

// ffPinned are the settings of one value that the fetch is given with -c, as the screen
// showed them (lowercase, as git config lists them): what the user needs for the
// connection (a key of their own in core.sshCommand, a proxy). The temporary repository
// reads no setting of the repository's, so one set there is used only through this.
var ffPinned = map[string]bool{
	"core.sshcommand": true, "core.askpass": true, "ssh.variant": true, "protocol.allow": true,
	"http.proxy": true, "http.sslcainfo": true, "http.sslcapath": true, "http.sslcert": true, "http.sslkey": true,
	"http.sslverify": true,
}

// FFUse is how the fast-forward uses one setting of git's configuration.
type FFUse string

const (
	// FFPinned: given to the fetch with -c (its value as the screen showed it).
	FFPinned FFUse = "pinned"
	// FFOutside: set outside the repository; git reads it itself in the temporary
	// repository (credential.helper, url.*.insteadOf of ~/.gitconfig) or in the work tree
	// (a filter of ~/.gitconfig).
	FFOutside FFUse = "outside"
	// FFUnused: set in the repository and not used (a setting of many values, or one
	// that another setting of the same key overrides).
	FFUnused FFUse = "unused"
	// FFStopsWorktree: set in the repository and runs a command when files are written
	// (filter.*, lfs.*): the checked-out work tree is not moved.
	FFStopsWorktree FFUse = "stops_worktree"
	// FFStops: hook.* set in the repository: a hook that core.hooksPath does not stop
	// would run on any ref written here, so nothing is done.
	FFStops FFUse = "stops"
	// FFListed: only shown and compared (sparse checkout).
	FFListed FFUse = "listed"
)

// FFUses is how the fast-forward uses each of runs (the settings FastForwardRuns lists),
// in the same order.
func FFUses(runs []PushRun) []FFUse {
	last := map[string]int{}
	for i, x := range runs {
		if x.Kind == RunConfig {
			last[strings.ToLower(x.Name)] = i
		}
	}
	uses := make([]FFUse, len(runs))
	for i, x := range runs {
		k := strings.ToLower(x.Name)
		switch {
		case x.Kind != RunConfig:
			uses[i] = FFListed
		case strings.HasPrefix(k, "hook."):
			uses[i] = inRepoOr(x, FFStops, FFOutside)
		case strings.HasPrefix(k, "filter.") || strings.HasPrefix(k, "lfs."):
			uses[i] = inRepoOr(x, FFStopsWorktree, FFOutside)
		case strings.HasPrefix(k, "core.sparsecheckout"):
			uses[i] = FFListed
		case ffPinned[k] && last[k] == i && x.Value != "":
			// The last one is the one git would use in the repository. An empty value is
			// not pinned: "-c key=" reads as false for a boolean set without a value.
			uses[i] = FFPinned
		case x.InRepo:
			uses[i] = FFUnused
		default:
			uses[i] = FFOutside
		}
	}
	return uses
}

func inRepoOr(x PushRun, in, out FFUse) FFUse {
	if x.InRepo {
		return in
	}
	return out
}

// FFPins are the settings among runs given to the fetch with -c, as "key=value".
func FFPins(runs []PushRun) []string {
	var pins []string
	for i, u := range FFUses(runs) {
		if u == FFPinned {
			pins = append(pins, strings.ToLower(runs[i].Name)+"="+runs[i].Value)
		}
	}
	return pins
}

// FFPinnable reports whether "key=value" is a setting the fast-forward may give git with -c.
func FFPinnable(pin string) bool {
	k, _, ok := strings.Cut(pin, "=")
	return ok && ffPinned[k]
}

// FFStopped is what of runs keeps the fast-forward from running at all (FFStops), or
// from moving the checked-out work tree (FFStopsWorktree): the first such setting's key,
// or "".
func FFStopped(runs []PushRun) (all, worktree string) {
	for i, u := range FFUses(runs) {
		switch {
		case u == FFStops && all == "":
			all = runs[i].Name
		case u == FFStopsWorktree && worktree == "":
			worktree = runs[i].Name
		}
	}
	return all, worktree
}

// FFRequest is what the user approved on the confirmation screen: the fast-forward runs
// with these values only (the screen's memory), never ones read again from the store.
type FFRequest struct {
	ChangeID  string    // the change, for the ref that holds the commits until the move
	Branch    string    // the local branch (refs/heads/<Branch>) and GitHub's branch of the same name
	URL       string    // where to fetch from, made by yugao from the PR's signed link
	Allowed   []string  // what URL may become after git's rewriting rules (insteadOf)
	RemoteOID string    // GitHub's head as the screen showed it
	LocalOID  string    // the local branch's head as the screen showed it
	Runs      []PushRun // the settings as the screen showed them
	// CheckedOut and Worktree are where the screen showed the branch checked out (the
	// work tree's path; "" when none, or when its place did not check out).
	CheckedOut bool
	Worktree   string
	// Within: RemoteOID is a commit GitHub's branch has, not its head: the merge the base is
	// moved to, and no further (#258). It may be any number of commits ahead.
	Within bool
}

// FFHead is a pull request read again from GitHub for the fast-forward's screen: whether
// it is open, its head branch and commit, its last commits (oldest first, at most
// MaxFFListed) and their total.
type FFHead struct {
	Open       bool
	HeadBranch string
	HeadOID    string
	Commits    []FFCommit
	Total      int
}

// FFCommit is one of a pull request's commits: its oid, headline (terminal-safe, one
// line) and its author's GitHub login ("" when none).
type FFCommit struct {
	OID      string
	Headline string
	Author   string
}

// FFWorktree is where the branch is checked out, as found and checked (design.md 5.7 の
// 5 の a).
type FFWorktree struct {
	CheckedOut bool   // the branch is checked out in a work tree
	Path       string // the work tree (W), when CheckedOut
	GitDir     string // its git directory (G): the common directory, or .git/worktrees/<id>
	Main       bool   // W is the repository's main work tree
}

// FFReason is why a fast-forward stopped, without changing anything but for FFHalfMoved.
type FFReason string

const (
	FFDiverged         FFReason = "diverged"           // the local branch has commits GitHub's has not
	FFDirty            FFReason = "dirty"              // the work tree has changes not committed
	FFInProgress       FFReason = "in_progress"        // a merge, rebase, cherry-pick, revert or bisect is under way
	FFPathExists       FFReason = "path_exists"        // a path the commits add is already there (an ignored file)
	FFSettings         FFReason = "settings"           // a setting in the repository runs a command (filter, lfs, hook)
	FFUnsafeWorktree   FFReason = "unsafe_worktree"    // the work tree's place did not check out
	FFRemoteMoved      FFReason = "remote_moved"       // GitHub's branch moved after the screen
	FFLocalMoved       FFReason = "local_moved"        // the local branch moved after the screen
	FFRunsChanged      FFReason = "runs_changed"       // the settings changed after the screen
	FFTooMany          FFReason = "too_many"           // more commits than MaxFFCommits
	FFNotTheRepository FFReason = "not_the_repository" // git would fetch from elsewhere (insteadOf)
	FFFailed           FFReason = "failed"             // git failed
	// FFHalfMoved is the one that changed something: git failed while it wrote the files,
	// and the ones Detail names are left. The branch did not move.
	FFHalfMoved FFReason = "half_moved"
	// FFNeedsConfirm: a setting of the repository's is needed for the connection, and no
	// one confirmed it (fetching another person's pull request without the user,
	// openspec/changes/archive/2026-12-06-review-others design-theirs.md 2 の 3).
	FFNeedsConfirm FFReason = "needs_confirm"
	// The two of a fast-forward with no one asked (HeadFollowRequest): the commits only on
	// GitHub are not all merges of the base alone, or whether they are cannot be told.
	FFNotOnlyBase FFReason = "not_only_base"
	FFCannotTell  FFReason = "cannot_tell"
)

// MaxFollowMerges is the most merges of the base one fast-forward with no one asked takes
// in (openspec/changes/archive/2026-12-26-send-all design-follow.md 3.2).
const MaxFollowMerges = 50

// HeadFollowRequest is a pull request's head to bring the local branch to with no one
// asked (openspec/changes/archive/2026-12-26-send-all design-follow.md 3 章): only when what is new on it is
// merges of the base. Nobody confirmed anything: no setting of the repository's is used.
type HeadFollowRequest struct {
	ChangeID string
	Remote   string // whose remote-tracking refs are moved, forward only
	Branch   string // the local branch, and GitHub's of the same name
	Base     string // the pull request's base branch
	URL      string // made by yugao from the registered owner/name
	Allowed  []string
	// LocalOID is the local branch's head, HeadOID and BaseOID GitHub's heads of Branch and
	// Base, as read: what is moved and fetched must be them.
	LocalOID, HeadOID, BaseOID string
}

// PRFetchRequest is another person's pull request to fetch into refs/yugao/pr/<Number>/
// (openspec/changes/archive/2026-12-06-review-others design-theirs.md 2 章).
type PRFetchRequest struct {
	Number  int
	URL     string   // made by yugao from the registered owner/name
	Allowed []string // what URL may become after git's rewriting rules
	// HeadOID and BaseOID are GitHub's head and base as read: what is fetched must be them.
	HeadOID, BaseOID string
	BaseRef          string // the base branch's name (baseRefName)
	// Confirmed: the user confirmed Runs, the settings of the repository's given to the
	// fetch with -c (the TUI). Without it none is given, and one the connection would need
	// stops the fetch (FFNeedsConfirm).
	Confirmed bool
	Runs      []PushRun
}

// BaseFetchRequest is a pull request's new base branch to fetch, moving the
// remote-tracking ref of it forward (openspec/changes/archive/2026-12-26-send-all design-follow.md 2 章).
// Nobody confirmed anything: no setting of the repository's is used.
type BaseFetchRequest struct {
	Remote  string // whose remote-tracking ref is moved (refs/remotes/<Remote>/<Branch>)
	Branch  string // the base branch's name, as GitHub gave it
	URL     string // made by yugao from the registered owner/name
	Allowed []string
	OID     string // GitHub's head of the branch as read: what is fetched must be it
}

// InRepoPins are the settings among runs given to the fetch with -c that are set in the
// repository (what the user must confirm).
func InRepoPins(runs []PushRun) []string {
	var pins []string
	for i, u := range FFUses(runs) {
		if u == FFPinned && runs[i].InRepo {
			pins = append(pins, strings.ToLower(runs[i].Name)+"="+runs[i].Value)
		}
	}
	return pins
}

// FFStop is a fast-forward that stopped with the branch and the work tree as they were
// (FFHalfMoved: the branch only).
// Detail is terminal-safe, at most about 200 characters (git's words, a setting's key or a
// path).
type FFStop struct {
	Reason FFReason
	Detail string
	// Files is how many files are changed or new (FFDirty with no one asked; else 0).
	Files int
}

func (e *FFStop) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("fast-forward stopped: %s", e.Reason)
	}
	return fmt.Sprintf("fast-forward stopped: %s: %s", e.Reason, e.Detail)
}
