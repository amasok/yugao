package app

import "github.com/amasok/yugao/internal/i18n"

// The texts of putting an artifact on one's own pull request (#387,
// openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4・6・7 章).
var (
	tArtBlocked        = i18n.New("artifact を付ける確認を開けません: %s", "cannot open the confirmation of the artifact: %s")
	tNoArtifactSender  = i18n.New("artifact を送る仕組みがありません", "there is nothing to send an artifact with")
	tNoArtifactPayload = i18n.New("artifact の中身がありません", "the artifact has no contents")
	tWhyArtLink        = i18n.New("どの PR の変更かを GitHub で確かめられません", "cannot tell on GitHub which pull request this change belongs to")
	tWhyArtFork        = i18n.New("fork からの PR には付けられません", "a pull request from a fork takes no artifact from here")
	tWhyArtAuthor      = i18n.New("PR の作者があなた (今の GitHub のアカウント) ではありません", "the pull request's author is not you (the GitHub account now)")
	tWhyArtViewer      = i18n.New("GitHub のアカウントの番号を読めないので、自分の artifact を見分けられません", "the GitHub account's number cannot be read, so your own artifacts cannot be told apart")
	tWhyArtHead        = i18n.New("PR の head を読めません", "the pull request's head cannot be read")
	tWhyArtAlike       = i18n.New("GitHub に、よく似た名前 `%s` の自分の artifact があります。同じ名前にするか、別の名前にしてください",
		"GitHub has an artifact of yours with a name much alike, `%s`; use the very same name, or another one")
	tWhyArtAlikeMany = i18n.New("GitHub に、この名前と同じとみなされうる自分の artifact が %d つあります。GitHub で 1 つにするか、別の名前にしてください",
		"GitHub has %d artifacts of yours that may be taken for this name; make them one on GitHub, or use another name")
	tWhyArtMoved   = i18n.New("案を作った後に GitHub で変わりました", "it changed on GitHub after the proposal was made")
	tWhyArtType    = i18n.New("GitHub の同じ名前の artifact は Markdown ではありません (種類は変えられません)", "the artifact of that name on GitHub is not Markdown (its type cannot be changed)")
	tWhyArtTooLong = i18n.New("GitHub の今の本文が大きすぎて、差分を見せられません", "the body on GitHub is too large to show the difference")
	tWhyArtUnsafe  = i18n.New("GitHub の今の本文に、画面に出せない文字があります", "the body on GitHub has characters the screen cannot show")
	tWhyArtSending = i18n.New("この変更の承認を送っている途中です。送り終えてから開いてください", "an approval of this change is being sent; open it when it is done")

	tArtHeldBefore   = i18n.New("前の承認は保留です: %s", "the earlier approval is held: %s")
	tArtFailedBefore = i18n.New("前の承認は失敗しました: %s", "the earlier approval failed: %s")

	// What an outbox report keeps.
	tArtNotPublishedNow = i18n.New("変更が閉じているので送りません", "the change is closed, so it is not sent")
	tArtDraftGone       = i18n.New("承認の後に案が変わりました", "the proposal changed after the approval")
)
