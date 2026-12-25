package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts of the frame shared by the screens (render.go, tui.go, input.go): how long ago,
// who wrote, a thread's state and place, and the heading of a draft to GitHub.
var (
	tBannerAsked = i18n.New("エージェントがレビューを頼みました (ラウンド %d) ─ %s", "the agent asked for a review (round %d) ─ %s")
	// The turn came back by itself: every thread was answered (tui.go's gotBoard).
	tBannerReturned = i18n.New("エージェントの返事待ちが無くなりました。あなたの番です (ラウンド %d) ─ %s",
		"nothing awaits the agent any more; it is your turn (round %d) ─ %s")
	tCancelled = i18n.New("やめました", "cancelled")
	tNoBrowser = i18n.New("ブラウザを開く手段が渡されていません", "no way to open a browser was given")
	tPulling   = i18n.New("取り込んでいます…", "pulling in…")

	// The input (input.go).
	tInputPutLine       = i18n.New("%s の %d 行 (%s) に付けます", "on line %[2]d of %[1]s (%[3]s)")
	tInputPutLines      = i18n.New("%s の %d〜%d 行 (%s) に付けます", "on lines %[2]d-%[3]d of %[1]s (%[4]s)")
	tInputAtLine        = i18n.New("%s の %d 行 (%s)", "line %[2]d of %[1]s (%[3]s)")
	tInputAtLines       = i18n.New("%s の %d〜%d 行 (%s)", "lines %[2]d-%[3]d of %[1]s (%[4]s)")
	tInputNotOpen       = i18n.New("この変更は開いていないので、書けません", "this change is not open, so nothing can be written")
	tInputDraftWhole    = i18n.New("GitHub に送る行の下書きは、PR の全体の差分で書きます", "a line draft to send to GitHub is written on the PR's whole diff")
	tInputDraftHead     = i18n.New("GitHub に送る行のコメントの下書き (S で承認するまで送りません)", "a draft of a line comment to send to GitHub (not sent until approved on S)")
	tInputQuestion      = i18n.New("%s ・ %s ・ あなた", "%s · %s · you") // (tQuestionOnly, the place)
	tInputHeader        = i18n.New("コメントを書く (Markdown のまま保存します)", "write a comment (saved as Markdown)")
	tInputWhere         = i18n.New("コメントを書く", "write a comment")
	tInputLocal         = i18n.New("ローカルのやりとり (GitHub には送りません)", "local discussion (not sent to GitHub)")
	tInputAskQuit       = i18n.New("書きかけを捨てて終わりますか (y/N)", "drop what is written and quit? (y/N)")
	tInputAskDrop       = i18n.New("書きかけを捨てますか (y/N)", "drop what is written? (y/N)")
	tInputSaved         = i18n.New("下書きを保存しました (s でエージェントに渡すまで、エージェントには見えません)", "draft saved (the agent sees it once handed over with s)")
	tInputEdited        = i18n.New("下書きを直しました", "draft edited")
	tInputReplySaved    = i18n.New("返信の下書きを保存しました (GitHub に送るのは、確かめて承認したときだけです)", "reply draft saved (it goes to GitHub only once you check and approve it)")
	tInputNoEditor      = i18n.New("エディターが設定されていません", "no editor is set")
	tInputEditorFailed  = i18n.New("エディターが失敗しました: %s", "the editor failed: %s")
	tInputEditorRefused = i18n.New("%s。%s", "%s; %s")

	// The diff's range (rangeview.go).
	tRangeAll        = i18n.New("範囲: 全体", "range: whole")
	tRangeNoSince    = i18n.New("まだエージェントに渡していないので、前回からの範囲はありません", "not handed to the agent yet, so there is no range since last time")
	tRangeSince      = i18n.New("範囲: 前回から (%s のあと)", "range: since last time (after %s)")
	tRangeNoOrigin   = i18n.New("スレッドを立てたときのコミットが分かりません", "the commit the thread was started on is not known")
	tRangeNoFix      = i18n.New("このスレッドには修正コミットがありません", "this thread has no fix commit")
	tRangeTitleSince = i18n.New("範囲: [前回から] %s…%s", "range: [since last time] %s…%s")
	tRangeTitleAfter = i18n.New("範囲: [スレッドのあと %s] (esc で戻る)", "range: [after the thread %s] (esc goes back)")
	tRangeTitleFix   = i18n.New("範囲: [%s の修正コミット] %s…%s", "range: [fix commits of %s] %s…%s")
	tRangeTitleAll   = i18n.New("範囲: 全体 (%s から)", "range: whole (from %s)")
	// The forms of the titles with more, and with less room.
	tRangeTitleSinceShort = i18n.New("範囲: [前回から]", "range: [since last time]")
	tRangeTitleFixCount   = i18n.New("範囲: [%s の修正コミット] %s…%s (%d 件)", "range: [fix commits of %s] %s…%s (%d)")
	tRangeTitleFixShort   = i18n.New("範囲: [%s の修正コミット]", "range: [fix commits of %s]")
	tRangeCommits         = i18n.NewN("%d コミット", "%d commit", "%d commits")
	// tRangeSinceNote is under the diff since the last hand-off.
	tRangeSinceNote = i18n.New("[前回から] は、渡したあとの全部のコミットです ・ この範囲のファイル %d",
		"[since last time] is every commit after you handed it over · files in this range: %d")
	// Since the last sending (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 7 章).
	tRangeSent           = i18n.New("範囲: 前回の送信から (%s のあと)", "range: since last sent (after %s)")
	tRangeTitleSent      = i18n.New("範囲: [前回の送信から] %s…%s", "range: [since last sent] %s…%s")
	tRangeTitleSentShort = i18n.New("範囲: [前回の送信から]", "range: [since last sent]")
	tRangeUnpushed       = i18n.New("未 push %d", "not pushed %d")
	tRangeSentNote       = i18n.New("[前回の送信から] は、GitHub に送ったあとの全部のコミットです ・ この範囲のファイル %d ・ 変わっていないファイル %d",
		"[since last sent] is every commit after you last sent to GitHub · files in this range: %d · unchanged: %d")
	tTreeUnchanged = i18n.New("前回の送信から変わっていません", "unchanged since last sent")
	tReloaded      = i18n.New("読み直しました", "reloaded")
	tReloading     = i18n.New("読み直しています…", "reloading…")
	tReloadedWarn  = i18n.New("読み直しました ─ ⚠ %s", "reloaded ─ ⚠ %s")
	tReloadedWarns = i18n.New("読み直しました ─ ⚠ %s (ほか %d 件)", "reloaded ─ ⚠ %s (%d more)")

	// tSep is put between the parts of a line.
	tSep = i18n.New(" ・ ", " · ")
	// tBoxSendWithS is under a line draft to GitHub on another person's pull request.
	tBoxSendWithS = i18n.New("(S のレビューの確認の画面で、送るに入れて送ります)", "(sent from the review confirmation on S, once put in)")
	// tQuoted is a text from outside, quoted after a head.
	tQuoted = i18n.New("「%s」", " “%s”")

	// The "when" column of the dashboard is 8 wide: the English words fit in it.
	tAgoNow       = i18n.New("たった今", "just now")
	tAgoMinutes   = i18n.New("%d 分前", "%dm ago")
	tAgoHours     = i18n.New("%d 時間前", "%dh ago")
	tAgoYesterday = i18n.New("昨日", "1d ago")
	tAgoDays      = i18n.New("%d 日前", "%dd ago")

	tWhoYou      = i18n.New("あなた", "you")
	tWhoYouDraft = i18n.New("あなた (下書き)", "you (draft)")
	tYouStarted  = i18n.New("あなたが始めた", "you started it")
	tStartedBy   = i18n.New("%s が始めた", "%s started it")

	tStateLost      = i18n.New("(届いていません)", "(not reached)")
	tStateDraft     = i18n.New("(下書き)", "(draft)")
	tStateOpen      = i18n.New("未対応", "open")
	tStateAddressed = i18n.New("対応済み", "addressed")
	tStateResolved  = i18n.New("解決", "resolved")
	tStateSent      = i18n.New("送った", "sent")
	tStateOutdated  = i18n.New("outdated ・ %s", "outdated · %s")

	// A local thread's four states (openspec/changes/archive/2026-12-22-review-layout design-local.md 6.1).
	tTalkOpen     = i18n.New("未解決", "unresolved")
	tTalkAwaiting = i18n.New("agent の返事待ち", "awaiting the agent")
	tTalkPlan     = i18n.New("案が受け入れ待ち", "a plan to accept")

	tFixLine     = i18n.New("修正コミット: %s", "fix commit: %s")
	tFixLineLost = i18n.New("修正コミット: %s (見つからない)", "fix commit: %s (not found)")
	tWhereWhole  = i18n.New("全体", "whole")

	tDraftReply        = i18n.New("返信の下書き", "reply draft")
	tDraftLine         = i18n.New("行のコメントの下書き", "line comment draft")
	tDraftUnsent       = i18n.New("%s (未送信)", "%s (not sent)")
	tDraftUnsentPicked = i18n.New("%s (未送信) ・ 送るに入れた", "%s (not sent) · put in to send")
	tDraftStacked      = i18n.New("%s (未提出。GitHub の下書きのレビューに積んだ)", "%s (not submitted; stacked on the pending review on GitHub)")
	tDraftGone         = i18n.New("%s (届いていません。GitHub の下書きのレビューから消えました)", "%s (not reached; gone from the pending review on GitHub)")
	// A line comment sent, GitHub's copy of which is not here yet, changed or gone.
	tLineSent = i18n.New("✓ 送った行のコメント", "✓ line comment sent")
)
