package ghsync

import "github.com/amasok/yugao/internal/i18n"

// The texts of sending and reading GitHub, in both languages (Issue #46). What is kept (an
// operation's Report.Message and Result.Warning, the reasons of a reading of other people's
// pull requests) is written in i18n.Default() when it is written and not translated again
// when read (design.md 4.4): say and sayf.
var (
	// An operation without its payload (a stored operation of another form).
	tNoCreate        = i18n.New("PR の作成の中身がありません", "the PR creation has no content")
	tNoPush          = i18n.New("push の中身がありません", "the push has no content")
	tNoReview        = i18n.New("レビューの中身がありません", "the review has no content")
	tNoLineComment   = i18n.New("行のコメントの中身がありません", "the line comment has no content")
	tNoPending       = i18n.New("下書きのレビューの中身がありません", "the pending review has no content")
	tNoPendingBody   = i18n.New("下書きのレビューの本文の中身がありません", "the pending review's body has no content")
	tNoMerge         = i18n.New("merge の中身がありません", "the merge has no content")
	tNoLayer         = i18n.New("段の中身がありません", "the layer has no content")
	tNoEdit          = i18n.New("書き換えの中身がありません", "the rewrite has no content")
	tEditAnswerOther = i18n.New("送りましたが、GitHub の今の題と本文は承認したものと違います",
		"sent, but the title and body on GitHub now are not the ones approved")
	tNoReply         = i18n.New("返信の中身がありません", "the reply has no content")
	tNoResolve       = i18n.New("解決の中身がありません", "the resolve has no content")
	tNoRerequest     = i18n.New("再依頼の中身がありません", "the review request again has no content")
	tNoRequest       = i18n.New("レビューの依頼の中身がありません", "the review request has no content")
	tNoPushURL       = i18n.New("push 先が分かりません", "the push destination is not known")
	tUnsure          = i18n.New("送れたか分からないので確かめています", "not known whether it was sent; checking")
	tNotReachedGH    = i18n.New("GitHub につながりません: %s", "cannot reach GitHub: %s")
	tRefusedGH       = i18n.New("GitHub に断られました: %s", "GitHub refused it: %s")
	tNotReachedRemot = i18n.New("リモートにつながりません: %s", "cannot reach the remote: %s")

	// sender.go
	tRejected = i18n.New("リモートのブランチに手元にないコミットがあります。他の人のコミットなら取り込んでから、自分で rebase したなら手で `git push --force-with-lease` してから、もう一度承認してください (%s)",
		"remote branch has commits not here; merge them, or after your own rebase run `git push --force-with-lease`, then approve again (%s)")
	tPushNotThere     = i18n.New("push したのに、リモートのブランチが承認したコミットになっていません", "pushed, but the remote branch is not at the approved commit")
	tUpstreamRunsMove = i18n.New("push のときに動くものが変わったので、手元のブランチの upstream は設定しませんでした", "what runs on push changed, so the local branch's upstream was not set")
	tUpstreamFailed   = i18n.New("手元のブランチの upstream を設定できませんでした: %s", "could not set the local branch's upstream: %s")
	tRunsUnreadable   = i18n.New("push のときに動くものを読めません: %s", "cannot read what runs on push: %s")
	tRunsChanged      = i18n.New("承認したあとに内容が変わりました: push のときに動くもの", "changed since the approval: what runs on push")
	tBranchMoved      = i18n.New("push のあとにブランチが進みました (リモートは %s)", "the branch moved on after the push (the remote is at %s)")
	tNoDraft          = i18n.New("このリポジトリでは draft の PR を作れません。draft を外して承認し直してください", "this repository cannot have draft PRs; turn draft off and approve again")
	tPRExists         = i18n.New("既に PR #%d があります", "PR #%d is there already")
	tFindFailed       = i18n.New("PR を探せませんでした: %s", "could not look for the PR: %s")
	// The same text as internal/app's tViewerChanged: change both together.
	tAccountChanged = i18n.New("GitHub のアカウントが承認したときと違います (@%s → @%s)", "the GitHub account differs from when it was approved (@%s → @%s)")
	tManyPRs        = i18n.New("yugao の作った PR が 2 つ以上あります (%s)。いちばん古い #%d とつなぎました", "yugao made two or more PRs (%s); connected to the oldest, #%d")

	// merge.go, respond.go, pending.go, reviewsend.go
	tPRUnreadable      = i18n.New("GitHub の PR を読めませんでした: %s", "could not read the PR on GitHub: %s")
	tMergeUnreadable   = i18n.New("GitHub の merge の結果を読めませんでした: %s", "could not read the result of the merge on GitHub: %s")
	tOtherMerge        = i18n.New("GitHub で、ほかの merge の依頼が進んでいます", "another merge request is in progress on GitHub")
	tThreadUnreadable  = i18n.New("GitHub のスレッドを読めませんでした: %s", "could not read the thread on GitHub: %s")
	tPendingUnreadable = i18n.New("GitHub の下書きのレビューを読めませんでした: %s", "could not read the pending review on GitHub: %s")
	tPendingNotThisPR  = i18n.New("GitHub の下書きのレビューの PR が承認したものと違います", "the pending review on GitHub is of another PR than the one approved")
	tPendingOld        = i18n.New("GitHub の下書きのレビューが承認した head のものではありません。GitHub で Submit か削除をしてから、もう一度 S で", "the pending review on GitHub is not of the approved head; submit or delete it on GitHub, then press S again")

	// The review requests GitHub did not take (respond.go). The names are logins and slugs.
	tListSep      = i18n.New("・", ", ")
	tSentenceSep  = i18n.New("%s。%s", "%s. %s")
	tLostTeams    = i18n.NewN("チーム %s は依頼の一覧に見当たりません (GitHub の自動割り当てで個人に置き換わった可能性があります)", "team %s is not among the requests (GitHub's auto assignment may have put a person in its place)", "teams %s are not among the requests (GitHub's auto assignment may have put people in their place)")
	tOutsiders    = i18n.NewN("%s は協力者でないため、GitHub が依頼を受け付けませんでした", "GitHub did not take the request for %s, who is not a collaborator", "GitHub did not take the request for %s, who are not collaborators")
	tSelfAsked    = i18n.New("%s は PR を出した本人のため、GitHub が依頼を受け付けませんでした", "GitHub did not take the request for %s, the PR's author")
	tAskedOthers  = i18n.New("%s (%s には頼みました)", "%s (asked: %s)")
	tScopesNote   = i18n.New("gh のトークンに read:org の権限がないかもしれません (gh auth refresh -s read:org)", "gh's token may lack the read:org scope (gh auth refresh -s read:org)")
	tWithScopes   = i18n.New("%s (%s)", "%s (%s)")
	tRepoUnread   = i18n.New("PR を読めません (%s)", "cannot read the PRs (%s)")
	tRepoRenamed  = i18n.New("GitHub の名前が登録と違います。名前が変わったなら、x で外して a で登録し直してください", "the name on GitHub differs from the one registered; if it was renamed, remove it with x and register it again with a")
	tSearchFailed = i18n.New("検索に失敗しました", "the search failed")

	// importer.go
	tReadFailed = i18n.New("GitHub から読めませんでした: %s", "could not read from GitHub: %s")
	tHeadOfRepo = i18n.New("head が %s のブランチです", "the head is a branch of %s")
	tBaseIsRepo = i18n.New("base が %s です", "the base is %s")
	tHeadIs     = i18n.New("head が %s です", "the head is %s")
	tBadPRState = i18n.New("GitHub の PR の状態が読めません", "cannot read the PR's state on GitHub")
	tBadPRHead  = i18n.New("GitHub の PR の head が読めません", "cannot read the PR's head on GitHub")
	tBadViewer  = i18n.New("GitHub のアカウントが読めません", "cannot read the GitHub account")
	tBadPRBase  = i18n.New("GitHub の PR の base が読めません", "cannot read the PR's base on GitHub")
	tBadPR      = i18n.New("GitHub の PR が読めません", "cannot read the PR on GitHub")

	// artifacts.go
	tArtifactsPages   = i18n.New("本文が大きく、決めた回数では読み切れませんでした", "the bodies are too long to read in the requests allowed")
	tArtifactsTimeout = i18n.New("時間内に読めませんでした", "not read in time")

	// artifact_put.go
	tNoArtifactOp   = i18n.New("付ける artifact の中身がありません", "the artifact to put has no contents")
	tArtUnreadAll   = i18n.New("PR の artifacts を読み切れませんでした (多すぎるか、本文が大きすぎます)", "could not read all the PR's artifacts (too many, or their bodies are too long)")
	tArtUnreadForm  = i18n.New("PR の artifacts に、yugao の知らない形のものがあります", "some of the PR's artifacts are of a form yugao does not know")
	tArtUnreadTime  = i18n.New("PR の artifacts を時間内に読めませんでした", "the PR's artifacts were not read in time")
	tArtReadRefused = i18n.New("PR の artifacts を読めませんでした (GitHub の答え: %d)。Feature preview の Pull Request Artifacts を有効にしているか、PR に書き込めるかを確かめてください",
		"could not read the PR's artifacts (GitHub answered %d). Check that the feature preview Pull Request Artifacts is on, and that you can write to the PR")
	tArtPutRefused = i18n.New("この PR に artifact を付けられませんでした (GitHub の答え: %d)。Feature preview の Pull Request Artifacts を有効にしているか、PR に書き込めるかを確かめてください",
		"could not put the artifact on this PR (GitHub answered %d). Check that the feature preview Pull Request Artifacts is on, and that you can write to the PR")
	tArtConflict = i18n.New("同じ名前の artifact が GitHub に複数あります", "GitHub has more than one artifact of this name")
	tArtPutBad   = i18n.New("名前か本文が断られたか、短い間に書きすぎた扱いです (%s)", "the name or the body was refused, or it counts as writing too much in a short time (%s)")
	tGHWait      = i18n.New("GitHub が待つよう言っています (〜 %s)", "GitHub asks to wait (until %s)")
	// tArtAnswerOther is an answer to a put that is not what was sent (the tArtWhat…).
	tArtAnswerOther = i18n.New("送ったものと GitHub の答えが違います (%s)。違う artifact を置き換えたかもしれないので、GitHub で確かめてください",
		"GitHub's answer is not what was sent (%s). Another artifact may have been replaced: check it on GitHub")
	tArtWhatName   = i18n.New("名前", "name")
	tArtWhatMaker  = i18n.New("作った人", "author")
	tArtWhatType   = i18n.New("種類", "type")
	tArtWhatBody   = i18n.New("本文", "body")
	tArtWhatCommit = i18n.New("コミット", "commit")
	tArtWhatNumber = i18n.New("番号", "number")
	tListJoin      = i18n.New("・", ", ")
)

// say is t in the language of now, to keep.
func say(t i18n.Text) string { return t.In(i18n.Default()) }

// sayf is t with args in the language of now, clipped to keep (clip).
func sayf(t i18n.Text, args ...any) string { return clip(t.F(i18n.Default(), args...)) }
