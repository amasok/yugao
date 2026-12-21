package app

import "github.com/amasok/yugao/internal/i18n"

// The texts of app's common errors and reads (Issue #46): errors are pairs, written by
// whoever shows them (i18n.Message); what goes into a read model's field is written in
// i18n.Default() (openspec/changes/archive/2026-12-20-i18n/design.md 4.3).
var (
	// app.go
	tChangeNotFound  = i18n.New("変更が見つかりません", "change not found")
	tThreadNotFound  = i18n.New("スレッドが見つかりません", "thread not found")
	tCommentNotFound = i18n.New("コメントが見つかりません", "comment not found")
	tAmbiguous       = i18n.New("末尾の 6 字に合うものが 2 つ以上あります。id を全部書いてください", "two or more match the last 6 characters; write the whole id")
	tHeadMoved       = i18n.New("読んでいる間に変更の head が変わりました。もう一度やり直してください", "the change's head moved while reading; try again")
	tNoBranchReview  = i18n.New("このブランチのレビューがありません (%s)。yugao review start で始めるか、変更の id かブランチの名前を指定してください",
		"there is no review of this branch (%s); start one with yugao review start, or give a change's id or a branch's name")

	// addressed.go
	tNothingAddressed = i18n.New("commits か body のどちらかが要ります", "commits or body is needed")
	tMergeFix         = i18n.New("merge のコミットは修正コミットとして結べません", "a merge commit cannot be linked as a fix commit")
	tCommitOutOfRange = i18n.New("コミット %s は変更の範囲 (base から head まで) にありません", "commit %s is not in the change's range (from base to head)")

	// review.go
	tDiffMoved          = i18n.New("差分が新しくなりました。位置を確かめてから、もう一度保存してください", "the diff is newer; check the place and save again")
	tUnsafePath         = i18n.New("このファイル名にはコメントを付けられません", "this file name cannot have a comment")
	tLineNoPath         = i18n.New("行を指定するときはパスも要ります", "a line needs a path too")
	tNoLine             = i18n.New("パスを指定するときは行も要ります", "a path needs a line too")
	tNothingToDescribe  = i18n.New("題か説明のどちらかを指定してください", "give a title or a description")
	tTooManyProposeArgs = i18n.New("%w (%d 件まで)", "%w (at most %d)")

	// query.go
	tBadState = i18n.New("state は open・addressed・resolved・all のどれか、または new・unreplied・waiting・fixed・resolved・others を , で並べたものです",
		"state is one of open, addressed, resolved, all, or a comma-separated list of new, unreplied, waiting, fixed, resolved, others")
	tBadOrigin   = i18n.New("origin は local・github・all のどれかです", "origin is one of local, github, all")
	tFileTooBig  = i18n.New("ファイルが大きすぎます", "the file is too large")
	tWaitRange   = i18n.New("timeout_sec は 1〜1800 です", "timeout_sec is 1 to 1800")
	tNoGit       = i18n.New("横断の画面では git を動かしません", "the cross-repo view runs no git")
	tNotReadYet  = i18n.New("PR の値をまだ取り込んでいません (TUI で開くと取り込みます)", "the pull request's values are not synced yet (opening it in the TUI syncs them)")
	tBadScreen   = i18n.New("承認できない画面です (%T)", "a screen that cannot be approved (%T)")
	tBadScreenQ  = i18n.New("承認できない画面です (%q)", "a screen that cannot be approved (%q)")
	tReasonsJoin = i18n.New("。", "; ")
	tNumsJoin    = i18n.New("・", ", ")
	tWithDetail  = i18n.New("%w (%s)", "%w (%s)")
	tListJoin    = i18n.New("、", ", ")

	// origincode.go (OriginCode.Missing)
	tOriginNoCommit = i18n.New("元のコミットが手元にありません", "the original commit is not here")
	tOriginTooLarge = i18n.New("ファイルが大きすぎるので抜き出しません", "the file is too large to take lines from")
	tOriginNoFile   = i18n.New("元のコミットからファイルを読めませんでした", "could not read the file from the original commit")
	tOriginNoLine   = i18n.New("元のコミットにこの位置の行がありません", "the original commit has no line at this place")
	tOriginBinary   = i18n.New("バイナリのファイルなので抜き出しません", "the file is binary; no lines are taken from it")
	tHeadNoCommit   = i18n.New("head のコミットが手元にありません", "the head commit is not here")
	tHeadNoFile     = i18n.New("head からファイルを読めませんでした", "could not read the file from the head")
	tHeadNoLine     = i18n.New("今の head にこの位置の行がありません", "the head has no line at this place")

	// webactor.go, webapprove.go, webregister.go
	tWebApproveNeedsProof  = i18n.New("ブラウザの承認は本人確認を通してだけできます", "the browser approves only through the passkey check")
	tWebOnly               = i18n.New("本人確認つきの承認は、ブラウザの承認だけです", "only the browser approves with the passkey check")
	tWebProof              = i18n.New("本人確認の結果が正しくありません", "the passkey check's result is not valid")
	tNotInChallenge        = i18n.New("本人確認した画面に入っていません", "not one of the screens the passkey check covered")
	tChangedSinceProof     = i18n.New("本人確認のあとに変わりました: %w", "changed after the passkey check: %w")
	tNoWebCredentials      = i18n.New("本人確認の鍵がありません。TUI の W で登録してください", "there is no passkey; register one with W in the TUI")
	tChallengeInput        = i18n.New("承認する画面の一覧が正しくありません", "the list of screens to approve is not valid")
	tRegistrationInterrupt = i18n.New("登録の画面に割り込みがありました。登録しませんでした", "a request broke into the registration; nothing was registered")
	tRegistrationTimeout   = i18n.New("時間内に登録が届きませんでした。登録しませんでした", "the registration did not come in time; nothing was registered")

	// refresh.go (warnings)
	tWarnNotOurThread = i18n.New("コミット %s の %s: %s はこの変更のスレッドではないので結びません", "commit %s's %s: %s is not a thread of this change, so it is not linked")
	tWarnTooManyFixes = i18n.New("スレッド %s の修正コミットが多すぎるので、コミット %s は結びません", "thread %s has too many fix commits, so commit %s is not linked")
)
