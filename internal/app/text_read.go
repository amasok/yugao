package app

import "github.com/amasok/yugao/internal/i18n"

// The texts of the reads, the syncs and the cross-repo view (diff, status, planned, cross,
// sync, theirs; Issue #46). Errors are pairs; the notes, reasons and warnings that go into a
// read model or a sync's result are written in i18n.Default() as they are made
// (openspec/changes/i18n/design.md 4.3, 4.4).
var (
	// diff.go
	tBadRange          = i18n.New("range は all・since_review・thread のどれかです", "range is one of all, since_review, thread")
	tThreadOnlyRange   = i18n.New("thread は range: thread のときだけ指定します", "thread is given only with range: thread")
	tRangeNeedsThread  = i18n.New("range: thread には thread (スレッドの id) が要ります", "range: thread needs thread (the thread's id)")
	tPathNotInDiff     = i18n.New("差分にないファイルです", "a file not in the diff")
	tNoteNoPlace       = i18n.New("このスレッドにはファイルの位置がありません", "this thread has no place in a file")
	tNoteNoCommit      = i18n.New("スレッドを立てたときのコミットが分かりません", "the commit the thread was made on is not known")
	tNoteCommitGone    = i18n.New("元のコミットが手元にありません (%s。force push で消えたかもしれません)", "the original commit is not here (%s; a force push may have removed it)")
	tNoteNoPushSince   = i18n.New("スレッドを立てたあとの push はありません", "nothing was pushed after the thread was made")
	tNoteFileSame      = i18n.New("スレッドを立てたあと、このファイルは変わっていません", "this file has not changed since the thread was made")
	tNoteNotHandedYet  = i18n.New("まだエージェントに渡していないので、全体の差分を出します", "not handed to the agent yet, so the whole diff is shown")
	tNoteRewritten     = i18n.New("前回見た head (%s) が今の head の履歴にないので、全体の差分を出します", "the head seen last time (%s) is not in the history of the head now, so the whole diff is shown")
	tNoteNoFixes       = i18n.New("このスレッドには修正コミットがありません", "this thread has no fix commits")
	tNoteFixesMissing  = i18n.NewN("変更の範囲にない (履歴の書き換えで見失った) 修正コミット %d 個は出していません", "%d fix commit not in the change's range (lost by a rewritten history) is not shown", "%d fix commits not in the change's range (lost by a rewritten history) are not shown")
	tNoteOtherCommits  = i18n.NewN("修正コミットのあいだにある、ほかのコミット %d 個の変更も含みます", "it also has the changes of %d other commit between the fix commits", "it also has the changes of %d other commits between the fix commits")
	tNoteMergesBetween = i18n.New("修正コミットのあいだにマージ (%s) があるので、マージで入った変更も含みます", "there are merges (%s) between the fix commits, so it also has what they brought in")
	tNoteNotLinear     = i18n.New("修正コミットが一本の線の上にないので、最初の修正コミットの親から変更の head まで (ほかのコミットの変更も含めて) 出します", "the fix commits are not on one line, so it shows from the first fix commit's parent to the change's head (other commits' changes too)")

	// cross.go
	tRetryIn          = i18n.NewN("%s (%d 秒後に読めます)", "%s (it can be read in %d second)", "%s (it can be read in %d seconds)")
	tCrossSyncRunning = i18n.New("取り込み中です", "syncing")
	tReading          = i18n.New("読んでいます", "reading")
	tTimedOut         = i18n.New("読めません: 時間切れ", "cannot read: out of time")
	tGitHubPaused     = i18n.New("GitHub の上限のため休んでいます", "pausing for GitHub's rate limit")
	tGitHubLow        = i18n.New("GitHub の残りが少ないので休んでいます", "pausing because little of GitHub's rate limit is left")
	tGitHubPausing    = i18n.New("GitHub の上限のため休みます", "pausing for GitHub's rate limit")
	tJustRead         = i18n.New("読んだばかりです", "just read")
	tMoreOf           = i18n.New("ほか %d 件", "%d more")
	tDirectUnknown    = i18n.New("確かめられません (%s)", "cannot be confirmed (%s)")
	tTeamUnknown      = i18n.New("チームへの依頼を確かめられませんでした (%s)。チームに依頼された PR も「指定なし」に出ています", "could not confirm the requests to teams (%s); pull requests requested of a team are shown as not requested too")
	tMineUnknown      = i18n.New("一部の自分の PR を読めませんでした (%s)", "could not read some of your pull requests (%s)")
	tSyncNoGitHub     = i18n.New("取り込めません: GitHub の owner/name が登録されていません", "cannot sync: no GitHub owner/name is registered")
	tSyncStillRuns    = i18n.New("取り込めません: 前の取り込みが戻っていません", "cannot sync: the last sync has not come back")
	tSyncCannot       = i18n.New("取り込めません: %s", "cannot sync: %s")
	tSyncTimedOut     = i18n.New("取り込めませんでした: 時間切れ", "could not sync: out of time")
	tSyncRateLimited  = i18n.New("取り込めませんでした: GitHub の上限に達しました", "could not sync: GitHub's rate limit was reached")
	tSyncUnlinked     = i18n.New("取り込めません: PR の結び付きが確かめられません。%s で開いて L で結び直してください", "cannot sync: the link to the pull request cannot be confirmed; open %s and link it again with L")
	tSyncFailed       = i18n.New("取り込めませんでした: %s", "could not sync: %s")
	tOneRepo          = i18n.New("1 つのリポジトリの画面では登録しません", "the view of one repository registers nothing")
	tMissingLocal     = i18n.New("手元にありません", "not found locally")
	tDuplicateRepo    = i18n.New("同じリポジトリが 2 つ登録されています (repos.toml を確認してください)", "the same repository is registered twice (check repos.toml)")

	// status.go, status_reviews.go
	tStatusRepoInRepo  = i18n.New("--repo はフォルダで使います", "--repo is used in a folder")
	tStatusRepoUnknown = i18n.New("登録にないリポジトリです", "not a registered repository")
	tStatusBadAuthor   = i18n.New("author は @me か GitHub のログイン名 (英数字と -、39 文字まで) です", "author is @me or a GitHub login (letters, digits and -, at most 39)")
	tStatusNoRepos     = i18n.New("このフォルダには、まだ登録したリポジトリがありません", "this folder has no registered repository yet")
	tStatusOlder       = i18n.New("版が違います (古い yugao のデータ)。yugao で開くと移せます", "another version (data of an older yugao); opening it in yugao migrates it")
	tStatusNewer       = i18n.New("版が違います (新しい yugao のデータ)", "another version (data of a newer yugao)")
	tNoReviewRepo      = i18n.New("横断の画面で GitHub の owner/name を登録したリポジトリだけ読めます", "only repositories registered with a GitHub owner/name in the cross-repo view are read")
	tReviewsNoToken    = i18n.New("gh auth login で GitHub にログインしてください", "log in to GitHub with gh auth login")
	tReviewsNoTokenGH  = i18n.New("gh (GitHub CLI) を入れて、gh auth login で GitHub にログインしてください", "install gh (GitHub CLI) and log in to GitHub with gh auth login")
	tReviewsUnread     = i18n.New("読んだ時刻のファイルを使えません: %s", "cannot use the file of the reading times: %s")

	// planned.go
	tNoPlannedPlace = i18n.New("横断の画面の p で PR 予定の場所を設定したリポジトリだけ読めます", "only repositories whose planned place is set with p in the cross-repo view are read")
	tPlannedRunning = i18n.New("PR 予定を読んでいます", "reading the planned branches")
	tCannotReadOf   = i18n.New("読めません: %s", "cannot read: %s")
	tBranchChanged  = i18n.New("ブランチが変わりました", "the branch changed")

	// sync.go
	tRepoMismatch     = i18n.New("GitHub の名前が登録と違います", "the GitHub name differs from the registered one")
	tBackoffMinutes   = i18n.NewN("GitHub の上限のため %d 分休みます", "pausing %d minute for GitHub's rate limit", "pausing %d minutes for GitHub's rate limit")
	tNoLinkKey        = i18n.New("PR の結び付きを確かめる鍵がありません。TUI で一度 PR を結んでください", "there is no key to check links to pull requests with; link a pull request once in the TUI")
	tLeaveToTUI       = i18n.New("GitHub の残りが少ないので、TUI の取り込みに任せます", "little of GitHub's rate limit is left, so syncing is left to the TUI")
	tPartlySynced     = i18n.New("大きいので一部だけ取り込みました", "large, so only part of it was synced")
	tDroppedValues    = i18n.NewN("形の違う値を %d 件写しませんでした", "%d value of the wrong form was not copied", "%d values of the wrong form were not copied")
	tMergedUnfinished = i18n.New("PR は merge されました。終わっていない送り出しを捨てると閉じます", "the pull request was merged; discarding the unfinished operations closes it")
	tNoOpenPR         = i18n.New("開いた PR がありません", "there is no open pull request")
	tLinkedElsewhere  = i18n.New("この PR はほかの変更に結ばれています", "this pull request is linked to another change")
	tNoSigner         = i18n.New("この入り口からは PR を結べません", "pull requests cannot be linked from this entry point")
	tNoOpenPROf       = i18n.New("%s → %s の%w", "%s → %s: %w")
	tManyOpenPRs      = i18n.New("%s → %s の開いた PR が %d つあります (%s)。GitHub で 1 つにしてから", "%s → %s has %d open pull requests (%s); make it one on GitHub first")

	// theirs.go
	tNoTheirs           = i18n.New("ほかの人の PR は TUI か MCP で始めてください", "start another person's pull request in the TUI or MCP")
	tNoTheirsKey        = i18n.New("PR の結び付きに署名する鍵がありません。TUI で一度ほかの人の PR を始めてください", "there is no key to sign links to pull requests with; start another person's pull request once in the TUI")
	tNeedsConfirm       = i18n.New("リポジトリの中の設定が要るので、TUI で始めてください", "it needs a setting in the repository, so start it in the TUI")
	tNotRegistered      = i18n.New("GitHub のリポジトリが分かりません", "the GitHub repository is not known")
	tTheirsUnregistered = i18n.New("このリポジトリの GitHub の名前を確かめられないので、エージェントからはほかの人の PR を始められません。TUI で始めるか、横断の画面でこのリポジトリを GitHub の名前とともに登録してください",
		"the GitHub name of this repository cannot be confirmed, so an agent cannot start another person's pull request; start it in the TUI, or register this repository with its GitHub name in the cross-repo view")
	tTheirsRepoMismatch = i18n.New("%w。エージェントからは始められないので、TUI で始めてください", "%w; an agent cannot start it, so start it in the TUI")
	tNeedsConfirmOf     = i18n.New("%s (%s)", "%s (%s)")
	tFetchSettings      = i18n.New("リポジトリの中の設定 %s がコマンドを動かすので、取ってきません", "the repository's setting %s runs a command, so it is not fetched")
	tFetchRunsChanged   = i18n.New("確かめたあとに設定が変わりました。もう一度始めてください", "the settings changed after they were confirmed; start again")
	tFetchRemoteMoved   = i18n.New("読んでいる間に PR が変わりました。もう一度やり直してください", "the pull request changed while reading; try again")
	tFetchNotRepo       = i18n.New("取り先が GitHub のリポジトリではなくなります (%s)", "it would fetch from somewhere that is not the GitHub repository (%s)")
	tFetchFailedOf      = i18n.New("PR を取ってこられません: %s", "cannot fetch the pull request: %s")
	tFetchFailed        = i18n.New("PR を取ってこられません", "cannot fetch the pull request")
	tNoTheirsLink       = i18n.New("PR の結び付きを作れません", "cannot make the link to the pull request")
	tTheirsUnread       = i18n.New("GitHub の PR が読めません", "cannot read the pull request on GitHub")
	tNewPushFetch       = i18n.New("新しい push があります。F で取ってきます", "there is a new push; F fetches it")
	tNewPushFailed      = i18n.New("新しい push を取ってこられません: %s", "cannot fetch the new push: %s")
	tNewPushNoBase      = i18n.New("新しい push の base が分かりません", "the base of the new push is not known")
	tNewHeadFailed      = i18n.New("新しい head に当て直せませんでした: %s", "could not move onto the new head: %s")
	tNotTheirs          = i18n.New("ほかの人の PR ではありません", "not another person's pull request")
	tRefsTidyFailed     = i18n.New("PR の ref を整理できませんでした", "could not tidy the pull request's refs")
	tRefsDropFailed     = i18n.New("PR の ref を消せませんでした", "could not remove the pull request's refs")
	tKeepHeadFailed     = i18n.New("前の head を残せませんでした", "could not keep the earlier head")
)
