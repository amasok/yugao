package outbox

import "github.com/amasok/yugao/internal/i18n"

// The errors of sending, the words of "what changed since the approval", the headings of
// bodies sent to GitHub and the reasons kept with an operation, in both languages (Issue
// #46, openspec/changes/archive/2026-12-20-i18n/design-github.md).
var (
	// outbox.go
	tBadSignature = i18n.New("承認の署名が合いません (この PC で承認されたものではありません)。確認の画面で承認し直してください",
		"the approval's signature does not match (it was not approved on this computer); approve it again on the confirmation screen")
	// verified.go
	tRevoked     = i18n.New("この承認は捨てたか済んだものなので送りません。確認の画面で承認し直してください", "this approval was discarded or is done, so it is not sent; approve again on the confirmation screen")
	tNone        = i18n.New("なし", "none")
	tNotPending  = i18n.New("送れる状態の操作ではありません", "the operation is not ready to send")
	tNotSending  = i18n.New("送っている操作ではありません", "the operation is not being sent")
	tNotFailed   = i18n.New("もう一度送れるのは失敗した操作だけです", "only a failed operation can be sent again")
	tFinished    = i18n.New("この操作は終わっています", "the operation is finished")
	tSending     = i18n.New("この操作は送っている途中です", "the operation is being sent")
	tWaiting     = i18n.New("GitHub が merge しています。結果が出るまで捨てられません", "GitHub is merging; it cannot be discarded until the result is known")
	tBadToken    = i18n.New("印が正しくありません", "the marker is not valid")
	tSameBranch  = i18n.New("head と base が同じか、どちらかが空です", "head and base are the same, or one of them is empty")
	tNotLoggedIn = i18n.New("GitHub にログインしていません。`gh auth login` を実行してください", "not logged in to GitHub; run `gh auth login`")
	tNoGH        = i18n.New("gh (GitHub CLI) が見つかりません。入れてから `gh auth login` を実行してください", "gh (GitHub CLI) is not found; install it and run `gh auth login`")
	tOffline     = i18n.New("GitHub につながりません", "cannot reach GitHub")
	tBadBodyLang = i18n.New("本文の言語が正しくありません", "the language of the body is not valid")

	// What changed since the approval (Changes, RespondChanges, ReviewChanges, MergeChanges).
	tChRepository    = i18n.New("リポジトリ", "repository")
	tChPushURL       = i18n.New("push 先", "push destination")
	tChBase          = i18n.New("base が %s → %s", "base %s → %s")
	tChHead          = i18n.New("head が %s → %s", "head %s → %s")
	tChLocalHead     = i18n.New("手元の head が %s → %s", "local head %s → %s")
	tChGitHubHead    = i18n.New("GitHub の head が %s → %s", "GitHub's head %s → %s")
	tChTitle         = i18n.New("題", "title")
	tChBody          = i18n.New("本文", "body")
	tChViewer        = i18n.New("GitHub のアカウント", "GitHub account")
	tChPushRuns      = i18n.New("push のときに動くもの", "what runs on push")
	tChFix           = i18n.New("@f の修正のコミット", "the fix's commits (@f)")
	tChTask          = i18n.New("Asana のタスク", "Asana task")
	tChBodyLang      = i18n.New("本文の言語", "language of the body")
	tChMode          = i18n.New("送り方", "how it is sent")
	tChPendingReview = i18n.New("GitHub の下書きのレビュー", "GitHub's pending review")
	tChThread        = i18n.New("送り先のスレッド", "thread it goes to")
	tChReplyBody     = i18n.New("返信の本文", "reply body")
	tChResolveThread = i18n.New("解決するスレッド", "thread to resolve")
	tChReviewers     = i18n.New("レビューを頼む人", "reviewers to request")
	tChEvent         = i18n.New("レビューの種類", "kind of review")
	tChLines         = i18n.New("行のコメント", "line comments")
	tChLineAt        = i18n.New("行のコメント (%s)", "line comment (%s)")
	tChMergeMethod   = i18n.New("merge の方法", "merge method")
	tChCleanup       = i18n.New("merge したあとの片付け", "cleanup after the merge")
	tChLayers        = i18n.New("入れる段", "layers to merge")

	// respond.go
	tTooManyOps    = i18n.New("一度に送れるのは %d までです。いくつか外してください", "up to %d can be sent at once; remove some")
	tBodyTooLong   = i18n.New("返信が長すぎます (印と修正コミットのリンクを足して %d 文字まで)", "the reply is too long (up to %d characters with the marker and the links to the fix commits)")
	tNothingToSend = i18n.New("送るものがありません", "there is nothing to send")

	// review.go
	tBadEvent         = i18n.New("レビューの種類が正しくありません", "the kind of review is not valid")
	tReviewEmpty      = i18n.New("本文か行のコメントが要ります", "a body or a line comment is needed")
	tTooManyLines     = i18n.New("一度に送れる行のコメントは %d までです。いくつか外してください", "up to %d line comments can be sent at once; remove some")
	tBadLine          = i18n.New("行のコメントの位置が正しくありません", "the place of the line comment is not valid")
	tTooManyReviewOps = i18n.New("一度に送れるのは %d 件までです。いくつか外してください", "up to %d can be sent at once; remove some")

	// merge.go
	tBadMethod     = i18n.New("merge の方法が正しくありません", "the merge method is not valid")
	tBadCleanup    = i18n.New("merge したあとの片付けの中身が正しくありません", "the cleanup after the merge is not valid")
	tMergeGone     = i18n.New("承認した PR が GitHub にありません", "the approved PR is not on GitHub")
	tMergeClosed   = i18n.New("PR は閉じられています", "the PR is closed")
	tMergeMoved    = i18n.New("承認したあとに PR の head / base が変わりました", "the PR's head or base changed after the approval")
	tBaseMoved     = i18n.New("GitHub で base が変わりました", "the base changed on GitHub")
	tMergedOtherAt = i18n.New("承認したものと違う head (%s) で merge されました", "merged at another head (%s) than the one approved")
	// merge_stack.go
	tBadLayers     = i18n.New("merge する段の中身が正しくありません", "the layers to merge are not valid")
	tStackMoved    = i18n.New("承認のあとで GitHub が変わりました (%s)。M で承認し直してください", "GitHub changed after the approval (%s); approve again with M")
	tStackGone     = i18n.New("段の PR を GitHub で読めません", "the PRs of the layers cannot be read on GitHub")
	tStackOther    = i18n.New("stack の並び", "the stack's order")
	tStackHead     = i18n.New("#%d の head", "head of #%d")
	tStackNotOpen  = i18n.New("#%d が開いていない", "#%d is not open")
	tStackDraft    = i18n.New("#%d が draft", "#%d is a draft")
	tStackBase     = i18n.New("#%d の base", "base of #%d")
	tStackOtherAt  = i18n.New("#%d は、承認した %s ではなく %s が入りました", "#%d: not the approved %s, but %s went in")
	tStackHalf     = i18n.New("一部だけ merge されました。%s は入っていません", "only a part was merged: %s did not go in")
	tStackNotIn    = i18n.New("GitHub が merge できませんでした。1 枚も入っていません", "GitHub could not merge; none went in")
	tStackNotInWhy = i18n.New("GitHub が merge できませんでした。1 枚も入っていません: %s", "GitHub could not merge; none went in: %s")
	tNumberSep     = i18n.New("・", ", ")
	// publish_stack.go
	tBadPubLayers   = i18n.New("出す段の中身が正しくありません", "the layers to publish are not valid")
	tChPubLayers    = i18n.New("出す段", "layers to publish")
	tChOfLayer      = i18n.New("%s の%s", "%s: %s")
	tChStacking     = i18n.New("GitHub の stack にするか", "whether it becomes a GitHub stack")
	tStackingUnread = i18n.New("GitHub の stack の並びを全部は読めませんでした", "could not read all of the stack on GitHub")
	tStackingOther  = i18n.New("GitHub の stack が、承認したときと違います", "the stack on GitHub is not the one of the approval")

	tNotMergedYet = i18n.New("PR がまだ merge されていないので、GitHub のブランチを消しません", "the PR is not merged yet, so GitHub's branch is not deleted")

	// edit.go (#166)
	tEditGone        = i18n.New("PR が見つかりません", "the PR is not found")
	tEditClosed      = i18n.New("PR が閉じられました", "the PR was closed")
	tEditMovedTitle  = i18n.New("承認の後に GitHub で題が変わりました", "the title changed on GitHub after the approval")
	tEditMovedBody   = i18n.New("承認の後に GitHub で本文が変わりました", "the body changed on GitHub after the approval")
	tEditMovedBoth   = i18n.New("承認の後に GitHub で題と本文が変わりました", "the title and body changed on GitHub after the approval")
	tEditPartly      = i18n.New("GitHub の題と本文の一部だけが承認したものになっています", "only part of the title and body on GitHub is what was approved")
	tChEditTitle     = i18n.New("題", "title")
	tChEditBody      = i18n.New("本文", "body")
	tChEditProposer  = i18n.New("案の書き手", "proposal's writer")
	tBadEditPayload  = i18n.New("書き換えの中身が正しくありません", "the rewrite is not valid")
	tEditNothingSent = i18n.New("変わっていません", "nothing changed")

	// artifact.go (#387)
	tArtNotAuthor        = i18n.New("PR の作者が、承認したときのアカウントではありません", "the PR's author is not the account of the approval")
	tArtViewerMoved      = i18n.New("GitHub のアカウントが、承認したときと違います", "the GitHub account is not the one of the approval")
	tArtAlike            = i18n.New("GitHub に、よく似た名前の自分の artifact があります", "GitHub has an artifact of yours with a name much alike")
	tArtHeadMoved        = i18n.New("承認の後に head が進みました", "the head moved after the approval")
	tArtMoved            = i18n.New("承認の後に GitHub で変わりました", "it changed on GitHub after the approval")
	tChArtViewer         = i18n.New("GitHub のアカウント", "GitHub account")
	tChArtName           = i18n.New("artifact の名前", "artifact's name")
	tChArtType           = i18n.New("artifact の種類", "artifact's type")
	tChArtBefore         = i18n.New("GitHub にあった版", "version on GitHub")
	tChArtCommit         = i18n.New("結ぶコミット", "commit bound to")
	tBadArtifactPayload  = i18n.New("artifact の中身が正しくありません", "the artifact is not valid")
	tArtifactNothingSent = i18n.New("GitHub にあるものと同じです", "the same as what is on GitHub")

	// request.go
	tBadReviewers      = i18n.New("レビューを頼む相手が正しくありません", "the reviewers to request are not valid")
	tBadReviewersCount = i18n.New("%w (1〜%d)", "%w (1 to %d)")

	// tasklink.go
	tBadTaskLink = i18n.New("Asana のタスクの URL の形が違います", "the Asana task's URL is not valid")

	// Headings in bodies sent to GitHub (design-github.md 1 章): oids and URLs are passed
	// through %s, never written inside the pair.
	tFixLink  = i18n.New("修正: [%s](%s)", "Fixed in [%s](%s)")
	tTaskLink = i18n.New("Asana のタスク: %s", "Asana: %s")
)

// Why a review body or a review is held, kept with the operation (design-pending.md 2・3
// 章). Collation.Why and Report.Message hold one written in i18n.Default() when it was
// decided (a kept text is not written again in another language, design.md 4.4).
var (
	ErrPendingGone = i18n.New("GitHub の下書きのレビューがなくなりました。承認し直してください",
		"GitHub's pending review is gone; approve again")
	// ErrPendingBody and ErrPendingNoBody do not offer to send at once: with the viewer's
	// pending review there, a review (and a reply to a review thread) cannot be (#42).
	ErrPendingBody = i18n.New("GitHub の下書きのレビューに本文があります。GitHub で Submit するか本文を消してください",
		"GitHub's pending review has a body; submit it on GitHub or remove the body")
	// ErrPendingNoBody: GitHub refuses to put a body on a pending review made without one
	// ("Could not edit a review with a missing body."); a body goes only with the pending
	// review yugao makes.
	ErrPendingNoBody = i18n.New("GitHub の下書きのレビューに本文がないため、本文は積めません。本文は GitHub の画面で書いてください",
		"GitHub's pending review has no body, so a body cannot be added to it; write the body on GitHub")
	// ErrSentBefore is why a reply is held when an earlier approval's reply of another body
	// was found on GitHub.
	ErrSentBefore = i18n.New("前に送った返信が GitHub に届いていました。内容を確かめて、要るなら承認し直してください",
		"a reply sent before had reached GitHub; check it, and approve again if needed")
	// ErrSubmitPending is why a review found pending (made, not submitted) is held.
	ErrSubmitPending = i18n.New("GitHub に提出されていない下書きのレビューが残っています。GitHub で確かめてください",
		"a pending review not submitted is left on GitHub; check it on GitHub")
)

// The confirmation screen's words when there is no link (yugao's own, never the file's),
// written in i18n.Default() where they are kept as words (TaskGID, TaskFileError.Why).
var (
	TaskNoWorktree = i18n.New("head の worktree を確かめられません", "cannot check the head's worktree")
	// TaskUnreadable takes why the file is not read.
	TaskUnreadable = i18n.New(".asana.json を読めません: %s", "cannot read .asana.json: %s")
	TaskBadForm    = i18n.New(".asana.json を読めません: 形が違います", "cannot read .asana.json: not in the expected form")
	TaskBadGID     = i18n.New(".asana.json を読めません: task が gid の形ではありません", "cannot read .asana.json: task is not a gid")
	TaskInBody     = i18n.New("本文にもう入っています", "already in the body")
	TaskTooLong    = i18n.New("本文が長いので入れられません", "the body is too long to add it")
)
