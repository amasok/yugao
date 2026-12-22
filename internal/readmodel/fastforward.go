package readmodel

import (
	"regexp"
	"slices"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// FFCommit is a commit only GitHub's branch has, as the fast-forward's screen lists it.
type FFCommit struct {
	OID      string        `json:"oid"`
	Headline termsafe.Text `json:"headline"`
	Author   termsafe.Text `json:"author"` // GitHub's login, "" when the commit's author is no GitHub user
}

// FFRun is a setting the fast-forward shows (design.md 5.7 の 3): a PushRun and how the
// fast-forward uses it (outbox.FFUse).
type FFRun struct {
	PushRun
	Use string `json:"use"`
}

// FFPreview is the fast-forward's confirmation screen (design.md 5.7), or, when it cannot
// be done, why and what to do by hand (Guide).
type FFPreview struct {
	ChangeID   string        `json:"change_id"`
	Repo       termsafe.Text `json:"repo"` // owner/name of the PR's signed link
	PRNumber   int           `json:"pr_number"`
	Branch     termsafe.Text `json:"branch"`
	LocalOID   string        `json:"local_oid"`
	RemoteOID  string        `json:"remote_oid"`
	Commits    []FFCommit    `json:"commits"` // newest first
	More       int           `json:"more,omitempty"`
	URL        termsafe.Text `json:"url"`
	Worktree   termsafe.Text `json:"worktree,omitempty"` // where the branch is checked out (~ for the home folder)
	CheckedOut bool          `json:"checked_out"`
	Runs       []FFRun       `json:"runs"`
	MoreRuns   int           `json:"more_runs,omitempty"`
	Guide      *FFGuide      `json:"guide,omitempty"`
	Reopened   bool          `json:"reopened,omitempty"` // opened again because the settings changed
	// Request is what the approval runs with (the screen's memory, never the store's).
	Request outbox.FFRequest `json:"-"`
}

// FFGuide is a fast-forward that cannot be done: why, and what to do by hand (design.md 5.2).
type FFGuide struct {
	Reason string        `json:"reason"` // outbox.FFReason
	Text   termsafe.Text `json:"text"`
}

// FFResult is a fast-forward done, or stopped with the branch as it was.
type FFResult struct {
	Done     bool            `json:"done"`
	Guide    *FFGuide        `json:"guide,omitempty"`
	Warnings []termsafe.Text `json:"warnings,omitempty"`
}

// ffCommandKeyRE matches the settings the fast-forward lists that name a command.
var ffCommandKeyRE = regexp.MustCompile(`(?i)^(core\.(sshcommand|askpass)|credential\.(.*\.)?helper|filter\..*\.(clean|smudge|process)|lfs\..*|hook\..*)$`)

// FromFFRuns are runs as the screen shows them (terminal-safe, cut, the home folder as ~,
// secrets hidden), each with its use; those set in the repository first, so that the
// others cannot push them off the screen. And how many more there are than MaxPushRuns
// (what is not shown cannot be approved).
func FromFFRuns(runs []outbox.PushRun, home string) ([]FFRun, int) {
	uses := outbox.FFUses(runs)
	idx := make([]int, len(runs))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int { return rankFF(runs[a]) - rankFF(runs[b]) })
	out := []FFRun{}
	for n, i := range idx {
		if n == MaxPushRuns {
			return out, len(runs) - MaxPushRuns
		}
		p := fromPushRun(runs[i], home)
		p.Command = runs[i].Kind == outbox.RunConfig && ffCommandKeyRE.MatchString(runs[i].Name)
		out = append(out, FFRun{PushRun: p, Use: string(uses[i])})
	}
	return out, 0
}

func rankFF(r outbox.PushRun) int {
	if r.InRepo {
		return 0
	}
	return 1
}

// GuideFor is what to do by hand when a fast-forward stops for reason (design.md 5.2).
// worktree is where the branch is checked out (shown as it is; "" when it is not, or its
// place did not check out), branch the local branch, detail the stop's detail.
func GuideFor(reason outbox.FFReason, worktree, branch, detail string) *FFGuide {
	l := i18n.Default()
	at := tFFAtBranch.F(l, termsafe.Visible(branch))
	if worktree != "" {
		at = termsafe.Visible(worktree)
	}
	detail = termsafe.String(detail)
	var text string
	switch reason {
	case outbox.FFDiverged:
		text = tFFDiverged.F(l, at)
	case outbox.FFDirty:
		text = tFFDirty.F(l, at)
	case outbox.FFInProgress:
		text = tFFInProgress.F(l, at, detail)
	case outbox.FFSettings:
		text = tFFSettings.F(l, detail, at)
	case outbox.FFPathExists:
		text = tFFPathExists.F(l, detail, at)
	case outbox.FFUnsafeWorktree:
		text = tFFUnsafeWT.F(l, detail)
	case outbox.FFTooMany:
		text = tFFTooMany.F(l, outbox.MaxFFCommits, at)
	case outbox.FFNotTheRepository:
		text = tFFNotRepo.F(l, detail, at)
	case outbox.FFRemoteMoved:
		text = tFFRemote.In(l)
	case outbox.FFLocalMoved:
		text = tFFLocal.In(l)
	case outbox.FFRunsChanged:
		text = tFFRuns.In(l)
	case outbox.FFHalfMoved:
		text = tFFHalfMoved.F(l, at, detail)
	default:
		text = tFFFailed.F(l, detail, at)
	}
	return &FFGuide{Reason: string(reason), Text: termsafe.TextOf(text)}
}
