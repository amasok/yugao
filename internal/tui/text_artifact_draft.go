package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts of putting an artifact on GitHub (artifact_confirm.go; openspec/changes/archive/
// 2026-12-25-pr-artifacts design-write.md 4・7 章), and its keys.
var (
	tArtConfTitle        = i18n.New("artifact を付ける", "put an artifact")
	tArtConfTitleAgain   = i18n.New("artifact を付ける (承認し直し)", "put an artifact (approve again)")
	tArtConfTitleBlocked = i18n.New("artifact を付ける (開けません)", "put an artifact (cannot open)")
	tArtConfReading      = i18n.New("GitHub の PR と artifacts を読んでいます…", "reading the pull request and its artifacts on GitHub…")
	tArtConfReadAt       = i18n.New("GitHub を読んだ: %s", "read GitHub: %s")
	tArtConfName         = i18n.New("名前", "name")
	tArtConfType         = i18n.New("種類", "type")
	tArtConfDoes         = i18n.New("すること", "does")
	tArtConfCommit       = i18n.New("コミット", "commit")
	tArtConfNew          = i18n.New("新しく作る (同じ名前の自分の artifact は GitHub にありません)", "makes a new one (GitHub has no artifact of yours with this name)")
	tArtConfReplaces     = i18n.New("#%d を置き換える (GitHub の今の版: %s、最後に直した人 %s、%s)", "replaces #%d (on GitHub now: %s, changed last by %s, %s)")
	tArtConfNoTime       = i18n.New("時刻は不明", "time not known")
	tArtConfBinds        = i18n.New("%s (今の head) に結ぶ", "bound to %s (the head)")
	tArtConfOthers       = i18n.New("ほかの人 (%s github:%s) が直した版を置き換えます", "this replaces a version someone else (%s github:%s) changed")
	tArtConfPublic       = i18n.New(" ⓘ この PR を読める人は、誰でもこの文書を読めます", " ⓘ whoever can read this pull request can read this document")
	tArtConfHead         = i18n.New(" ⓘ head が進むと、GitHub の既定の表示から外れることがあります", " ⓘ once the head moves on, GitHub may no longer show it by default")
	tArtConfBody         = i18n.New("本文 (%s ・ %d 行)", "body (%s · %d lines)")
	tArtConfDiff         = i18n.New("本文の差分 (+%d −%d)。d で全文", "the body's difference (+%d −%d); d shows all of it")
	tArtConfMovedHow     = i18n.New(" e で GitHub の今の版を取り込んでから案を直します。保存すると、今の版との差分でこの画面を開き直します", " e takes in GitHub's version as it is now, then edits the proposal; saved, this screen opens again with the difference from it")
	tArtConfChanged      = i18n.New("画面を開いたあとに、案か PR が変わりました。承認していません。もう一度 enter で開いて確かめてください", "the proposal or the pull request changed after the screen opened: nothing was approved. Open it again (enter) and look")
	tArtConfApproved     = i18n.New("承認しました。artifact %s を送っています…", "approved; sending artifact %s…")
	tArtConfUnseen       = i18n.New("まだ見ていない行があるので、終わりまで送りました。よければもう一度 y", "some lines had not been shown: this is the end. y once more approves")
	tArtConfNoDiff       = i18n.New("比べる版が GitHub にないので、いつも全文です", "GitHub has no version to compare with: this is the whole body")
	tArtConfDrawWhole    = i18n.New("整形は全文のときだけです (d で全文)", "only the whole body can be drawn (d shows it)")

	tArtPutDone     = i18n.New("artifact %s を付けました (#%d)", "artifact %s is on the pull request (#%d)")
	tArtPutDoneMany = i18n.NewN("artifact を %d 件付けました", "%d artifact is on the pull request", "%d artifacts are on the pull request")

	// The list's and the overview's words of an approval that is not finished.
	tArtOpHeld       = i18n.New("⏸ 保留: %s", "⏸ held: %s")
	tArtOpFailed     = i18n.New("✗ 失敗: %s", "✗ failed: %s")
	tArtOpWaiting    = i18n.New("… 承認済み。まだ送っていません (r で送る)", "… approved, not sent yet (r sends it)")
	tArtOpWaitingWhy = i18n.New("… 送信待ち: %s (r で送る)", "… waiting: %s (r sends it)")
	tArtEditMoved    = i18n.New("%w。書いた文は残っています。要る分を写して esc で閉じ、もう一度 e で直してください", "%w. What you wrote is still here: copy what you need, close with esc, and edit again with e")
	tArtOpSending    = i18n.New("… 送っています", "… being sent")
	tArtLeftMeta     = i18n.New("案はもうありません (承認だけが残っています)", "the proposal is gone (only its approval is left)")
	tArtLeftOnlyX    = i18n.New("案はもうありません。残った承認は x で捨てられます", "the proposal is gone: x discards the approval left")
	tArtOvStuck      = i18n.New("   ⚠ 付けられていない artifact: 失敗 %d ・ 保留 %d ・ 送信待ち %d (a で開く)", "   ⚠ artifacts not put: failed %d · held %d · waiting %d (a opens them)")
	tArtOvWaiting    = i18n.New("   送信待ちの artifact %d (a で開く)", "   artifacts waiting to be sent %d (a opens them)")
	tArtDropBothAsk  = i18n.New("artifact の案 %s を、終わっていない承認ごと捨てますか? (y/N)", "discard the proposal of artifact %s with its unfinished approval? (y/N)")
	tArtDropLeftAsk  = i18n.New("artifact %s の残った承認を捨てますか? (y/N)", "discard the approval left of artifact %s? (y/N)")
	tArtLeftDropped  = i18n.New("残った承認を捨てました: %s", "the approval left was discarded: %s")
	tArtRetryNone    = i18n.New("r で送り直せるのは、承認したあと失敗したか、送信待ちの案です", "r sends again a proposal approved that failed or waits")
	tArtRetryHeld    = i18n.New("保留の案は、enter で今の GitHub と見比べてから承認し直します", "one held is approved again: enter compares it with GitHub now")

	tArtDoesRetry = i18n.New("失敗した承認をもう一度送る・送信待ちを送る", "send a failed approval again, or one waiting")
	tArtKeyRetry  = i18n.New("r もう一度", "r retry")

	tArtConfKeysName   = i18n.New("artifact を付ける", "put an artifact")
	tArtConfDoesYes    = i18n.New("承認して送る (見ていない行があれば、初めの y は終わりまで送るだけ)", "approve and send (with lines not shown yet, the first y only goes to the end)")
	tArtConfDoesEdit   = i18n.New("案を直す (あなたの案になり、画面を開き直す。名前は変えられない。案の後に GitHub で変わったときは、今の版を取り込んでから)", "edit the proposal (it becomes yours, and the screen opens again; the name stays. When GitHub changed after the proposal, its version is taken in first)")
	tArtConfDoesDiff   = i18n.New("差分 / 全文 (置き換えるとき)", "difference / whole body (when it replaces one)")
	tArtConfDoesDraw   = i18n.New("本文の整形 / 原文 (この画面だけ。初めは原文)", "body drawn / raw (on this screen alone; raw at first)")
	tArtConfDoesDrop   = i18n.New("案を捨てる (確かめてから。終わっていない承認も捨てる)", "discard the proposal (asks first; its unfinished approval goes too)")
	tArtConfDoesBack   = i18n.New("戻る (何も送りません)", "back (nothing is sent)")
	tArtConfDoesScroll = i18n.New("スクロール", "scroll")
	tArtConfKeyYes     = i18n.New("y 承認して送る", "y approve and send")
	tArtConfKeyDiff    = i18n.New("d 差分/全文", "d diff/whole")
	tArtConfKeyDraw    = i18n.New("m 整形", "m draw")
	tArtConfKeyDrop    = i18n.New("x 案を捨てる", "x discard")
	tArtConfKeyBack    = i18n.New("esc 戻る", "esc back")
)

// artConfirmPlace is what the confirmation's keys' line depends on: whether it opened
// (open), replaces an artifact (diff), and shows the body whole (md).
type artConfirmPlace struct{ open, diff, md bool }

var artConfirmKeys = keyTable[artConfirmPlace]{name: tArtConfKeysName, col: 12, lines: [][]keyRow[artConfirmPlace]{
	{
		{keys: "y", does: tArtConfDoesYes, foot: []footKey[artConfirmPlace]{
			{10, tArtConfKeyYes, func(p artConfirmPlace) bool { return p.open }},
		}},
	},
	{
		{keys: "e", does: tArtConfDoesEdit, foot: []footKey[artConfirmPlace]{
			{20, tArtKeyEdit, func(artConfirmPlace) bool { return true }},
		}},
	},
	{
		{keys: "d", does: tArtConfDoesDiff, foot: []footKey[artConfirmPlace]{
			{30, tArtConfKeyDiff, func(p artConfirmPlace) bool { return p.diff }},
		}},
		{keys: "m", does: tArtConfDoesDraw, foot: []footKey[artConfirmPlace]{
			{40, tArtConfKeyDraw, func(p artConfirmPlace) bool { return p.md }},
		}},
	},
	{
		{keys: "x", does: tArtConfDoesDrop, foot: []footKey[artConfirmPlace]{
			{50, tArtConfKeyDrop, func(artConfirmPlace) bool { return true }},
		}},
	},
	{
		{keys: "j/k", does: tArtConfDoesScroll},
		{keys: "esc", does: tArtConfDoesBack, foot: []footKey[artConfirmPlace]{
			{60, tArtConfKeyBack, func(artConfirmPlace) bool { return true }},
		}},
	},
}}
