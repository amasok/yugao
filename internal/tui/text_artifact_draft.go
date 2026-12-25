package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts of putting an artifact on GitHub (artifact_draft.go; openspec/changes/archive/
// 2026-12-25-pr-artifacts design-write.md 4・7 章).
var (
	tArtReading    = i18n.New("GitHub の PR と artifacts を読んでいます…", "reading the pull request and its artifacts on GitHub…")
	tArtConfPublic = i18n.New(" ⓘ PR を読める人は、誰でも読めます", " ⓘ whoever can read this pull request can read this document")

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
)
