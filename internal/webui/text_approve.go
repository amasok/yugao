package webui

import (
	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The texts of `yugao web` (openspec/changes/archive/2026-12-20-i18n/design.md 4.5): the page's refusals and
// results (design-web.md 2 章), the screens' why-nots and the server's log, in the
// process's language (Options.Lang). The page's fixed words are app.js's pairs.

// The words the page shows (design-web.md 2 章).
var (
	msgChanged    = i18n.New("中身が変わりました。見直してください", "the content changed; look it over again")
	msgClosed     = i18n.New("閉じました (このリポジトリの段を閉じたため、承認していません)", "closed (the repository's section was closed, so it was not approved)")
	msgBadProof   = i18n.New("本人確認の結果が正しくありません", "the result of the identity check is not right")
	msgCopiedKey  = i18n.New("鍵が写された疑いがあります。TUI の W で鍵を確かめてください", "the key may have been copied; check the keys with W in the TUI")
	msgNoSession  = i18n.New("本人確認ができませんでした。もう一度押してください", "the identity check did not complete; press again")
	msgBusy       = i18n.New("ほかの承認を進めています。終わってからもう一度押してください", "another approval is in progress; press again once it is done")
	msgNotWebable = i18n.New("この画面はブラウザで承認できません。TUI で承認してください", "this screen cannot be approved in the browser; approve it in the TUI")

	// The groups (#213).
	msgGroupChanged  = i18n.New("組が変わりました。見直してください", "the group changed; look it over again")
	msgGroupGone     = i18n.New("その組は一覧にありません。一覧を読み直してください", "that group is not in the list; read the list again")
	msgGroupMixed    = i18n.New("組の承認には、その組の承認に入る件だけを選びます (組とほかの画面は一緒に承認できません)", "a group's approval takes only the items its approval takes (a group and other screens cannot be approved together)")
	msgInGroup       = i18n.New("この画面はエージェントの組で承認を待っています。組から承認するか、組から外してから承認してください", "this screen waits for its approval in an agent's group; approve it from the group, or take it out of the group first")
	msgGroupApproved = i18n.New("承認した件は外せません", "an approved item cannot be excluded")
	msgGroupNotWeb   = i18n.New("ブラウザで承認できない画面があります。TUI で承認してください", "a screen cannot be approved in the browser; approve them in the TUI")

	// msgPicked: the screen's picks changed since the page drew it (another tab, another
	// process with the page's cookie).
	msgPicked = i18n.New("選びが変わりました。見直してください", "the picks changed; look it over again")

	// What the page was not given whole, as it is now, is not approved (opened.go).
	msgNotOpened = i18n.New("このページでまだ開いていない画面があるので、何も承認していません: %s。開いて中身を確かめてから、選び直してください",
		"nothing was approved, as not every screen has been opened on this page: %s. Open it, look it over, and choose again")
	msgNotGiven = i18n.New("このページで開いて確かめた中身ではありません。開き直してください", "it is not what was opened on this page; open it again")
	msgPageGone = i18n.New("このページは古くなりました。ページを読み直して、画面を開き直してください", "this page is out of date; reload it, and open the screens again")

	// The words of a section whose version changed (design.md 2.1).
	msgOlder = i18n.New("store の版が古いです。TUI で開いて移してください", "the store is of an older version; open it in the TUI to migrate it")
	msgNewer = i18n.New("この yugao より新しい store です。yugao web を止めて、新しい yugao で起動し直してください", "the store is newer than this yugao; stop yugao web and start it again with the newer yugao")
)

// The refusals of a request.
var (
	tScreensRange   = i18n.New("選べるのは 1〜%d 画面です", "choose 1 to %d screens")
	tScreenNotFound = i18n.New("一覧にない画面です。一覧を読み直してください", "the screen is not in the list; read the list again")
	tSameTwice      = i18n.New("同じ画面を 2 回選んでいます", "the same screen is chosen twice")
	tOnePerChange   = i18n.New("1 つの変更から選べるのは 1 画面だけです", "only one screen of a change may be chosen")
	tBeginTooSoon   = i18n.New("承認を始めるのは 5 秒に 1 回までです", "an approval may be begun once in 5 seconds")
	tRefreshTooSoon = i18n.New("作り直すのは 5 秒に 1 回までです", "the screens may be made again once in 5 seconds")
	tPickTooOften   = i18n.New("選びを変えるのは 1 秒に 5 回までです", "the picks may be changed 5 times a second at most")
	tGroupTooOften  = i18n.New("組を変えるのは 1 秒に 5 回までです", "a group may be changed 5 times a second at most")
	tNoChoices      = i18n.New("この画面には選べるものがありません", "this screen has nothing to pick")
	tStopped        = i18n.New("止まっています", "stopped")
	tNoResult       = i18n.New("その承認の結果はありません", "there is no result of that approval")
	tListUnread     = i18n.New("一覧を読めません", "cannot read the list")
	tCannotMake     = i18n.New("画面を作れません", "cannot make the screens")
	tCannotMakeWhy  = i18n.New("画面を作れません: %s", "cannot make the screens: %s")
	tRepoNotFound   = i18n.New("一覧にないリポジトリです", "the repository is not in the list")
	tCannotOpen     = i18n.New("開けません", "cannot open it")
	tGroupNoChange  = i18n.New("組を変えられません", "cannot change the group")
	tNoPort         = i18n.New("待ち受ける port が見つかりません", "no port to listen on")
)

// The results of an approval.
var (
	tNotApproved      = i18n.New("承認していません: %s", "not approved: %s")
	tApprovedThen     = i18n.New("承認しました → %s", "approved → %s")
	tLinkedClosed     = i18n.New("つなぎました。段を閉じたため取り込んでいません (TUI で取り込みます)", "connected; not synced, as the section was closed (the TUI syncs it)")
	tLinkedSyncFailed = i18n.New("つなぎました。取り込みに失敗しました: %s", "connected; the sync failed: %s")
	tLinkedSyncTUI    = i18n.New("つなぎました。取り込みに失敗しました (TUI で取り込みます): %s", "connected; the sync failed (the TUI syncs it): %s")
	tLinkedNotSynced  = i18n.New("つなぎました。取り込んでいません: %s", "connected; not synced: %s")
	tLinkedSynced     = i18n.New("つなぎました → 取り込みました", "connected → synced")
	tAligned          = i18n.New("base を合わせました (TUI を開くと取り込みます)", "the base was aligned (the TUI syncs it when opened)")
	tQueuedClosed     = i18n.New("積みました。段を閉じたため送っていません (TUI を開くか r で送ります)", "queued; not sent, as the section was closed (open the TUI, or press r in it, to send)")
	tSendBusy         = i18n.New("ほかのプロセスが送っています。TUI を開くか r で送ります", "another process is sending; open the TUI, or press r in it, to send")
	tQueuedFailed     = i18n.New("積みました。送れませんでした (TUI を開くか r で送ります): %s", "queued; could not send (open the TUI, or press r in it, to send): %s")
	tSendStopped      = i18n.New("途中で止まりました: %s", "stopped partway: %s")
	tSentPR           = i18n.New("送りました (PR #%d)", "sent (PR #%d)")
	tSentPRs          = i18n.New("送りました (PR %s)", "sent (PRs %s)")
	tSentPRsStacked   = i18n.New("送りました (PR %s。GitHub の stack にしました)", "sent (PRs %s, put in a GitHub stack)")
	tSentSomePRs      = i18n.New("PR %s は出しました。途中で止まりました: %s", "PR %s is out; stopped partway: %s")
	tSentStackLeft    = i18n.New("PR %s は出しました。途中で止まりました: %s。残った所は、TUI でその変更の S を開き、stack の行で決めます (y もう一度・x やめる)",
		"PR %s is out; stopped partway: %s. What is left is decided in the TUI: open that change's S, on the row stack (y again, x give up)")
	tSentStackLeftAsk = i18n.New("PR %s は出しました。途中で止まりました: %s。残った所 (レビューの依頼も) は、TUI でその変更の S を開き、stack の行で決めます (y もう一度・x やめる。やめると依頼も送りません)",
		"PR %s is out; stopped partway: %s. What is left, the review request too, is decided in the TUI: open that change's S, on the row stack (y again, x give up, the request too)")
	tSent        = i18n.New("送りました", "sent")
	tCleanFailed = i18n.New("片付けを終えられませんでした: %s", "the cleanup did not end: %s")
	tCleanLeft   = i18n.New("残った片付けは、yugao web か TUI を開いている間 (merge から 10 分まで) にやり直します",
		"what is left of the cleanup is tried again while yugao web or the TUI is open (until ten minutes after the merge)")
)

// The gist of a screen in the confirmation (beginItem.Points).
var (
	tPointPRTitle   = i18n.New("PR の題: %s", "PR title: %s")
	tPointAlign     = i18n.New("base %s → %s (GitHub には何も送りません)", "base %s → %s (nothing is sent to GitHub)")
	tPointEditTitle = i18n.New("%s: 題 %s → %s", "%s: title %s → %s")
	tPointEditBody  = i18n.New("%s (本文を書き換え)", "%s (body rewritten)")
)

// Why the browser may not approve a screen (whyNotWeb, design.md 6.2).
var (
	tWhyHidden       = i18n.New("見せていない下書きがあります (hidden_items)", "there are drafts not shown (hidden_items)")
	tWhyDiffCut      = i18n.New("出しきれない差分があります (body_diff_cut)", "the diff is not shown whole (body_diff_cut)")
	tWhyTruncated    = i18n.New("切った本文があります (truncated)", "a body is cut (truncated)")
	tWhyOmitted      = i18n.New("出していない本文があります (body_omitted)", "a body is not shown (body_omitted)")
	tWhyMoreItems    = i18n.New("出しきれない送るものがあります (more_items)", "not all that is sent is shown (more_items)")
	tWhyMoreCommits  = i18n.New("出しきれないコミットがあります (more_commits)", "not all the commits are shown (more_commits)")
	tWhyMorePushRuns = i18n.New("push のときに動くものを出しきれません (more_push_runs)", "not all that runs on push is shown (more_push_runs)")
	tWhyInRepoRuns   = i18n.New("push のときに動くもののうち、リポジトリの中で決まったものがあります", "something that runs on push is set inside the repository")
	tWhyReapprove    = i18n.New("署名が合わずに保留になった操作の承認し直しです", "it approves again operations held as their signatures did not match")
	tWhyUseTUI       = i18n.New("TUI で承認してください", "approve it in the TUI")
	tWhyNoDigest     = i18n.New("承認の指紋を作れません: %s", "cannot make the approval's fingerprint: %s")
)

// The server's log (its terminal).
var (
	tLogList         = i18n.New("yugao web: 一覧を読めません: %v", "yugao web: cannot read the list: %v")
	tLogMake         = i18n.New("yugao web: 画面を作れません: %v", "yugao web: cannot make the screens: %v")
	tLogMakeSection  = i18n.New("yugao web: %s の画面を作れません: %v", "yugao web: cannot make the screens of %s: %v")
	tLogRemake       = i18n.New("yugao web: 画面を作り直せません (%s %s): %v", "yugao web: cannot make the screen again (%s %s): %v")
	tLogLate         = i18n.New("yugao web: 時間が足りず、画面を作れません (%s %s): %v", "yugao web: cannot make a screen in time (%s %s): %v")
	tLogStackUnread  = i18n.New("yugao web: 下の PR の stack を GitHub から読めません: %v", "yugao web: cannot read the stack of the pull request below from GitHub: %v")
	tLogGroups       = i18n.New("yugao web: 承認の組を読めません: %v", "yugao web: cannot read the groups of approvals: %v")
	tLogGroupChange  = i18n.New("yugao web: 組を変えられません: %v", "yugao web: cannot change the group: %v")
	tLogGroupApprove = i18n.New("yugao web: 組を承認していません (%s %s): %v", "yugao web: the group was not approved (%s %s): %v")
	tLogCreds        = i18n.New("yugao web: 本人確認の鍵を読めません: %v", "yugao web: cannot read the keys of the identity check: %v")
	tLogAssertion    = i18n.New("yugao web: 本人確認の応答を読めません: %v", "yugao web: cannot read the answer of the identity check: %v")
	tLogBadProof     = i18n.New("yugao web: 本人確認の結果が正しくありません: %v", "yugao web: the result of the identity check is not right: %v")
	tLogProof        = i18n.New("yugao web: 本人確認の結果を使えません: %v", "yugao web: cannot use the result of the identity check: %v")
	tLogNotApproved  = i18n.New("yugao web: 承認していません (%s %s): %v", "yugao web: not approved (%s %s): %v")
	tLogLinkedSync   = i18n.New("yugao web: つないだ後に取り込めません (%s %s): %v", "yugao web: cannot sync after connecting (%s %s): %v")
	tLogSend         = i18n.New("yugao web: 送れません: %v", "yugao web: cannot send: %v")
	tLogCleanup      = i18n.New("yugao web: merge のあとの片付けを終えられません: %v", "yugao web: the cleanup after a merge did not end: %v")
	tLogRevoke       = i18n.NewN("yugao web: 済んだ承認 %d 件の取り消しを記録できませんでした。次に送るときに記録し直します",
		"yugao web: could not record the revocation of %d approval done; it is recorded again at the next send",
		"yugao web: could not record the revocation of %d approvals done; they are recorded again at the next send")
	tLogRevokesFull = i18n.New("yugao web: 取り消しの一覧 (revoked-approvals) が上限に近づいています。docs/troubleshooting.md を見てください",
		"yugao web: the list of revocations (revoked-approvals) nears its limit; see docs/en/troubleshooting.md")
	tLogPick         = i18n.New("yugao web: 選びを当てられません (%s %s): %v", "yugao web: cannot put the pick on (%s %s): %v")
	tLogOpen         = i18n.New("yugao web: 開けません: %v", "yugao web: cannot open: %v")
	tLogSectionMoved = i18n.New("yugao web: %s の store の版が変わりました。この段を閉じます", "yugao web: the store of %s changed its version; its section is closed")
	tLogVersion      = i18n.New("yugao web: store の版が変わりました (ほかの yugao が移しました)。止まります", "yugao web: the store changed its version (another yugao migrated it); stopping")
	tLogNoSocket     = i18n.New("yugao web: ソケットを作れません: %v", "yugao web: cannot make the socket: %v")
	tLogOtherUser    = i18n.New("yugao web: ソケットへのほかの利用者のつなぎを断りました", "yugao web: refused another user's connection to the socket")
	tLogOtherHome    = i18n.New("yugao web: ほかの設定フォルダの呼び手を断りました", "yugao web: refused a caller of other settings folders")
	tLogNoBrowser    = i18n.New("yugao web: ブラウザを開けません: %v", "yugao web: cannot open the browser: %v")
)

// logT logs t in the server's language. An error among args is put in that language too
// (its Error() is i18n's default's), without what GitHub, the network or git wrote
// (app.ForLog).
func (s *Server) logT(t i18n.Text, args ...any) {
	s.logf("%s", t.F(s.opt.Lang, inLang(s.opt.Lang, args)...))
}

// inLang is args with each error made what the log says of it in l.
func inLang(l i18n.Lang, args []any) []any {
	out := make([]any, len(args))
	for i, a := range args {
		if err, ok := a.(error); ok && err != nil {
			a = app.ForLog(l, err)
		}
		out[i] = a
	}
	return out
}

// errWords is err in l, made safe for the page.
func errWords(l i18n.Lang, err error) string {
	return readmodel.MessageText(l, err).String()
}
