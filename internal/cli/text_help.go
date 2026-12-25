package cli

import (
	"github.com/amasok/yugao/internal/i18n"
	"github.com/spf13/cobra"
)

// The help of the commands (Short, Long and the flags' usage) is in both languages (Issue
// #46, openspec/changes/archive/2026-12-20-i18n/design.md 4.7). The Examples' command lines are shared: they
// hold no sentence to put in pairs.

// helpLang is the language the help is written in. The help is needed when the commands
// are made, before SetLang can be read from their root (they have none yet), so it is the
// default language: cmd/yugao's decideLang sets it (i18n.SetDefault) before it makes the
// commands, the same as the root's.
func helpLang() i18n.Lang { return i18n.Default() }

// help is a command's Short and Long.
type help struct{ short, long i18n.Text }

// set puts h on cmd in the help's language. Every Long is a format: one with %s takes the
// paragraph on <change> (hChangeArg) there, and a % of the text is written %%.
func (h help) set(cmd *cobra.Command) *cobra.Command {
	l := helpLang()
	cmd.Short = h.short.In(l)
	if i18n.ArgCount(h.long.In(i18n.En)) > 0 {
		cmd.Long = h.long.F(l, hChangeArg.In(l))
	} else {
		cmd.Long = h.long.F(l)
	}
	return cmd
}

// The commands' Short and Long, written in text_help_*.go (each pair is a package
// variable of its own: archtest).
var (
	hReview          = help{hReviewShort, hReviewLong}
	hReviewRefs      = help{hReviewRefsShort, hReviewRefsLong}
	hReviewPropose   = help{hReviewProposeShort, hReviewProposeLong}
	hReviewReviewers = help{hReviewReviewersShort, hReviewReviewersLong}
	hReviewStart     = help{hReviewStartShort, hReviewStartLong}
	hReviewList      = help{hReviewListShort, hReviewListLong}
	hReviewShow      = help{hReviewShowShort, hReviewShowLong}
	hReviewRestack   = help{hReviewRestackShort, hReviewRestackLong}
	hReviewDescribe  = help{hReviewDescribeShort, hReviewDescribeLong}
	hReviewRequest   = help{hReviewRequestShort, hReviewRequestLong}
	hReviewWait      = help{hReviewWaitShort, hReviewWaitLong}

	hThread           = help{hThreadShort, hThreadLong}
	hThreadAddressed  = help{hThreadAddressedShort, hThreadAddressedLong}
	hThreadList       = help{hThreadListShort, hThreadListLong}
	hThreadDraftReply = help{hThreadDraftReplyShort, hThreadDraftReplyLong}
	hThreadComment    = help{hThreadCommentShort, hThreadCommentLong}
	hThreadReply      = help{hThreadReplyShort, hThreadReplyLong}
	hDiff             = help{hDiffShort, hDiffLong}

	hAgent         = help{hAgentShort, hAgentLong}
	hAgentMessages = help{hAgentMessagesShort, hAgentMessagesLong}
	hAgentSay      = help{hAgentSayShort, hAgentSayLong}
	hDraft         = help{hDraftShort, hDraftLong}
	hDraftList     = help{hDraftListShort, hDraftListLong}
	hAgentWait     = help{hAgentWaitShort, hAgentWaitLong}
	hAgentRequests = help{hAgentRequestsShort, hAgentRequestsLong}
	hAgentTake     = help{hAgentTakeShort, hAgentTakeLong}
	hAgentFinish   = help{hAgentFinishShort, hAgentFinishLong}

	hStatus        = help{hStatusShort, hStatusLong}
	hApprovalShow  = help{hApprovalShowShort, hApprovalShowLong}
	hApprovalList  = help{hApprovalListShort, hApprovalListLong}
	hApprovalGroup = help{hApprovalGroupShort, hApprovalGroupLong}
	hEvents        = help{hEventsShort, hEventsLong}

	hRepos             = help{hReposShort, hReposLong}
	hReposList         = help{hReposListShort, hReposListLong}
	hReposSearch       = help{hReposSearchShort, hReposSearchLong}
	hReposAdd          = help{hReposAddShort, hReposAddLong}
	hReposRemove       = help{hReposRemoveShort, hReposRemoveLong}
	hReposSetWorktrees = help{hReposSetWorktreesShort, hReposSetWorktreesLong}
	hReposGet          = help{hReposGetShort, hReposGetLong}
	hReposMigrate      = help{hReposMigrateShort, hReposMigrateLong}
	hOpenspec          = help{hOpenspecShort, hOpenspecLong}
	hOpenspecList      = help{hOpenspecListShort, hOpenspecListLong}
	hOpenspecShow      = help{hOpenspecShowShort, hOpenspecShowLong}
	hArtifact          = help{hArtifactShort, hArtifactLong}
	hArtifactList      = help{hArtifactListShort, hArtifactListLong}
	hArtifactShow      = help{hArtifactShowShort, hArtifactShowLong}
	hArtifactPropose   = help{hArtifactProposeShort, hArtifactProposeLong}
)

// hl is t in the help's language: a flag's usage.
func hl(t i18n.Text) string { return t.In(helpLang()) }

var (
	// hChangeArg is how a command's [<change>] argument is read.
	hChangeArg = i18n.New(`<change> は変更の id (chg_…、または末尾の 6 字)、ブランチの名前、または
pr:<番号> (ほかの人の PR の開いた変更) です。省くと今のブランチの変更 (開いたものか、
PR を出したもの。ほかの人の PR の変更は選ばれない) です。`,
		`<change> is a change's id (chg_…, or its last 6 characters), a branch name, or
pr:<number> (the open change of another person's pull request). Without it, the change
of the current branch (open or published; never another person's pull request).`)

	// hJSON is the usage of --json.
	hJSON = i18n.New("結果を JSON で出す (MCP の同じ名前の道具と同じ形)", "print the result as JSON (the same shape as the MCP tool)")

	// The usages of --body and --body-file (bodyFlags.add): what the text is, and its most
	// in bytes.
	hBody     = i18n.New("%s (Markdown、%d バイトまで。--body-file とは一緒に使えない)", "%s (Markdown, up to %d bytes; not with --body-file)")
	hBodyFile = i18n.New("%sをこのファイルから読む (- で標準入力。%d バイトまで。--body とは一緒に使えない)", "read %s from this file (- for stdin; up to %d bytes; not with --body)")

	// --lane (AddLaneFlag).
	hLane = i18n.New("承認待ちのレーン。一覧を絞る印 (英数字で始まり、英数字と - _ . の 64 字まで)。受け付けるのは review request|describe|propose・approval group|list・agent wait・mcp・tui (と yugao だけ)・tui open・web open だけ",
		"the lane of an approval waiting, a mark to narrow the list by (a letter or digit first, then letters, digits and - _ . up to 64); only review request|describe|propose, approval group|list, agent wait, mcp, tui (and yugao alone), tui open and web open take it")
)
