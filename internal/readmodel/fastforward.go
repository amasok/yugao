package readmodel

import (
	"fmt"
	"regexp"
	"slices"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/termsafe"
)

// FFCommit is a commit only GitHub's branch has, as the fast-forward's screen lists it.
type FFCommit struct {
	OID      string `json:"oid"`
	Headline string `json:"headline"`
	Author   string `json:"author"` // GitHub's login, "" when the commit's author is no GitHub user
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
	ChangeID   string     `json:"change_id"`
	Repo       string     `json:"repo"` // owner/name of the PR's signed link
	PRNumber   int        `json:"pr_number"`
	Branch     string     `json:"branch"`
	LocalOID   string     `json:"local_oid"`
	RemoteOID  string     `json:"remote_oid"`
	Commits    []FFCommit `json:"commits"` // newest first
	More       int        `json:"more,omitempty"`
	URL        string     `json:"url"`
	Worktree   string     `json:"worktree,omitempty"` // where the branch is checked out (~ for the home folder)
	CheckedOut bool       `json:"checked_out"`
	Runs       []FFRun    `json:"runs"`
	MoreRuns   int        `json:"more_runs,omitempty"`
	Guide      *FFGuide   `json:"guide,omitempty"`
	Reopened   bool       `json:"reopened,omitempty"` // opened again because the settings changed
	// Request is what the approval runs with (the screen's memory, never the store's).
	Request outbox.FFRequest `json:"-"`
}

// FFGuide is a fast-forward that cannot be done: why, and what to do by hand (design.md 5.2).
type FFGuide struct {
	Reason string `json:"reason"` // outbox.FFReason
	Text   string `json:"text"`
}

// FFResult is a fast-forward done, or stopped with the branch as it was.
type FFResult struct {
	Done     bool     `json:"done"`
	Guide    *FFGuide `json:"guide,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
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
	at := "ブランチ " + termsafe.Visible(branch) + " をチェックアウトした作業ツリー"
	if worktree != "" {
		at = termsafe.Visible(worktree)
	}
	detail = termsafe.String(detail)
	var text string
	switch reason {
	case outbox.FFDiverged:
		text = fmt.Sprintf("手元にも未 push のコミットがあり、早送りできません。%s で `git pull --rebase` (GitHub の提案の反映などを取り込み、手元の修正コミットをその上に積み直す)。積み直すと明示の結び付けは外れるので、エージェントに mark_addressed し直してもらってください", at)
	case outbox.FFDirty:
		text = fmt.Sprintf("%s に commit していない変更があります。commit するか片付けてから F (手で取り込むなら `git pull --ff-only`)", at)
	case outbox.FFInProgress:
		text = fmt.Sprintf("%s で途中の操作 (%s) があります。終わらせるか止めてから F (手で取り込むなら `git pull --ff-only`)", at, detail)
	case outbox.FFSettings:
		text = fmt.Sprintf("リポジトリの中の設定 (%s) がコマンドを動かすため、yugao は早送りしません。%s で手で `git pull --ff-only` を", detail, at)
	case outbox.FFPathExists:
		text = fmt.Sprintf("取り込むコミットが足すパス %s に、手元のファイルがあります (ignore されたファイルを git は上書きします)。片付けてから F か、%s で手で `git pull --ff-only` を", detail, at)
	case outbox.FFUnsafeWorktree:
		text = fmt.Sprintf("作業ツリーの場所を確かめられませんでした (%s)。手で `git pull --ff-only` を", detail)
	case outbox.FFTooMany:
		text = fmt.Sprintf("取り込むコミットが多すぎます (%d より多い)。%s で手で `git pull --ff-only` を", outbox.MaxFFCommits, at)
	case outbox.FFNotTheRepository:
		text = fmt.Sprintf("git の設定 (url.*.insteadOf) が取り先を GitHub の外 (%s) に向けるため、取り込みません。%s で手で `git pull --ff-only` を", detail, at)
	case outbox.FFRemoteMoved:
		text = "GitHub のブランチが進みました。もう一度 F を"
	case outbox.FFLocalMoved:
		text = "手元のブランチが動きました。もう一度 F を"
	case outbox.FFRunsChanged:
		text = "設定が変わりました。確かめ直してください"
	default:
		text = fmt.Sprintf("取り込めませんでした (%s)。%s で手で `git pull --ff-only` を", detail, at)
	}
	return &FFGuide{Reason: string(reason), Text: text}
}
