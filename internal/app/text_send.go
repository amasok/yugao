package app

import (
	"strings"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The texts of the confirmation screens and of sending (publish, respond, review, merge,
// fast-forward, reviewers; Issue #46). Errors are pairs. What an outbox report keeps
// (Report.Message), the screens' warnings and notes, and the words sendOne returns are
// written in i18n.Default() as they are made (openspec/changes/archive/2026-12-20-i18n/design.md 4.4).
var (
	// publish.go
	tSendBusy         = i18n.New("別のプロセスが送っています", "another process is sending")
	tUnfinished       = i18n.New("送り出しの操作が終わっていません", "an operation to send is not finished")
	tChanged          = i18n.New("画面を開いたあとに内容が変わりました", "what the screen shows changed after it opened")
	tAgentTurnPublish = i18n.New("エージェントの番です。取り戻してから PR を出してください", "it is the agent's turn; take it back, then publish the pull request")
	tNotGitHub        = i18n.New("GitHub のリポジトリではありません (レビューを始めたときの remote が github.com ではありません)", "not a GitHub repository (the remote was not github.com when the review started)")
	tRemoteChanged    = i18n.New("remote が始めたときと違います", "the remote differs from when the review started")
	tNoTrackingBase   = i18n.New("base の remote 追跡のブランチがありません。git fetch してから開いてください", "the base has no remote-tracking branch; run git fetch, then open it")
	tBaseNotOnGitHub  = i18n.New("手元の base に、GitHub にないコミットがあります。git fetch してから、手元の base (remote 追跡のブランチがない bare では base のブランチ) を GitHub の base に合わせて、開き直してください",
		"the local base has commits GitHub does not have; run git fetch, set the local base (in a bare repository without remote-tracking branches, the base branch) to GitHub's base, then open it again")
	tNothingToRetry   = i18n.New("もう一度送れる操作がありません", "there is no operation to send again")
	tNothingToDiscard = i18n.New("捨てる操作がありません", "there is no operation to discard")
	tTooManyPushRuns  = i18n.New("push のときに動くフックと設定が %d 件より多く、確認の画面に出しきれません。減らしてから開き直してください", "more than %d hooks and settings run on push, more than the confirmation screen shows; reduce them and open it again")
	tChangedBy        = i18n.New("%w (%s: %s)", "%w (%s: %s)")
	tPushRunsWhat     = i18n.New("push のときに動くフックと設定", "the hooks and settings run on push")
	tTooManyRequests  = i18n.New("一度に頼めるのは %d までです", "at most %d can be asked at once")
	tTooManyReviewers = i18n.New("一度に頼めるのは %d 人までです", "at most %d people can be asked at once")
	tPRNotOpenErr     = i18n.New("PR が開いていません", "the pull request is not open")

	// approve_all.go
	tStillSending = i18n.New("まだ送っている途中です。送り終えてから承認してください", "still sending; approve when it is done")
	tNotSeen      = i18n.New("まだ見ていないものがあります", "there is something you have not looked at yet")
	tNotSeenN     = i18n.NewN("まだ見ていないものが %d 件あるので、何も承認していません。開いて確かめてください", "nothing was approved: %d thing has not been looked at yet; open it first",
		"nothing was approved: %d things have not been looked at yet; open them first")
	tLabelSplit   = i18n.New("一緒に頼まれた件の片方だけは承認できません", "items asked for together cannot be approved one without the other")
	tLabelSplitOf = i18n.New("%w (group: %s)", "%w (group: %s)")
	// (of a screen of its own, where the others cannot be put in)
	tLabelSplitOwn = i18n.New("%w。「送るもの」(S) の X でまとめての依頼を捨てると、別々に承認できます", "%w; X on what to send (S) discards the request to do them together, and each can be approved by itself")
	tNeedsPush     = i18n.New("返信に付く修正コミットが、まだ GitHub にありません。push と一緒に送れます", "a fix commit linked in what is sent is not on GitHub yet; send them together with the push")
	// send_list.go
	tSeveralLayers = i18n.New("下の層と一緒に PR を出します (層の画面で承認します)", "it is published with the layers under it, approved on their own screen")

	// send_together.go
	tOtherGroup = i18n.New("ほかのまとめての依頼に入っています。いまの依頼を送るか捨てる (X) と選べます", "it is asked for in another group; send or discard (X) this one first")
	tHeadHasPR  = i18n.New("この head の PR #%d がもうあります。開いて B でつなげます", "there is a pull request #%d of this head already; open it and connect it with B")

	tAlreadyAsked = i18n.New("頼み済みです", "asked already")
	tOnlyLeft     = i18n.New("前の承認の残りです。いまは送るものがありません (x でやめられます)", "left of an earlier approval; there is nothing of it to send now (x gives it up)")
	tUnknownSeen  = i18n.New("見たかを確かめられない操作です (%q)", "an operation that cannot be checked as seen (%q)")

	// The held and failed operations in the way (stuckGuide), and what to press (#24).
	tStuckHeldFailedMerge = i18n.New("保留・失敗の merge ", "held and failed merges")
	tStuckFailedMerge     = i18n.New("失敗した merge ", "failed merges")
	tStuckHeldMerge       = i18n.New("保留の merge ", "held merges")
	tStuckHeldFailedOps   = i18n.New("保留・失敗の送り出しの操作", "held and failed operations to send")
	tStuckFailedOps       = i18n.New("失敗した送り出しの操作", "failed operations to send")
	tStuckHeldOps         = i18n.New("保留の送り出しの操作", "held operations to send")
	tStuckGuide           = i18n.New("%sがあります。x で%sを捨ててから F で取り込んでください", "there are %s; discard the %s with x, then pull with F")
	tStuckGuideRetry      = i18n.New("%sがあります。r でもう一度送るか、x で%sを捨ててから F で取り込んでください", "there are %s; send them again with r, or discard the %s with x, then pull with F")
	tSendingThenFF        = i18n.New("送り出しの途中です。送り終えてから F で取り込んでください (止まっているときは r で送る)", "sending is under way; when it is done, pull with F (send with r when it stopped)")
	tGitHubAheadStuck     = i18n.New("GitHub のブランチに手元にないコミットがあります。%s", "GitHub's branch has commits not here (%s)")

	// The words an outbox report keeps.
	tUnknownApproval   = i18n.New("知らない種類の承認です", "an approval of an unknown kind")
	tUnknownOp         = i18n.New("知らない種類の操作です", "an operation of an unknown kind")
	tRepoMoved         = i18n.New("リポジトリが承認したときと違います", "the repository differs from when it was approved")
	tLookingIncomplete = i18n.New("送れたか分からないので確かめていますが、ブランチの PR を読み切れません", "not known whether it was sent, so it is being checked, but not every pull request of the branch could be read")
	tLooking           = i18n.New("送れたか分からないので確かめています", "not known whether it was sent, so it is being checked")
	tChangedAfter      = i18n.New("承認したあとに内容が変わりました: %s", "what was approved changed after the approval: %s")
	tPushTo            = i18n.New("push 先 (%s)", "where it pushes (%s)")
	tViewerChanged     = i18n.New("GitHub のアカウントが承認したときと違います (@%s → @%s)", "the GitHub account differs from when it was approved (@%s → @%s)")
	tNotThisPR         = i18n.New("送り先のスレッドがこの PR のものではありません", "the thread it goes to is not this pull request's")
	tPRNotRead         = i18n.New("GitHub でこの PR を確かめられません", "this pull request cannot be checked on GitHub")
	tCannotReplyNow    = i18n.New("GitHub でこのスレッドに返信できなくなりました", "this thread can no longer be replied to on GitHub")
	tThreadGone        = i18n.New("GitHub にこのスレッドがありません", "GitHub does not have this thread")
	tLinkChanged       = i18n.New("PR とのつながりの署名が合いません (B でつなぎ直してください)", "the signature of the connection to the pull request does not match (connect it again with B)")
	tNoRespondPayload  = i18n.New("返信の中身がありません", "the response has no contents")
	tNoReviewPayload   = i18n.New("レビューの中身がありません", "the review has no contents")
	tNoMergePayload    = i18n.New("merge の中身がありません", "the merge has no contents")
	tNoRequestPayload  = i18n.New("レビューの依頼の中身がありません", "the review request has no contents")
	tCannotReadBranch  = i18n.New("GitHub のブランチを読めません: %s", "cannot read GitHub's branch: %s")
	tBehindPush        = i18n.New("push が届いていないので、送っていません", "not sent: the push did not reach GitHub")
	tBehind            = i18n.New("先に送るものが届いていないので、送っていません", "not sent: what goes before it did not reach GitHub")
	tPushedMoved       = i18n.New("push したあとに GitHub のブランチが動いたので、送っていません", "not sent: GitHub's branch moved after the push")
	tAuthorPushed      = i18n.New("作者が push しました。もう一度 S で開いてください", "the author pushed; open it again with S")
	tNoCreateYet       = i18n.New("PR の作成が済んでいません", "the pull request is not made yet")
	tOtherPR           = i18n.New("送り先の PR が、この承認で作った PR と違います", "the pull request it goes to is not the one this approval made")
	tRequestRefused    = i18n.New("PR は出しました。レビューの依頼は送れませんでした: %s", "the pull request was published; the review request could not be sent: %s")
	tRequestRefusedS   = i18n.New("PR は出しました。レビューの依頼は送れませんでした: %s (S で頼み直せます)", "the pull request was published; the review request could not be sent: %s (ask again with S)")
	tRequestWhom       = i18n.New("レビューを頼む相手", "who is asked to review")

	// respond.go
	tGitHubAhead      = i18n.New("GitHub のブランチに手元にないコミットがあります。F で取り込んでから開いてください", "GitHub's branch has commits not here; pull them with F, then open it")
	tNoRemoteBranch   = i18n.New("GitHub に PR のブランチがありません", "GitHub does not have the pull request's branch")
	tAgentTurnRespond = i18n.New("エージェントの番です。取り戻してから送ってください", "it is the agent's turn; take it back, then send")
	tPendingHasBody   = i18n.New("GitHub の下書きのレビューに本文があります。本文を外すか、GitHub で Submit するか本文を消してください", "GitHub's pending review has a body; leave the body out, or submit it or delete its body on GitHub")
	tNoRespondSender  = i18n.New("返信を送る仕組みがありません", "there is nothing to send responses with")
	tConversation     = i18n.New("会話", "conversation")
	tThreadWord       = i18n.New("スレッド", "thread")
	tCannotReply      = i18n.New("GitHub でこのスレッドに返信できません", "this thread cannot be replied to on GitHub")
	tCannotResolveCv  = i18n.New("会話は解決できません", "a conversation cannot be resolved")
	tCannotResolve    = i18n.New("GitHub でこのスレッドを解決できません", "this thread cannot be resolved on GitHub")
	tThreadsLeft      = i18n.NewN("未対応の GitHub のスレッドが %d 件あります (送らずに残ります)", "%d GitHub thread is not answered (it stays, not sent)", "%d GitHub threads are not answered (they stay, not sent)")
	tRespondUnshown   = i18n.NewN("GitHub のこの PR に見つからないスレッドの下書き・解決 %d 件は出していません", "%d draft or resolve of a thread not found on this pull request on GitHub is not shown", "%d drafts and resolves of threads not found on this pull request on GitHub are not shown")

	// review_send.go
	tTheirsPushed   = i18n.New("GitHub の PR に新しい push があります。F で取ってきてから S で開いてください", "the pull request on GitHub has a new push; fetch it with F, then open with S")
	tPendingExists  = i18n.New("GitHub に下書きのレビューがあります。p で積むに切り替えるか、GitHub で Submit か削除をしてから", "there is a pending review on GitHub; switch to stacking with p, or submit or delete it on GitHub first")
	tLinesBlocked   = i18n.New("GitHub の下書きのレビューは古いコミットのものです。行のコメントを外すか、GitHub で Submit か削除をしてから", "GitHub's pending review is of an older commit; leave the line comments out, or submit or delete it on GitHub first")
	tOutOfDiff      = i18n.New("位置が差分の外になりました", "the place is out of the diff now")
	tNoReviewSender = i18n.New("レビューを送る仕組みがありません", "there is nothing to send reviews with")
	tBodyLabel      = i18n.New("本文", "body")
	tTooManyLines   = i18n.New("行のコメントは一度に %d までです (下書きは %d)", "at most %d line comments at once (%d drafts)")
	tPendingWarn    = i18n.NewN("GitHub に下書きのレビューがあります (コメント %d 件)", "there is a pending review on GitHub (%d comment)", "there is a pending review on GitHub (%d comments)")
	tOldBodyUnused  = i18n.New("前の head (%s) への agent の案は使っていません。レビュー全体のコメントは 5 agent で (a / x)", "the agent's proposal for an earlier head (%s) is not used; its review comment is in 5 agent (a / x)")
	tOldBodyKept    = i18n.New("レビュー全体のコメントは前の head (%s) のときの文です。今の版に合うか確かめてください", "the review comment was written at an earlier head (%s); check that it still fits the current version")
	tReplyEmpty     = i18n.New("返信が空です", "the reply is empty")
	tBodyUnshown    = i18n.New("本文を書き直してください (画面で消える字 U+FE0F などがあります)", "rewrite the body: it has characters the screen drops (such as U+FE0F)")
	tBodyMarkers    = i18n.New("本文を書き直してください (yugao の印 <!-- yugao:op=… --> に読める部分が残ります)", "rewrite the body: a part of it still reads as yugao's marker (<!-- yugao:op=… -->)")
	tResolvedOnGH   = i18n.New("GitHub で解決済みです", "resolved on GitHub")
	tReviewUnshown  = i18n.NewN("GitHub のこの PR に見つからないスレッドの返信・解決 %d 件は出していません", "%d reply or resolve of a thread not found on this pull request on GitHub is not shown", "%d replies and resolves of threads not found on this pull request on GitHub are not shown")

	// merge.go
	tMergeBlocked    = i18n.New("merge できません: %s", "cannot merge: %s")
	tWhyDraft        = i18n.New("draft の PR です。GitHub で Ready for review にしてから", "a draft pull request; make it Ready for review on GitHub first")
	tWhyAgentTurn    = i18n.New("エージェントの番です。取り戻してから", "it is the agent's turn; take it back first")
	tWhyUnpushed     = i18n.New("push していないコミットがあります。S で送ってから", "there are commits not pushed; send them with S first")
	tWhyGitHubAhead  = i18n.New("GitHub のブランチに手元にないコミットがあります。F で取り込んでから", "GitHub's branch has commits not here; pull them with F first")
	tWhyHeadsDiffer  = i18n.New("手元と GitHub の head が違います", "the local head and GitHub's differ")
	tWhyNoHead       = i18n.New("GitHub の head を読めませんでした", "could not read GitHub's head")
	tWhyUnfinished   = i18n.New("終わっていない送り出しの操作があります。送り終えるか、x で捨ててから", "there are operations to send not finished; finish sending them, or discard them with x first")
	tWhyChanges      = i18n.New("変更の依頼が残っています", "changes are still requested")
	tWhyBlocked      = i18n.New("保護のルールで止まっています (必須のレビュー・必須の check など)", "blocked by protection rules (required reviews, required checks and so on)")
	tWhyBehind       = i18n.New("base より遅れています", "behind the base")
	tWhyDirty        = i18n.New("conflict があります", "there are conflicts")
	tWhyUnknown      = i18n.New("GitHub が計算中です。少し待ってから", "GitHub is still computing; wait a little first")
	tWhyNotMergeable = i18n.New("GitHub が merge できると言っていません", "GitHub does not say it can be merged")
	tWhyChecks       = i18n.New("CI が成功していません", "CI has not passed")
	tWhyReviewReq    = i18n.New("必須のレビューが残っています", "required reviews are still missing")
	tWhyNoMethod     = i18n.New("このリポジトリで使える merge の方法がありません", "this repository allows no merge method")
	tWhyBaseMoved    = i18n.New("PR の base がつないだときと違います", "the pull request's base differs from when it was connected")
	tMergeLowerOpen  = i18n.New("merge できません: 下の #%d を先に merge します (base の %s は、開いている #%d のブランチです)。この PR だけを先に入れるなら、GitHub で merge できます (o で開く)",
		"cannot merge: #%d below is merged first (the base %s is the branch of #%d, which is open). To merge this pull request alone first, merge it on GitHub (o opens it)")
	tMergeBaseMerged = i18n.New("merge できません: base の %s は merge 済みの #%d のブランチです。GitHub で base を変えてから、b で合わせます (o で PR を開く。そのまま入れるなら GitHub で merge できます)",
		"cannot merge: the base %s is the branch of #%d, which is merged. Change the base on GitHub, then align it with b (o opens the pull request; to merge it as it is, merge it on GitHub)")
	tChecksFailedOf   = i18n.New("必須でない check が失敗しています: %s", "checks that are not required failed: %s")
	tChecksRunningOf  = i18n.New("必須でない check が実行中です: %s", "checks that are not required are running: %s")
	tChecksRunning    = i18n.New("必須でない check が実行中です", "checks that are not required are running")
	tChecksFailed     = i18n.New("必須でない check が失敗しています", "checks that are not required failed")
	tNoMergeSender    = i18n.New("merge する仕組みがありません", "there is nothing to merge with")
	tMergeAgainWarn   = i18n.New("保留・失敗した merge の操作は、承認し直すと捨てます", "approving again discards the held or failed merge")
	tLocalThreads     = i18n.NewN("ローカルのやりとり %d 件は、変更を閉じたあとも読めます", "%d local conversation can still be read after the change is closed", "%d local conversations can still be read after the change is closed")
	tLocalThreadsOpen = i18n.NewN("ローカルのやりとり %d 件は、変更を閉じたあとも読めます (未解決 %d 件)", "%d local conversation can still be read after the change is closed (%d not resolved)", "%d local conversations can still be read after the change is closed (%d not resolved)")

	// fastforward.go
	tNoPRLink         = i18n.New("PR とのつながりの署名を確かめられません (B でつなぎ直してください)", "the signature of the connection to the pull request cannot be checked (connect it again with B)")
	tPRClosed         = i18n.New("PR は閉じられています", "the pull request is closed")
	tNothingToFF      = i18n.New("GitHub のブランチに手元にないコミットはありません", "GitHub's branch has no commit that is not here")
	tHeadBranchDiffer = i18n.New("PR の head のブランチが変更のブランチと違います", "the pull request's head branch is not the change's branch")
	tNotPublished     = i18n.New("PR を出した変更ではありません", "the change has no pull request")
	tHeadNotOID       = i18n.New("GitHub の head が oid ではありません", "GitHub's head is not an oid")
	tTooManySettings  = i18n.New("確認の画面に出しきれない %d 件より多い設定", "more than %d settings, more than the confirmation screen shows")
	tNotFFScreen      = i18n.New("早送りできない画面です", "a screen that cannot fast-forward")
	tFFCleanFailed    = i18n.New("前の早送りの残りを消せませんでした: %s", "could not remove what the last fast-forward left: %s")
	tFFRefreshFailed  = i18n.New("頭を読み直せませんでした: %s", "could not read the head again: %s")

	// reviewers.go
	tLookupTooSoon    = i18n.New("名前の問い合わせは 1 秒に 1 回までです。少し待ってから入れてください", "a name is looked up at most once a second; wait a little, then type it")
	tPickedUnknown    = i18n.New("確認の画面に出していないレビュアーです。開き直してください", "a reviewer the confirmation screen did not show; open it again")
	tProposalsUnread  = i18n.New("エージェントの案を読めないので使いません", "the agent's proposals cannot be read, so they are not used")
	tProposalsDropped = i18n.NewN("案のうち %d 件は形が違うので使いません", "%d proposal is not of the right form, so it is not used", "%d proposals are not of the right form, so they are not used")
	tAskSelf          = i18n.New("自分 (GitHub のアカウント) にはレビューを頼めません", "you (the GitHub account) cannot be asked to review")
	tUnconfirmedName  = i18n.New("%s: %s", "%s: %s")

	// approval_local.go
	tLocalAhead       = i18n.NewN("手元の %s は %s より %d コミット先", "the local %s is ahead of %s by %d commit", "the local %s is ahead of %s by %d commits")
	tLocalBehind      = i18n.NewN("手元の %s は %s より %d コミット後ろ", "the local %s is behind %s by %d commit", "the local %s is behind %s by %d commits")
	tLocalNotCompared = i18n.New("手元の %s を %s と比べられませんでした", "could not compare the local %s with %s")
	tCIFailed         = i18n.New("CI が失敗しています", "CI failed")
	tCIFailedOf       = i18n.New("CI が失敗しています (%s)", "CI failed (%s)")
)

// tWithdrawn is what the overview and the screen to send tell of the drafts an agent withdrew.
var tWithdrawn = i18n.NewN("エージェントが案を %d 件取り下げています (agent タブで読んで戻せます)",
	"the agent withdrew %d draft (read and restore it on the agent tab)",
	"the agent withdrew %d drafts (read and restore them on the agent tab)")

// WithdrawnNote is that an agent withdrew n drafts the user has not put back.
func WithdrawnNote(l i18n.Lang, n int) string { return tWithdrawn.N(l, n, n) }

var (
	// tSuggested is what the overview and the screen to send tell of the accepted drafts whose
	// withdrawing an agent suggests.
	tSuggested = i18n.NewN("受け入れた案 %d 件に、agent の取り下げの提案があります (理由は agent タブ)",
		"the agent suggests withdrawing %d accepted draft (why: the agent tab)",
		"the agent suggests withdrawing %d accepted drafts (why: the agent tab)")
	tRetrySuggested = i18n.New("取り下げの提案が付いた案があるので送り直していません。agent タブで u (残す) か x (取り下げる) を押してください",
		"not sent again: withdrawing a draft in it is suggested. Press u (keep) or x (withdraw) on the agent tab")
)

// SuggestedNote is that an agent suggests withdrawing n drafts the user accepted.
func SuggestedNote(l i18n.Lang, n int) string { return tSuggested.N(l, n, n) }

// joined is list joined with the list separator of i18n.Default().
func joined(list []string) string { return strings.Join(list, tListJoin.In(i18n.Default())) }

// changedAfter is what a report keeps when what was approved changed: what changed, in
// i18n.Default().
func changedAfter(what string) string { return tChangedAfter.F(i18n.Default(), what) }

// changedAfterErr is changedAfter of an error that stopped reading what was approved.
func changedAfterErr(err error) string {
	l := i18n.Default()
	return termsafe.String(tChangedAfter.F(l, i18n.Message(l, err)))
}

// viewerChanged is what a report keeps when the token is another account's than approved.
func viewerChanged(was, now string) string {
	return termsafe.String(tViewerChanged.F(i18n.Default(), was, now))
}
