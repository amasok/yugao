package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts of the screens that read a change: the list (list.go), the overview
// (overview.go), the diff (diff.go, rangeview.go, preview.go) and the thread (thread.go).
var (
	// The items of the list's keys' line (openspec key-hints design-screens.md 2.3).
	tListKeyType    = i18n.New("文字 絞り込む", "type to filter")
	tListKeyStart   = i18n.New("N PR から始める", "N start from a PR")
	tListKeyTheirs  = i18n.New("O ほかの人の PR", "O others' PRs")
	tListKeyPull    = i18n.New("r 取り込む", "r pull in")
	tListKeyFilter  = i18n.New("/ 絞り込み", "/ filter")
	tListTitle      = i18n.New("レビュー", "reviews")
	tListTurns      = i18n.New("あなたの番 %d ・ エージェントの番 %d", "your turn %d · agent's turn %d")
	tListLoading    = i18n.New(" 読み込み中…", " reading…")
	tListEmpty      = i18n.New(" このリポジトリにはレビューがありません。エージェントが yugao review start (MCP の start_review) で始めます", " no reviews in this repository; an agent starts one with yugao review start (start_review on MCP)")
	tListNoMatch    = i18n.New(" 絞り込みに合う変更がありません", " no change matches the filter")
	tListClosedRow  = i18n.New("閉じた (%d)  enter で開く / 畳む", "closed (%d)  enter opens / folds")
	tListYourTurn   = i18n.New("あなたの番", "your turn")
	tListAgent      = i18n.New("エージェント", "agent")
	tHandedOffAgo   = i18n.New("%sに渡した", "handed %s")
	tListPRClosed   = i18n.New("PR 閉じた", "PR closed")
	tListClosed     = i18n.New("閉じた", "closed")
	tListMerged     = i18n.New("merge 済み", "merged")
	tListRound      = i18n.New("ラウンド %d", "round %d")
	tListUnresolved = i18n.New("未解決 %d", "open %d")
	tListDrafts     = i18n.New("下書き %d", "drafts %d")
	tListAnswered   = i18n.New("返事あり %d", "answered %d")
	tListNewPush    = i18n.New("新しい push", "new push")

	// The overview's keys, put together by the change's state.
	// (openspec key-hints design-screens.md 2.4)
	tKeySendReplies  = i18n.New("S 送るもの", "S to send")
	tKeyDiffOnly     = i18n.New("d 差分", "d diff")
	tKeyCommentsOnly = i18n.New("t コメント", "t comments")
	tKeyNewPush      = i18n.New("F 新しい push", "F new push")
	tKeyRetry        = i18n.New("r もう一度", "r retry")
	tKeyDiscard      = i18n.New("x 捨てる", "x discard")
	tKeyTakeBack     = i18n.New("T 取り戻す", "T take back")
	tKeyHandShort    = i18n.New("s 渡す", "s hand over")
	tKeyMerge        = i18n.New("M merge の確認", "M check and merge")
	tKeyReapproveM   = i18n.New("M 承認し直す", "M approve again")
	tKeyReapproveE   = i18n.New("E 承認し直す", "E approve again")
	tKeyReapproveS   = i18n.New("S 承認し直す", "S approve again")
	tKeyReapproveP   = i18n.New("P 承認し直す", "P approve again")
	tKeyCopyPaste    = i18n.New("c 貼る 1 行を写す", "c copy the line")
	tKeyOpenPR       = i18n.New("o PR を開く", "o open the PR")
	tKeyRelink       = i18n.New("B つなぎ直す", "B connect again")
	tKeyClose        = i18n.New("X 閉じる", "X close")
	tKeyAlign        = i18n.New("b base を合わせる", "b align the base")
	tKeyBack         = i18n.New("q 戻る", "q back")
	tKeyWholeComment = i18n.New("C 全体のコメント", "C whole comment")
	tKeyPublish      = i18n.New("P PR を出す", "P open a PR")

	// The overview's title and body.
	tTurnPublished      = i18n.New("PR #%d を出した", "PR #%d opened")
	tTurnAgent          = i18n.New("番: エージェント ・ ラウンド %d", "turn: agent · round %d")
	tTurnAgentSince     = i18n.New("番: エージェント (%sに渡した) ・ ラウンド %d", "turn: agent (handed over %s) · round %d")
	tTurnYou            = i18n.New("番: あなた ・ ラウンド %d", "turn: you · round %d")
	tOvAgentSummary     = i18n.New("エージェントのまとめ (ラウンド %d):", "the agent's summary (round %d):")
	tOvGitErr           = i18n.New(" git を読めません: %s", " cannot read git: %s")
	tOvLoadingDiff      = i18n.New(" コミットと差分を読み込み中…", " reading the commits and the diff…")
	tOvCommits          = i18n.New("コミット (%d)", "Commits (%d)")
	tOvCommitsSince     = i18n.New("コミット (%d、前回から %d)", "Commits (%d, %d since last time)")
	tOvMoreCommits      = i18n.New("ほか %d 件", "%d more")
	tOvMoreThreads      = i18n.New("ほか %d", "+%d")
	tOvThreads          = i18n.New("スレッド (未解決 %d / 全 %d)", "Threads (%d open / %d in all)")
	tOvThreadsAddressed = i18n.New("スレッド (未解決 %d・対応済み %d / 全 %d)", "Threads (%d open, %d addressed / %d in all)")
	tLoading            = i18n.New("読み込み中…", "reading…")

	// The overview's statuses and questions.
	tNotOpen        = i18n.New("この変更は開いていません", "this change is not open")
	tOvSending      = i18n.New("送っている途中です。終わってから開いてください", "sending; open it when it is over")
	tOvEditOwnOnly  = i18n.New("PR を出した後の自分の変更だけ書き換えられます", "only your own change with an opened PR can be edited")
	tOvNotOnTheirs  = i18n.New("ほかの人の PR では使えません", "not on another person's PR")
	tOvTakeBackOnly = i18n.New("番がエージェントのときだけ取り戻せます", "it can be taken back only on the agent's turn")
	tOvTookBack     = i18n.New("取り戻しました。あなたの番です", "taken back; it is your turn")
	tOvAskClose     = i18n.New("この変更を閉じます。スレッドは残りますが、編集できなくなります (y/N)",
		"close this change? The threads stay, but cannot be edited (y/N)")
	tOvClosed      = i18n.New("閉じました", "closed")
	tOvHandNothing = i18n.New("渡すものがありません (下書きか、エージェントの返事を待つスレッドが要ります)",
		"nothing to hand over (it takes a draft or a thread awaiting the agent)")
	tPasteLine = i18n.New("yugao の変更 %s (%s) の指摘を `wait_for_review` (`change: \"%s\"`) で受け取って対応して",
		"take the comments on the yugao change %s (%s) with `wait_for_review` (`change: \"%s\"`) and address them")

	// The question before handing over (design.md 3.6).
	tHandDrafts    = i18n.NewN("下書き %d 件", "%d draft", "%d drafts")
	tHandWaiting   = i18n.NewN("エージェントの返事を待つスレッド %d 件", "%d thread awaiting the agent", "%d threads awaiting the agent")
	tHandGitHub    = i18n.NewN("GitHub の指摘 %d 件", "%d comment on GitHub", "%d comments on GitHub")
	tKeptOutsiders = i18n.NewN("外部の人 %d 件", "%d by an outsider", "%d by outsiders")
	tKeptBots      = i18n.NewN("bot %d 件", "%d by a bot", "%d by bots")
	tKeptOwn       = i18n.NewN("ほかの人のコメントがないもの %d 件", "%d with no comment by others", "%d with no comment by others")
	tHandAnd       = i18n.New("と、", " and ")
	tHandKeptSep   = i18n.New("・", ", ")
	tHandAsk       = i18n.New("%sを渡します。よろしいですか (y/N)", "hand over %s? (y/N)")
	tHandAskKept   = i18n.New("%sを渡します (渡さない: %s。渡すならスレッドで n)。よろしいですか (y/N)",
		"hand over %s (not handed: %s; n on a thread hands it)? (y/N)")
	tHandedOff = i18n.New("エージェントに渡しました", "handed to the agent")

	// The question before taking the turn back to go on (P, S and s on the agent's turn;
	// openspec/changes/archive/2026-12-24-turn-return design.md 1.2). The ones without the
	// time are for a change whose hand-off's time is not known.
	tTakeBackPublish = i18n.New("エージェントの番です (%sに渡した ・ 返事待ち %d)。取り戻して、送るもの (PR を出す) を開きますか (y/N)",
		"it is the agent's turn (handed over %s, %d awaiting). Take it back and open what to send (the pull request)? (y/N)")
	tTakeBackPublishNoTime = i18n.New("エージェントの番です (返事待ち %d)。取り戻して、送るもの (PR を出す) を開きますか (y/N)",
		"it is the agent's turn (%d awaiting). Take it back and open what to send (the pull request)? (y/N)")
	tTakeBackSend = i18n.New("エージェントの番です (%sに渡した ・ 返事待ち %d)。取り戻して、送るものを開きますか (y/N)",
		"it is the agent's turn (handed over %s, %d awaiting). Take it back and open what to send? (y/N)")
	tTakeBackSendNoTime = i18n.New("エージェントの番です (返事待ち %d)。取り戻して、送るものを開きますか (y/N)",
		"it is the agent's turn (%d awaiting). Take it back and open what to send? (y/N)")
	tHandAgain = i18n.New("エージェントの番です (%sに渡した)。取り戻して、%sを渡し直しますか (y/N)",
		"it is the agent's turn (handed over %s). Take it back and hand over %s again? (y/N)")
	tHandAgainNoTime = i18n.New("エージェントの番です。取り戻して、%sを渡し直しますか (y/N)",
		"it is the agent's turn. Take it back and hand over %s again? (y/N)")
	tHandAgainKept = i18n.New("エージェントの番です (%sに渡した)。取り戻して、%sを渡し直しますか (渡さない: %s。渡すならスレッドで n) (y/N)",
		"it is the agent's turn (handed over %s). Take it back and hand over %s again (not handed: %s; n on a thread hands it)? (y/N)")
	tHandAgainKeptNoTime = i18n.New("エージェントの番です。取り戻して、%sを渡し直しますか (渡さない: %s。渡すならスレッドで n) (y/N)",
		"it is the agent's turn. Take it back and hand over %s again (not handed: %s; n on a thread hands it)? (y/N)")

	// The diff (diff.go) and the full list of its files.
	tDiffSinceThread = i18n.New("スレッドを立てた %s から今の head %s まで (このファイルだけ)", "from %s, where the thread was started, to the head %s now (this file only)")
	// tDiffFixNote is in the line above the fix commits' diff (and under the line of the diff
	// since a thread).
	tDiffFixNote   = i18n.New("この差分にはコメントを付けられません", "no comments can be put on this diff")
	tFoldCount     = i18n.NewN("  (%d 件)", "  (%d comment)", "  (%d comments)")
	tFoldUnsent    = i18n.New("  (下書き・未送信)", "  (draft, not sent)")
	tFoldLost      = i18n.New("  (下書き・届いていません)", "  (draft, not reached)")
	tRoundParen    = i18n.New(" (ラウンド %d)", " (round %d)")
	tFixLineKey    = i18n.New("  (F で差分)", "  (F for its diff)")
	tGroupFile     = i18n.New("ファイルへのコメント (%d)", "comments on this file (%d)")
	tGroupOutdated = i18n.New("古くなったスレッド (%d) ── 今の差分に元の行がありません", "outdated threads (%d) ── their lines are not in the diff now")
	tGroupLost     = i18n.New("差分の外の行のスレッド (%d)", "threads on lines outside the diff (%d)")
	// The diff's threads (openspec/changes/archive/2026-12-22-review-layout design-diff.md 2・3 章).
	tDiffPRWide = i18n.NewN("PR 全体のコメント %d 件 ・ 2 で見る", "%d comment on the whole PR · 2 shows it",
		"%d comments on the whole PR · 2 shows them")
	// The same on a change with no pull request yet.
	tDiffChangeWide = i18n.NewN("変更全体のコメント %d 件 ・ 2 で見る", "%d comment on the whole change · 2 shows it",
		"%d comments on the whole change · 2 shows them")
	tDiffOutside = i18n.New("⋯ %d 行目 (差分の外)", "⋯ line %d (outside the diff)")
	// The lines read for a thread (design-diff.md 2.5・2.6): an outdated thread's lines where
	// it was made, a thread outside the hunks' lines on the head.
	tDiffOriginTitle   = i18n.New("元の行 (%s の %s)", "the lines it was made on (%s, %s)")
	tDiffOriginReading = i18n.New("元の行を読んでいます…", "reading the lines it was made on…")
	tDiffOriginMissing = i18n.New("元の行は読めません (%s)", "the lines it was made on cannot be read (%s)")
	tDiffHeadReading   = i18n.New("head の行を読んでいます…", "reading the head's lines…")
	tDiffHeadMissing   = i18n.New("head の行は読めません (%s)", "the head's lines cannot be read (%s)")
	tDiffNoThreadHere  = i18n.New("この行にスレッドはありません", "no thread on this line")
	tBinary            = i18n.New("バイナリ", "binary")
	tDiffLarge         = i18n.New("大きいので畳んだ (%d 行。enter で開く)", "folded as it is large (%d lines; enter opens it)")
	tDiffMarked        = i18n.New("⚠ 見えない文字・向きを変える文字・改行などを含む (⟨U+202E⟩ のように見える形で出す)",
		"⚠ has invisible characters, characters that change direction, line breaks or the like (shown visibly, as ⟨U+202E⟩)")
	tDiffRangeDropped = i18n.New("差分が変わったので、範囲をやめました", "the diff changed, so the range was dropped")
	// The items of the keys' line on the diff (openspec key-hints design-screens.md 1.1〜1.4).
	tKeyComment        = i18n.New("c コメント", "c comment")
	tKeyDraftToSend    = i18n.New("c 送る下書き", "c draft to send")
	tKeyAskOnly        = i18n.New("@ 質問だけ", "@ ask only")
	tKeyRange          = i18n.New("V 範囲", "V range")
	tKeyThreads        = i18n.New("}/{ スレッド", "}/{ thread")
	tKeyFiles          = i18n.New("n/N ファイル", "n/N file")
	tKeySince          = i18n.New("R 前回から", "R since last")
	tKeySent           = i18n.New("R 送信から", "R since sent")
	tKeyWholeRange     = i18n.New("R 全体に", "R whole")
	tKeyOnLine         = i18n.New("@ この行について", "@ on this line")
	tKeyAccept         = i18n.New("a 受け入れる", "a accept")
	tKeyEditIt         = i18n.New("e 直す", "e edit")
	tKeyDropProposal   = i18n.New("x 案を捨てる", "x drop proposal")
	tKeyOpenLarge      = i18n.New("enter 開く", "enter open")
	tKeyWiden          = i18n.New("j/k 広げる", "j/k widen")
	tKeyRangeComment   = i18n.New("c 範囲にコメント", "c comment on it")
	tKeyCancel         = i18n.New("esc やめる", "esc cancel")
	tKeyFixBack        = i18n.New("esc 元の範囲に戻る", "esc back to the range")
	tKeySendComments   = i18n.New("}/{ 送るコメント", "}/{ comment to send")
	tKeyThread         = i18n.New("enter スレッド", "enter thread")
	tKeySendBack       = i18n.New("H/esc 確認に戻る", "H/esc back to sending")
	tKeyReadAll        = i18n.New("enter 全部を読む", "enter read it all")
	tKeyFold           = i18n.New("z 畳む・開く", "z fold/open")
	tKeyUnfold         = i18n.New("z 開く", "z open")
	tKeyFixCommits     = i18n.New("F 修正コミット", "F fix commits")
	tKeyVersions       = i18n.New("n/p・enter 前の版", "n/p, enter earlier version")
	tKeyRaw            = i18n.New("m 整形/生", "m drawn/raw")
	tDiffKeyPreview    = i18n.New("p プレビュー", "p preview")
	tDiffLoading       = i18n.New(" 差分を読み込み中…", " reading the diff…")
	tDiffReadErr       = i18n.New(" 差分を読めません: %s", " cannot read the diff: %s")
	tDiffNoChangeSent  = i18n.New(" 前回の送信から変わったところはありません (R で全体に)", " nothing changed since last sent (R for the whole)")
	tDiffNoChangeSince = i18n.New(" 前回から変わったところはありません (R で全体に)", " nothing changed since last time (R for the whole)")
	tDiffEmpty         = i18n.New(" 差分がありません", " no diff")
	tDiffShowingFixes  = i18n.New("修正コミットの差分を出しています (esc で元の範囲と場所に戻る)", "showing the fix commits' diff (esc goes back to the range and the place before)")
	// tDiffShowingFixesShort is tDiffShowingFixes with less room (the keys' line names esc).
	tDiffShowingFixesShort = i18n.New("修正コミットの差分を出しています", "showing the fix commits' diff")
	// What is under the file tree of the fix commits' diff (fixSideLines).
	tFixSideThread        = i18n.New("直したスレッド", "The thread fixed")
	tFixSideCommits       = i18n.New("コミット", "Commits")
	tDiffFOnThread        = i18n.New("スレッドの上で F を押してください", "press F on a thread")
	tDiffNoMoreFiles      = i18n.New("これ以上ファイルはありません", "no more files")
	tDiffNoMoreThreads    = i18n.New("この先にスレッドはありません", "no more threads this way")
	tDiffNoCommentFix     = i18n.New("修正コミットの差分にはコメントを付けられません (esc で戻ってから付けてください)", "no comment on the fix commits' diff (esc back first)")
	tDiffRangeStarted     = i18n.New("範囲: j/k で広げて c でコメント (同じ hunk の中だけ)。esc でやめる", "range: j/k widens it, c comments (within one hunk); esc cancels")
	tDiffVOnLine          = i18n.New("差分の行の上で V を押してください", "press V on a line of the diff")
	tDiffCOnLine          = i18n.New("差分の行の上で c を押してください (全体のコメントは C)", "press c on a line of the diff (C comments on the whole)")
	tDiffIOnLine          = i18n.New("差分の行の上で i を押してください", "press i on a line of the diff")
	tDiffNoCommentName    = i18n.New("このファイル名にはコメントを付けられません", "no comment on this file name")
	tDiffNoCommentRemoved = i18n.New("前回からの範囲では、消した行にはコメントを付けられません (R で全体に)", "since last time, a removed line takes no comment (R for the whole)")
	tDiffNoCommentOutside = i18n.New("この行は変更全体の差分の中にないので、コメントを付けられません (R で全体に)", "this line is not in the change's whole diff, so it takes no comment (R for the whole)")
	tFilesTitle           = i18n.New("ファイル", "Files")
	tKeyToFile            = i18n.New("enter そのファイルへ", "enter to that file")

	// The Markdown preview (preview.go).
	tPrevNoLineComment = i18n.New("差分と重ならないブロックには行のコメントを付けられません。全体のコメントは C",
		"a block the diff does not reach takes no line comment; C comments on the whole")
	tPrevWholeOnly    = i18n.New("プレビューは範囲が全体のときだけです (R で切り替え)", "the preview is only for the whole range (R switches it)")
	tPrevMarkdownOnly = i18n.New("Markdown のファイル (.md・.markdown) のときだけプレビューできます", "only a Markdown file (.md, .markdown) can be previewed")
	tPrevDeleted      = i18n.New("消したファイルはプレビューできません", "a deleted file cannot be previewed")
	tPrevBadName      = i18n.New("このファイル名はプレビューできません", "this file name cannot be previewed")
	tPrevTooLarge     = i18n.New("大きいのでプレビューしません (1 MiB・5,000 ブロックまで)", "not previewed as it is large (up to 1 MiB, 5,000 blocks)")
	tPrevTooDeep      = i18n.New("入れ子が深すぎるのでプレビューしません", "not previewed as it nests too deep")
	tPrevReadErr      = i18n.New("ファイルを読めません: %s", "cannot read the file: %s")
	tPrevGone         = i18n.New("消えた %d 行 (差分で見る: p)", "%d lines removed (see them in the diff: p)")
	tPrevRereading    = i18n.New("差分を読み直しています…", "reading the diff again…")
	tPrevNotInDiff    = i18n.New("このファイルは今の差分にありません (コメントは付けられません)", "this file is not in the diff now (it takes no comment)")
	tPrevEmpty        = i18n.New("空のファイルです", "the file is empty")
	tKeyPrevBack      = i18n.New("p 差分に戻る", "p to the diff")
	tPrevTitle        = i18n.New("プレビュー", "preview")
	tPrevNoThread     = i18n.New("このブロックにスレッドはありません", "no thread on this block")
	tPrevNotOpen      = i18n.New("この変更は開いていないので、コメントできません", "this change is not open, so it takes no comment")
	tPrevLoading      = i18n.New("プレビューを読み込み中です", "reading the preview")
	tPrevWait         = i18n.New("差分を読み直しています。少し待ってから、もう一度押してください", "reading the diff again; press it again in a moment")
	tPrevCOnBlock     = i18n.New("ブロックの上で c を押してください (全体のコメントは C)", "press c on a block (C comments on the whole)")
	tPrevPutLine      = i18n.New("%s の %d 行 (RIGHT) に付けます", "on line %[2]d of %[1]s (RIGHT)")
	tPrevPutLines     = i18n.New("%s の %d〜%d 行 (RIGHT) に付けます", "on lines %[2]d-%[3]d of %[1]s (RIGHT)")

	// The thread screen (thread.go).
	tThreadGone     = i18n.New(" このスレッドはもうありません", " this thread is gone")
	tThKeyReply     = i18n.New("r 返信", "r reply")
	tThKeyEditDraft = i18n.New("e 下書きを直す", "e edit draft")
	tThKeyDelDraft  = i18n.New("D 下書きを消す", "D delete draft")
	// x, which resolved here before, only says X (openspec/changes/archive/2026-12-23-review-parity design.md 2 章).
	tThMovedResolve     = i18n.New("解決・開き直すのは X です", "X resolves and reopens")
	tThMovedResolveProp = i18n.New("解決・開き直すのは X です (案を捨てるのは差分か 5 agent で x)", "X resolves and reopens (x discards the proposal on the diff or 5 agent)")
	tThFrom             = i18n.New("元: %s", "from: %s")
	tThNowOutdated      = i18n.New("今: outdated", "now: outdated")
	tThNowAt            = i18n.New("今: %s の %s%d 行", "now: at %s, %sline %d")
	tThNow              = i18n.New("今: %s%d 行", "now: %sline %d")
	tThWhole            = i18n.New("全体のコメント", "comment on the whole")
	tThReplyTitle       = i18n.New("返信 (%s)", "reply (%s)")
	tThEditTitle        = i18n.New("下書きを直す (%s)", "edit the draft (%s)")
	tThNoDraftEdit      = i18n.New("直せる下書きがありません", "no draft to edit")
	tThNoVersion        = i18n.New("n/p で前の版を選んで enter で開きます", "select an earlier version with n/p, enter opens it")
	tThNoDraftDelete    = i18n.New("消せる下書きがありません", "no draft to delete")
	tThAskDelete        = i18n.New("下書きを消します。よろしいですか (y/N)", "delete the draft? (y/N)")
	tThDeleted          = i18n.New("下書きを消しました", "draft deleted")
	tThReopened         = i18n.New("開き直しました", "reopened")
	tThResolved         = i18n.New("解決にしました", "resolved")
)
