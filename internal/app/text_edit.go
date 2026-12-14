package app

import "github.com/amasok/yugao/internal/i18n"

// The texts of rewriting a pull request's title and body (#166, openspec/changes/archive/2026-12-15-pr-edit
// design.md 4 章・6 章).
var (
	tEditBlocked         = i18n.New("題と本文の書き換えを開けません: %s", "cannot open the rewrite of the title and body: %s")
	tNoEditSender        = i18n.New("書き換えを送る仕組みがありません", "there is nothing to send a rewrite with")
	tNoEditPayload       = i18n.New("書き換えの中身がありません", "the rewrite has no contents")
	tWhyEditMovedTitle   = i18n.New("案を作った後に GitHub で題が変わりました", "the title changed on GitHub after the proposal was made")
	tWhyEditMovedBody    = i18n.New("案を作った後に GitHub で本文が変わりました", "the body changed on GitHub after the proposal was made")
	tWhyEditUnsafeTitle  = i18n.New("GitHub の題に、画面に出せない文字 (%s) があります。GitHub で直してください", "the title on GitHub has a character the screen cannot show (%s); fix it on GitHub")
	tWhyEditUnsafeBody   = i18n.New("GitHub の本文に、画面に出せない文字 (%s) があります。GitHub で直してください", "the body on GitHub has a character the screen cannot show (%s); fix it on GitHub")
	tWhyEditTooLong      = i18n.New("GitHub の本文が大きすぎて、案の元になる本文を読めません", "the body on GitHub is too large for the proposal to be made on it")
	tWhyEditAfterLong    = i18n.New("書き換えた後の本文が GitHub の上限を超えます", "the body after the rewrite is over GitHub's bound")
	tWhyEditOthers       = i18n.New("ほかの承認の送り出しが終わっていません。送り終えるか、x で捨ててから", "another approval's operations are not finished; finish sending them, or discard them with x first")
	tEditHeldBefore      = i18n.New("前の書き換えは保留です: %s", "the earlier rewrite is held: %s")
	tEditFailedBefore    = i18n.New("前の書き換えは失敗しました: %s", "the earlier rewrite failed: %s")
	tEditProposalMoved   = i18n.New("承認の後に案が変わりました", "the proposal changed after the approval")
	tEditNotPublished    = i18n.New("PR を出す前は案がありません", "there is no proposal before the pull request is opened")
	tEditStuckResp       = i18n.New("書き換えの承認が終わっていません。E で承認し直すか、x で捨ててください", "the approval of a rewrite is not finished; approve it again with E, or discard it with x")
	tStuckHeldFailedEdit = i18n.New("保留・失敗の書き換え", "held and failed rewrites")
	tStuckFailedEdit     = i18n.New("失敗した書き換え", "failed rewrites")
	tStuckHeldEdit       = i18n.New("保留の書き換え", "held rewrites")
)
